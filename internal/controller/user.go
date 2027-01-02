// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"errors"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
	"github.com/lhns/kube-agent-workspaces/internal/render"
)

// +kubebuilder:rbac:groups=workspaces.lhns.github.io,resources=users,verbs=get;list;watch;create
// +kubebuilder:rbac:groups=workspaces.lhns.github.io,resources=users/status,verbs=get;patch

// UserReconciler gives every User a home server, and every workspace owner a User.
type UserReconciler struct {
	applier
	Config *config.Config
	// started is when this process did.
	started time.Time
	// now is time.Now, but in tests.
	now func() time.Time
}

func (r *UserReconciler) clock() time.Time { return clock(r.now) }

func (r *UserReconciler) SetupWithManager(mgr ctrl.Manager) error {
	byOwner := handler.EnqueueRequestsFromMapFunc(func(_ context.Context, o client.Object) []reconcile.Request {
		ws, ok := o.(*v1alpha1.Workspace)
		if !ok {
			return nil
		}
		return []reconcile.Request{{NamespacedName: types.NamespacedName{Namespace: ws.Namespace, Name: names.User(ws.Spec.Owner)}}}
	})
	return ctrl.NewControllerManagedBy(mgr).
		Named("user").
		For(&v1alpha1.User{}).
		Owns(&appsv1.Deployment{}).
		Owns(&corev1.Service{}).
		Owns(&corev1.ConfigMap{}, builder.OnlyMetadata).
		// The list in the ConfigMap changes when a workspace comes or goes, not with its status.
		Watches(&v1alpha1.Workspace{}, byOwner, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		// A disk is gone when the request to delete it is.
		Watches(&v1alpha1.DiskDeletion{}, byRequester).
		Complete(r)
}

func (r *UserReconciler) Reconcile(ctx context.Context, req reconcile.Request) (reconcile.Result, error) {
	user := &v1alpha1.User{}
	err := r.Get(ctx, req.NamespacedName, user)
	if apierrors.IsNotFound(err) {
		return reconcile.Result{}, r.ensureUser(ctx, req.NamespacedName)
	}
	if err != nil || !user.DeletionTimestamp.IsZero() {
		return reconcile.Result{}, err
	}

	base := user.DeepCopy()
	dep, err := r.sync(ctx, user)
	var b blocked
	problem := ""
	// Volumes are not watched: the resync notices what else happened to them.
	result := reconcile.Result{RequeueAfter: resync}
	waits := ""
	if err != nil {
		if msg, ok := quotaMessage(err.Error(), homeHelp); ok {
			waits, result.RequeueAfter, err = msg, quotaRetry, nil
		}
	}
	if msg, ok := quotaMessage(replicaFailure(dep), homeHelp); ok {
		waits, result.RequeueAfter = msg, quotaRetry
		if err := nudge(ctx, r.Client, dep.DeepCopy()); err != nil {
			return reconcile.Result{}, err
		}
	}
	switch {
	case errors.As(err, &b):
		problem, result.RequeueAfter, err = b.msg, retry, nil
	case err != nil:
		problem = err.Error() // retried with backoff
	}
	disks, next, diskErr := r.disks(ctx, user)
	// Tried again if anything failed.
	if diskErr == nil {
		user.Status.Disks = disks
		// A kept disk falls due without an event.
		result.RequeueAfter = sooner(result.RequeueAfter, next)
	}
	return result, errors.Join(err, diskErr, r.updateStatus(ctx, base, user, dep, problem, waits))
}

// workspaces of the owners whose User would have this name.
func (r *UserReconciler) workspaces(ctx context.Context, key types.NamespacedName) ([]v1alpha1.Workspace, error) {
	var list v1alpha1.WorkspaceList
	if err := r.List(ctx, &list, client.InNamespace(key.Namespace)); err != nil {
		return nil, err
	}
	var out []v1alpha1.Workspace
	for _, ws := range list.Items {
		if ws.DeletionTimestamp.IsZero() && names.User(ws.Spec.Owner) == key.Name {
			out = append(out, ws)
		}
	}
	return out, nil
}

// ensureUser creates the User of an owner who has none: one who never signed in, or whose
// User was deleted while workspaces remain.
func (r *UserReconciler) ensureUser(ctx context.Context, key types.NamespacedName) error {
	workspaces, err := r.workspaces(ctx, key)
	if err != nil || len(workspaces) == 0 {
		return err
	}
	err = r.Create(ctx, &v1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Name: key.Name, Namespace: key.Namespace},
		Spec:       v1alpha1.UserSpec{Name: workspaces[0].Spec.Owner},
	})
	if apierrors.IsAlreadyExists(err) {
		return nil
	}
	return err
}

