// SPDX-License-Identifier: Apache-2.0

package controller

// A kept volume is deleted for good after keptDisks.days (ADR 0036). Its annotations alone say
// since when it is kept and when it goes: never its creation, and nothing in a status. They count
// only on the volume they were written on.

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

const (
	day = 24 * time.Hour
	// notice is the least a disk stays once the setting was lowered, or once the controller is
	// back after the date passed without it.
	notice = day
)

var keptAnnotations = []string{
	names.AnnotationKeptSince, names.AnnotationKeptUntil, names.AnnotationKeptDays,
	names.AnnotationKeptVolume, names.AnnotationKeptGrace,
}

func clock(now func() time.Time) time.Time {
	if now == nil {
		return time.Now()
	}
	return now()
}

// marks are a volume's annotations, read.
type marks struct {
	since, until time.Time
	days         int
	// grace is when the date was moved after a time without the controller, or zero.
	grace time.Time
}

// keptMarks reads the annotations. ok is false if one of the four that date the volume is missing
// or unreadable, or if they were written on another volume, as after a restore from a backup.
func keptMarks(a map[string]string, volume types.UID) (m marks, ok bool) {
	var e1, e2, e3 error
	m.since, e1 = time.Parse(time.RFC3339, a[names.AnnotationKeptSince])
	m.until, e2 = time.Parse(time.RFC3339, a[names.AnnotationKeptUntil])
	m.days, e3 = strconv.Atoi(a[names.AnnotationKeptDays])
	// Unreadable is none, and gives the grace again.
	if t, err := time.Parse(time.RFC3339, a[names.AnnotationKeptGrace]); err == nil {
		m.grace = t
	}
	return m, e1 == nil && e2 == nil && e3 == nil && m.days > 0 && volume != "" && a[names.AnnotationKeptVolume] == string(volume)
}

// missed reports whether the date passed before this controller process started, and nobody has
// been given time since: its user could not have restored the disk on the last day.
func (m marks) missed(started time.Time) bool { return m.until.Before(started) && m.grace.IsZero() }

// redate is what the annotations of a volume that nothing uses should say at now, with disks
// kept for days (more than 0), by a controller running since started. Marks that don't count and
// a since in the future start the count anew. The date never comes closer, except when the
// setting was lowered, and then not closer than notice. A date that was missed moves out once
// for each since, so that a controller that restarts often can't put it off for ever.
func redate(a map[string]string, volume types.UID, days int, now, started time.Time) map[string]string {
	now = now.UTC().Truncate(time.Second)
	m, ok := keptMarks(a, volume)
	if !ok || m.since.After(now) {
		m = marks{since: now, until: now, days: days}
	}
	due := m.since.Add(time.Duration(days) * day)
	if days < m.days {
		m.until = latest(due, now.Add(notice))
	} else {
		m.until = latest(due, m.until)
	}
	if m.missed(started) {
		m.until, m.grace = latest(m.until, now.Add(notice)), now
	}
	out := map[string]string{
		names.AnnotationKeptSince:  m.since.UTC().Format(time.RFC3339),
		names.AnnotationKeptUntil:  m.until.UTC().Format(time.RFC3339),
		names.AnnotationKeptDays:   strconv.Itoa(days),
		names.AnnotationKeptVolume: string(volume),
	}
	if !m.grace.IsZero() {
		out[names.AnnotationKeptGrace] = m.grace.UTC().Format(time.RFC3339)
	}
	return out
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// due reports whether a volume has been kept long enough. It says no to whatever redate has yet
// to write, such as dates of another setting, of another volume, or missed ones.
func due(pvc *corev1.PersistentVolumeClaim, days int, now, started time.Time) bool {
	m, ok := keptMarks(pvc.Annotations, pvc.UID)
	return ok && days > 0 && m.days == days && !m.since.After(now) && !m.missed(started) &&
		!now.Before(m.until) && !now.Before(m.since.Add(time.Duration(days)*day))
}

// sooner is the earlier of two times to look again, where 0 is never.
func sooner(a, b time.Duration) time.Duration {
	if a <= 0 || b > 0 && b < a {
		return b
	}
	return a
}

// claimed reports whether no time counts for the volume: a workspace of its name exists. That
// is its own, the one restoring it, or one that waits for the name.
func claimed(pvc *corev1.PersistentVolumeClaim, workspaces []v1alpha1.Workspace) bool {
	return slices.ContainsFunc(workspaces, func(ws v1alpha1.Workspace) bool { return ws.Name == pvc.Labels[names.LabelName] })
}

// expired says why a request made for a volume's age must not delete it, or "". judge has to
// agree too. basis is the kept-since the request was made from.
func expired(basis string, pvc *corev1.PersistentVolumeClaim, ws *v1alpha1.Workspace, days int, now, started time.Time) string {
	switch {
	case days <= 0:
		return "disks are kept for ever"
	case ws != nil:
		return "a workspace of its name exists"
	case basis == "" || pvc.Annotations[names.AnnotationKeptSince] != basis:
		return "it has been used since it was found old enough"
	case !due(pvc, days, now, started):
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
	}
	for _, k := range keptAnnotations {
		delete(marked.Annotations, k)
	}
	if kept {
		maps.Copy(marked.Annotations, redate(pvc.Annotations, pvc.UID, days, now, r.started))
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
	if !due(pvc, days, now, r.started) {
		m, _ := keptMarks(pvc.Annotations, pvc.UID)
		return m.until.Sub(now), nil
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
