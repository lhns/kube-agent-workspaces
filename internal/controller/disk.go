// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

const (
	// maxDisks is the CRD's limit of status.disks.
	maxDisks = 100
	// diskRetry is for a volume on its way out: no watch reports it.
	diskRetry = 3 * time.Second
)

// isDisk reports whether pvc is the volume of a workspace of the User named user. Home servers'
// volumes, LiteLLM's and those without the owner's label are not.
func isDisk(pvc *corev1.PersistentVolumeClaim, user string) bool {
	l := pvc.Labels
	return user != "" && l[names.LabelOwner] == user && l[names.LabelRole] == names.RoleSandbox &&
		l[names.LabelUID] != "" && l[names.LabelName] != "" && pvc.Name == names.Volume(l[names.LabelName])
}

// usedBy reports whether ws is the workspace the volume belongs to. A later workspace of the
// same name never gets it.
func usedBy(pvc *corev1.PersistentVolumeClaim, ws *v1alpha1.Workspace) bool {
	return ws.Name == pvc.Labels[names.LabelName] && string(ws.UID) == pvc.Labels[names.LabelUID]
}

// restoredBy reports whether ws is about to take the volume over, or has just done so.
func restoredBy(pvc *corev1.PersistentVolumeClaim, ws *v1alpha1.Workspace) bool {
	return ws.Name == pvc.Labels[names.LabelName] && ws.Spec.RestoreVolumeUID == pvc.UID &&
		names.User(ws.Spec.Owner) == pvc.Labels[names.LabelOwner]
}

// mountedBy is a pod that still runs with the volume, or nil.
func mountedBy(pods []corev1.Pod, claim string) *corev1.Pod {
	for _, p := range pods {
		if p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed {
			continue
		}
		for _, v := range p.Spec.Volumes {
			if c := v.PersistentVolumeClaim; c != nil && c.ClaimName == claim {
				return &p
			}
		}
	}
	return nil
}

var (
	// As the CRD accepts them: another value would get the whole status refused.
	diskURL = regexp.MustCompile(`^https://[^\s@?#]+$`)
	diskRef = regexp.MustCompile(`^[^-\s][^\s]*$`)
)

// diskRepository is what the volume says was cloned onto it, or nil.
func diskRepository(pvc *corev1.PersistentVolumeClaim) *v1alpha1.Repository {
	url, ref := pvc.Annotations[names.AnnotationRepository], pvc.Annotations[names.AnnotationRef]
	if len(url) > 2048 || !diskURL.MatchString(url) {
		return nil
	}
	if len(ref) > 255 || !diskRef.MatchString(ref) {
		ref = ""
	}
	return &v1alpha1.Repository{URL: url, Ref: ref}
}