func (r *UserReconciler) sync(ctx context.Context, user *v1alpha1.User) (*appsv1.Deployment, error) {
	if want := names.User(user.Spec.Name); user.Name != want {
		return nil, blockedf("the User of %q must be named %s", user.Spec.Name, want)
	}
	if err := names.CheckHome(user.Namespace, user.Name); err != nil {
		return nil, blocked{err.Error()}
	}
	home := render.Home{User: user.Name, Namespace: user.Namespace, UID: string(user.UID), Config: r.Config.Home, PullSecrets: r.Config.ImagePullSecrets}
	workspaces, err := r.workspaces(ctx, client.ObjectKeyFromObject(user))
	if err != nil {
		return nil, err
	}
	for _, ws := range workspaces {
		// A hash collision must not show one user another's workspaces.
		if ws.Spec.Owner == user.Spec.Name {
			home.Workspaces = append(home.Workspaces, render.HomeWorkspace{Name: ws.Name, Plain: names.Plain(ws.Name, ws.Spec.Owner), UID: string(ws.UID)})
		}
	}

	if err := r.ensureVolume(ctx, user, home); err != nil {
		return nil, err
	}
	for _, obj := range []client.Object{home.ConfigMap(), home.Service(), home.VirtualNetwork()} {
		if _, err := r.apply(ctx, user, obj); err != nil {
			return nil, err
		}
	}
	u, err := r.apply(ctx, user, home.Deployment())
	if err != nil {
		return nil, err
	}
	dep := &appsv1.Deployment{}
	return dep, runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, dep)
}

// ensureVolume creates the home server's volume and then leaves it alone.
func (r *UserReconciler) ensureVolume(ctx context.Context, user *v1alpha1.User, home render.Home) error {
	pvc := home.PVC()
	cur := &corev1.PersistentVolumeClaim{}
	err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(pvc), cur)
	if apierrors.IsNotFound(err) {
		if err := r.own(user, pvc); err != nil {
			return err
		}
		return r.Create(ctx, pvc)
	}
	if err != nil {
		return err
	}
	if !metav1.IsControlledBy(cur, user) {
		return blockedf("volume %s exists and does not belong to this user", cur.Name)
	}
	return nil
}

func (r *UserReconciler) updateStatus(ctx context.Context, base, user *v1alpha1.User, dep *appsv1.Deployment, problem, waits string) error {
	st := &user.Status
	st.Phase, st.Message = v1alpha1.PhaseStarting, ""
	switch {
	case problem != "":
		st.Phase, st.Message = v1alpha1.PhaseError, problem
	case deploymentReady(dep):
		st.Phase = v1alpha1.PhaseRunning
	default:
		// The gateway shows it on the page that waits for the home server.
		st.Message = waits
	}
	st.ObservedGeneration = user.Generation
	if r.Config.LiteLLM == nil {
		st.Cost = nil
	}
	ready := metav1.ConditionFalse
	if st.Phase == v1alpha1.PhaseRunning {
		ready = metav1.ConditionTrue
	}
	reason := string(st.Phase)
	if st.Phase == v1alpha1.PhaseStarting && st.Message != "" {
		reason = reasonNoRoom
	}
	meta.SetStatusCondition(&st.Conditions, metav1.Condition{
		Type: v1alpha1.ConditionReady, Status: ready, Reason: reason,
		Message: st.Message, ObservedGeneration: user.Generation,
	})
	if equality.Semantic.DeepEqual(st, &base.Status) {
		return nil
	}
	return client.IgnoreNotFound(r.Status().Patch(ctx, user, client.MergeFrom(base)))
}
