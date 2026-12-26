// SPDX-License-Identifier: Apache-2.0

package controller

// A kept volume is deleted for good after keptDisks.days (ADR 0036). Its annotations alone say
// since when it is kept and when it goes: never its creation, and nothing in a status.

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

const (
	day = 24 * time.Hour
	// lowered is the least a disk stays once the setting was lowered.
	lowered = day
)

var keptAnnotations = []string{names.AnnotationKeptSince, names.AnnotationKeptUntil, names.AnnotationKeptDays}

func clock(now func() time.Time) time.Time {
	if now == nil {
		return time.Now()
	}
	return now()
}

// keptMarks are the three annotations, read. ok is false if any is missing or unreadable.
func keptMarks(a map[string]string) (since, until time.Time, days int, ok bool) {
	since, e1 := time.Parse(time.RFC3339, a[names.AnnotationKeptSince])
	until, e2 := time.Parse(time.RFC3339, a[names.AnnotationKeptUntil])
	days, e3 := strconv.Atoi(a[names.AnnotationKeptDays])
	return since, until, days, e1 == nil && e2 == nil && e3 == nil && days > 0
}

// redate is what the annotations of a volume that nothing uses should say at now, with disks
// kept for days (more than 0). Unreadable marks and a since in the future start the count anew.
// The date never comes closer, except when the setting was lowered, and then not closer than a
// day from now.
func redate(a map[string]string, days int, now time.Time) map[string]string {
	now = now.UTC().Truncate(time.Second)
	since, until, had, ok := keptMarks(a)
	if !ok || since.After(now) {
		since, until, had = now, now, days
	}
	due := since.Add(time.Duration(days) * day)
	switch {
	case days < had:
		until = latest(due, now.Add(lowered))
	default:
		until = latest(due, until)
	}
	return map[string]string{
		names.AnnotationKeptSince: since.UTC().Format(time.RFC3339),
		names.AnnotationKeptUntil: until.UTC().Format(time.RFC3339),
		names.AnnotationKeptDays:  strconv.Itoa(days),
	}
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// due reports whether a volume with these annotations has been kept long enough. It says no to
// whatever redate has yet to write, such as dates of another setting.
func due(a map[string]string, days int, now time.Time) bool {
	since, until, had, ok := keptMarks(a)
	return ok && days > 0 && had == days && !since.After(now) &&
		!now.Before(until) && !now.Before(since.Add(time.Duration(days)*day))
}

// claimed reports whether no time counts for the volume: a workspace of its name exists. That
// is its own, the one restoring it, or one that waits for the name.
func claimed(pvc *corev1.PersistentVolumeClaim, workspaces []v1alpha1.Workspace) bool {
	return slices.ContainsFunc(workspaces, func(ws v1alpha1.Workspace) bool { return ws.Name == pvc.Labels[names.LabelName] })
}

// expired says why a request made for a volume's age must not delete it, or "". judge has to
// agree too. basis is the kept-since the request was made from.
func expired(basis string, pvc *corev1.PersistentVolumeClaim, ws *v1alpha1.Workspace, days int, now time.Time) string {
	switch {
	case days <= 0:
		return "disks are kept for ever"
	case ws != nil:
		return "a workspace of its name exists"
	case basis == "" || pvc.Annotations[names.AnnotationKeptSince] != basis:
		return "it has been used since it was found old enough"
	case !due(pvc.Annotations, days, now):
		return "it has not been kept long enough"
	}
	return ""
}

// keep dates the volume, if it is a kept one, and asks for its deletion when it is due. next is
// how long until then, or 0.
func (r *UserReconciler) keep(ctx context.Context, pvc *corev1.PersistentVolumeClaim, workspaces []v1alpha1.Workspace) (next time.Duration, err error) {
	days, now := r.Config.KeptDisks.Days, r.clock()
	marked := pvc.DeepCopy()
	kept := days > 0 && !claimed(pvc, workspaces)
	if kept {
		if marked.Annotations == nil {
			marked.Annotations = map[string]string{}
		}
		maps.Copy(marked.Annotations, redate(pvc.Annotations, days, now))
	} else {
		for _, k := range keptAnnotations {
			delete(marked.Annotations, k)
		}
	}
	if !maps.Equal(marked.Annotations, pvc.Annotations) {
		// The lock: not onto a volume that a restore has taken over since it was listed.
		err := r.Patch(ctx, marked, client.MergeFromWithOptions(pvc, client.MergeFromWithOptimisticLock{}))
		if err != nil {
			return 0, client.IgnoreNotFound(err)
		}
		*pvc = *marked
	}
	if !kept {
		return 0, nil
	}
	if !due(pvc.Annotations, days, now) {
		_, until, _, _ := keptMarks(pvc.Annotations)
		return until.Sub(now), nil
	}
	err = r.Create(ctx, &v1alpha1.DiskDeletion{
		ObjectMeta: metav1.ObjectMeta{
			Name: names.ExpiredDisk(string(pvc.UID)), Namespace: pvc.Namespace,
			// An annotation, which no older CRD drops.
			Annotations: map[string]string{names.AnnotationKeptSince: pvc.Annotations[names.AnnotationKeptSince]},
		},
		Spec: v1alpha1.DiskDeletionSpec{User: pvc.Labels[names.LabelOwner], Workspace: pvc.Labels[names.LabelName], VolumeUID: pvc.UID},
	})
	if apierrors.IsAlreadyExists(err) {
		err = nil
	}
	return 0, err
}