// keptDisks are the user's volumes whose workspace is gone, all of them.
func keptDisks(user string, pvcs []corev1.PersistentVolumeClaim, workspaces []v1alpha1.Workspace) []v1alpha1.Disk {
	var out []v1alpha1.Disk
	for _, pvc := range pvcs {
		if !isDisk(&pvc, user) || slices.ContainsFunc(workspaces, func(ws v1alpha1.Workspace) bool { return usedBy(&pvc, &ws) || restoredBy(&pvc, &ws) }) {
			continue
		}
		size := pvc.Spec.Resources.Requests[corev1.ResourceStorage]
		disk := v1alpha1.Disk{
			Name: pvc.Labels[names.LabelName], Storage: size.String(), CreatedAt: pvc.CreationTimestamp, UID: pvc.UID,
			Repository: diskRepository(&pvc), UseSetup: pvc.Annotations[names.AnnotationUseSetup] == "true",
		}
		if m, ok := keptMarks(pvc.Annotations, pvc.UID); ok {
			disk.DeletesAt = &metav1.Time{Time: m.until}
		}
		out = append(out, disk)
	}
	slices.SortFunc(out, func(a, b v1alpha1.Disk) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

// disks lists what status.disks should say, and dates the kept volumes, all of them, listed or
// not: next is how long until the first is due, or 0.
func (r *UserReconciler) disks(ctx context.Context, user *v1alpha1.User) (disks []v1alpha1.Disk, next time.Duration, err error) {
	// A User under another name must not get that name's disks.
	if user.Name != names.User(user.Spec.Name) {
		return nil, 0, nil
	}
	// Uncached: the controller doesn't watch volumes.
	var pvcs corev1.PersistentVolumeClaimList
	if err := r.APIReader.List(ctx, &pvcs, client.InNamespace(user.Namespace),
		client.MatchingLabels{names.LabelOwner: user.Name, names.LabelRole: names.RoleSandbox}); err != nil {
		return nil, 0, err
	}
	// After the volumes and uncached too: a new volume must not look kept.
	var workspaces v1alpha1.WorkspaceList
	if err := r.APIReader.List(ctx, &workspaces, client.InNamespace(user.Namespace)); err != nil {
		return nil, 0, err
	}
	var errs []error
	for i := range pvcs.Items {
		pvc := &pvcs.Items[i]
		if !isDisk(pvc, user.Name) || pvc.DeletionTimestamp != nil {
			continue
		}
		in, err := r.keep(ctx, pvc, workspaces.Items)
		errs = append(errs, err)
		if in > 0 && (next == 0 || in < next) {
			next = in
		}
	}
	disks = keptDisks(user.Name, pvcs.Items, workspaces.Items)
	return disks[:min(len(disks), maxDisks)], next, errors.Join(errs...)
}

var byRequester = handler.EnqueueRequestsFromMapFunc(func(_ context.Context, o client.Object) []reconcile.Request {
	d, ok := o.(*v1alpha1.DiskDeletion)
	if !ok {
		return nil
	}
	return []reconcile.Request{{NamespacedName: types.NamespacedName{Namespace: d.Namespace, Name: d.Spec.User}}}
})

// DiskReconciler deletes the volumes that DiskDeletions ask for. Whoever may create those is
// not trusted: everything is checked against the live objects.
type DiskReconciler struct {
	applier
	Config *config.Config
	// started is when this process did.
	started time.Time
	// now is time.Now, but in tests.
	now func() time.Time
}

func (r *DiskReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).Named("disk").For(&v1alpha1.DiskDeletion{}).Complete(r)
}

// judge says whether the volume of a request may go now. refuse is why it never may, wait why
// not yet; both empty means delete it. ws is the workspace of that name, or nil.
func judge(d v1alpha1.DiskDeletionSpec, pvc *corev1.PersistentVolumeClaim, ws *v1alpha1.Workspace, pods []corev1.Pod) (refuse, wait string) {
	switch {
	case pvc.UID != d.VolumeUID:
		return "the volume of that name is another one", ""
	case !isDisk(pvc, d.User) || pvc.Labels[names.LabelName] != d.Workspace:
		return "it is not a disk of this user's workspace", ""
	// A restore that has not taken the volume over yet counts like its owner.
	case ws != nil && (usedBy(pvc, ws) || restoredBy(pvc, ws)):
		if ws.DeletionTimestamp.IsZero() {
			return "its workspace exists", ""
		}
		return "", "its workspace is still being deleted"
	case pvc.DeletionTimestamp != nil:
		return "", "it is being deleted"
	}
	if pod := mountedBy(pods, pvc.Name); pod != nil {
		return "", fmt.Sprintf("pod %s still has it mounted", pod.Name)
	}
	return "", ""
}

func (r *DiskReconciler) Reconcile(ctx context.Context, req reconcile.Request) (reconcile.Result, error) {
	d := &v1alpha1.DiskDeletion{}
	if err := r.Get(ctx, req.NamespacedName, d); err != nil {
		return reconcile.Result{}, client.IgnoreNotFound(err)
	}
	log := logf.FromContext(ctx).WithValues("user", d.Spec.User, "workspace", d.Spec.Workspace)
	done := func() (reconcile.Result, error) {
		return reconcile.Result{}, client.IgnoreNotFound(r.Delete(ctx, d, client.Preconditions{UID: &d.UID}))
	}

	// All past the cache: it decides what is destroyed for good.
	pvc := &corev1.PersistentVolumeClaim{}
	err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: d.Namespace, Name: names.Volume(d.Spec.Workspace)}, pvc)
	if apierrors.IsNotFound(err) {
		return done()
	}
	if err != nil {
		return reconcile.Result{}, err
	}
	ws := &v1alpha1.Workspace{}
	if err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: d.Namespace, Name: d.Spec.Workspace}, ws); apierrors.IsNotFound(err) {
		ws = nil
	} else if err != nil {
		return reconcile.Result{}, err
	}
	var pods corev1.PodList
	if err := r.APIReader.List(ctx, &pods, client.InNamespace(d.Namespace)); err != nil {
		return reconcile.Result{}, err
	}
	refuse, wait := judge(d.Spec, pvc, ws, pods.Items)
	// The controller's own request, for the volume's age, has more to pass.
	basis := d.Annotations[names.AnnotationKeptSince]
	byAge := basis != "" || d.Name == names.ExpiredDisk(string(d.Spec.VolumeUID))
	if byAge && refuse == "" {
		refuse = expired(basis, pvc, ws, r.Config.KeptDisks.Days, clock(r.now), r.started)
	}
	switch {
	case refuse != "":
		log.Info("disk stays", "reason", refuse)
		return done()
	case wait != "":
		log.V(1).Info("disk can't be deleted yet", "reason", wait)
		return reconcile.Result{RequeueAfter: diskRetry}, nil
	}
	err = r.Delete(ctx, pvc, client.Preconditions{UID: &pvc.UID, ResourceVersion: &pvc.ResourceVersion})
	if apierrors.IsConflict(err) {
		return reconcile.Result{RequeueAfter: time.Second}, nil
	}
	if err != nil {
		return reconcile.Result{}, client.IgnoreNotFound(err)
	}
	if byAge {
		size := pvc.Spec.Resources.Requests[corev1.ResourceStorage]
		log.Info("disk deleted: it was kept long enough", "size", size.String(),
			"keptSince", basis, "due", pvc.Annotations[names.AnnotationKeptUntil], "days", r.Config.KeptDisks.Days)
	} else {
		log.Info("disk deleted")
	}
	// The request goes once the volume is gone, which tells the user's list.
	return reconcile.Result{RequeueAfter: diskRetry}, nil
}
