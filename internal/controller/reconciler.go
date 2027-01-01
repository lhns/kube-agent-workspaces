// SPDX-License-Identifier: Apache-2.0

// Package controller turns Workspaces into a Sandbox, its volume and its proxy, and Users
// into home servers.
package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
	"github.com/lhns/kube-agent-workspaces/internal/render"
)

// The only deletes are of kept volumes that a user asked to delete or that were kept long enough
// (disk.go, kept.go) and of the requests for that:
// children go with the Workspace's owner references and volumes stay.
// Secrets are only the CA's and the model key's, so they are neither listed nor watched.
//
// +kubebuilder:rbac:groups=workspaces.lhns.github.io,resources=workspaces,verbs=get;list;watch;patch
// +kubebuilder:rbac:groups=workspaces.lhns.github.io,resources=workspaces/status,verbs=get;patch
// +kubebuilder:rbac:groups=agents.x-k8s.io,resources=sandboxes,verbs=get;list;watch;create;patch
// +kubebuilder:rbac:groups=workspaces.lhns.github.io,resources=setups,verbs=get;list;watch
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;create;patch
// +kubebuilder:rbac:groups="",resources=services;configmaps;serviceaccounts,verbs=get;list;watch;create;patch
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;create
// +kubebuilder:rbac:groups="",resources=persistentvolumeclaims,verbs=get;list;create;patch;delete
// +kubebuilder:rbac:groups=workspaces.lhns.github.io,resources=diskdeletions,verbs=get;list;watch;create;delete
// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch
// Leader election reports with an event who leads.
// +kubebuilder:rbac:groups="",resources=events,verbs=create;patch
// +kubebuilder:rbac:groups=kube-vnet.lhns.de,resources=virtualnetworks,verbs=get;create;patch
// +kubebuilder:rbac:groups=coordination.k8s.io,resources=leases,verbs=get;list;watch;create;update;patch

const (
	fieldOwner = "kube-agent-workspaces"
	// retry is for what no watch reports: volumes, secrets and leftovers.
	retry = 30 * time.Second
)

// resync brings back what was deleted unseen: Secrets are not watched.
var resync = 5 * time.Minute

var sandboxGVK = schema.GroupVersionKind{Group: "agents.x-k8s.io", Version: "v1beta1", Kind: "Sandbox"}

type Reconciler struct {
	applier
	Config *config.Config
}

// blocked is a problem that only a person can solve. It becomes phase Error.
type blocked struct{ msg string }

func (b blocked) Error() string { return b.msg }

func blockedf(format string, args ...any) error { return blocked{fmt.Sprintf(format, args...)} }

// pending is something that passes by itself. The workspace stays Starting.
type pending struct{ msg string }

func (p pending) Error() string { return p.msg }

func (r *Reconciler) SetupWithManager(mgr ctrl.Manager) error {
	sandbox := &unstructured.Unstructured{}
	sandbox.SetGroupVersionKind(sandboxGVK)
	byLabel := handler.EnqueueRequestsFromMapFunc(func(_ context.Context, o client.Object) []reconcile.Request {
		name := o.GetLabels()[names.LabelName]
		if name == "" {
			return nil
		}
		return []reconcile.Request{{NamespacedName: types.NamespacedName{Namespace: o.GetNamespace(), Name: name}}}
	})
	b := ctrl.NewControllerManagedBy(mgr).
		Named("workspace")
	if l := r.Config.LiteLLM; l != nil {
		// Every proxy's configuration names the address of LiteLLM's Service.
		b.Watches(&corev1.Service{}, handler.EnqueueRequestsFromMapFunc(func(ctx context.Context, o client.Object) []reconcile.Request {
			var list v1alpha1.WorkspaceList
			if o.GetName() != l.Service || r.List(ctx, &list, client.InNamespace(o.GetNamespace())) != nil {
				return nil
			}
			var out []reconcile.Request
			for _, ws := range list.Items {
				out = append(out, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&ws)})
			}
			return out
		}))
	}
	if r.Config.Accounts != nil {
		b.Watches(&v1alpha1.Account{}, accountWorkspaces(r.Client), accountChanged)
	}
	return b.For(&v1alpha1.Workspace{}).
		Owns(sandbox).
		Owns(&appsv1.Deployment{}).
		Owns(&corev1.Service{}).
		// By their metadata: the setups in them are large.
		Owns(&corev1.ConfigMap{}, builder.OnlyMetadata).
		Watches(&v1alpha1.Setup{}, setupWorkspaces(r.Client)).
		Owns(&corev1.ServiceAccount{}).
		Watches(&corev1.Pod{}, byLabel).
		Complete(r)
}

// observed is what a sync saw, as far as it got.
type observed struct {
	deployment *appsv1.Deployment
	sandbox    *unstructured.Unstructured
	// warning is a problem that does not keep the workspace from running.
	warning string
	// noRoom: a quota or the cluster has no room for it yet.
	noRoom bool
}

func (r *Reconciler) Reconcile(ctx context.Context, req reconcile.Request) (reconcile.Result, error) {
	ws := &v1alpha1.Workspace{}
	if err := r.Get(ctx, req.NamespacedName, ws); err != nil {
		return reconcile.Result{}, client.IgnoreNotFound(err)
	}
	if !ws.DeletionTimestamp.IsZero() {
		return reconcile.Result{}, nil
	}

	obs, err := r.sync(ctx, ws)
	if apierrors.IsConflict(err) {
		return reconcile.Result{RequeueAfter: time.Second}, nil
	}
	// A quota's refusal is waited out.
	refused := false
	if err != nil {
		if msg, ok := quotaMessage(err.Error(), sandboxHelp); ok {
			obs.warning, obs.noRoom, refused, err = msg, true, true, nil
		}
	}
	var p pending
	if errors.As(err, &p) {
		obs.warning, err = p.msg, nil
	}
	var b blocked
	if err != nil && !errors.As(err, &b) {
		// Retried with backoff, but a full quota or a refused object should show.
		obs.warning = err.Error()
		return reconcile.Result{}, errors.Join(err, r.updateStatus(ctx, ws, obs, ""))
	}
	result := reconcile.Result{RequeueAfter: resync}
	if b.msg != "" || obs.warning != "" {
		result.RequeueAfter = retry
	}
	if _, ok := quotaMessage(replicaFailure(obs.deployment)+readyMessage(obs.sandbox), sandboxHelp); ok || refused || strings.HasPrefix(obs.warning, growRefused) {
		result.RequeueAfter = quotaRetry
		if err := r.nudgePods(ctx, obs, sandboxHelp); err != nil {
			return reconcile.Result{}, err
		}
	}
	err = r.updateStatus(ctx, ws, obs, b.msg)
	if apierrors.IsConflict(err) {
		return reconcile.Result{RequeueAfter: time.Second}, nil
	}
	return result, err
}

// workspace resolves the spec against the configuration.
func (r *Reconciler) workspace(ws *v1alpha1.Workspace) (render.Workspace, error) {
	w := render.Workspace{
		Name: ws.Name, Namespace: ws.Namespace, UID: string(ws.UID),
		Plain: names.Plain(ws.Name, ws.Spec.Owner),
		Owner: names.User(ws.Spec.Owner), ProxyImage: r.Config.ProxyImage,
		HomeNetwork: names.Home(names.User(ws.Spec.Owner)),
		PullSecrets: r.Config.ImagePullSecrets,
		SecondUI:    r.Config.SecondUI != nil,
		Projects:    ws.Spec.Projects,
		UseSetup:    ws.Spec.UseSetup,
	}
	if err := errors.Join(names.Check(ws.Namespace, ws.Name), names.CheckHome(ws.Namespace, names.User(ws.Spec.Owner))); err != nil {
		return w, blocked{err.Error()}
	}
	var err error
	if w.Profile, w.Grants, err = r.Config.Resolve(ws.Spec.Profile, ws.Spec.Grants); err != nil {
		return w, blocked{err.Error()}
	}
	if repo := ws.Spec.Repository; repo != nil {
		_, dir, err := names.Repository(repo.URL)
		if err != nil {
			return w, blocked{err.Error()}
		}
		w.RepoURL, w.RepoRef, w.RepoDir = repo.URL, repo.Ref, dir
	}
	w.Git = gitServers(r.Config, w.Profile, w.Grants, ws.Spec.GitServers)
	return w, nil
}

// gitServers are what the proxy opens for reading besides what profile and grants reach. What
// doesn't hold (any more) is left out silently: it must not stop a sandbox.
func gitServers(c *config.Config, p config.Profile, grants []config.Grant, opened []string) []config.GitServer {
	var out []config.GitServer
	for _, server := range slices.Compact(slices.Sorted(slices.Values(opened))) {
		name, err := c.GitServerName(server)
		if err != nil || name != server {
			continue
		}
		g, listed := c.Listed(name)
		if !listed {
			// Nothing to open where the host is reached already.
			if config.AllowsRepository(p, grants, name) {
				continue
			}
			g = config.GitServer{URL: "https://" + name}
		}
		out = append(out, g)
	}
	return out
}

func (r *Reconciler) sync(ctx context.Context, ws *v1alpha1.Workspace) (obs observed, err error) {
	running := ws.Spec.PowerState != v1alpha1.PowerOff

	// First: a workspace that can't run may be deleted, and its disk must be its owner's then.
	if err := r.markVolume(ctx, ws); err != nil {
		return obs, err
	}

	// Also for a workspace that can't run: the switch must still take the files out. It is no
	// reason to stop here, whatever happens.
	version, setupWarning := r.ensureSetup(ctx, ws)
	defer func() {
		if obs.warning == "" {
			obs.warning = setupWarning
		}
	}()

	w, err := r.workspace(ws)
	w.Setup = version
	if err != nil {
		// A removed grant must not stay in use, and Off must still stop.
		if herr := r.halt(ctx, ws, running, &obs); herr != nil {
			return obs, herr
		}
		return obs, err
	}

	// Before anything is made, a kept volume least of all.
	if err := r.ensureNameFree(ctx, ws); err != nil {
		return obs, err
	}
	if obs.warning, err = r.ensureVolume(ctx, ws, w); err != nil {
		return obs, err
	}

	if _, err := r.apply(ctx, ws, w.ServiceAccount()); err != nil {
		return obs, err
	}
	svc, err := r.apply(ctx, ws, w.Service())
	if err != nil {
		return obs, err
	}
	// The sandbox's hostAliases need the address.
	ip, _, _ := unstructured.NestedString(svc.Object, "spec", "clusterIP")
	if ip == "" {
		return obs, errors.New("proxy service has no address yet")
	}

	ca, err := r.ensureCA(ctx, ws, w)
	if err != nil {
		return obs, err
	}
	if err := r.addLLM(ctx, ws, &w); err != nil {
		return obs, err
	}
	// Before the Deployment, which takes the keys from their Secret.
	if err := r.addAccounts(ctx, ws, &w); err != nil {
		return obs, err
	}
	if err := r.addGit(ctx, ws, &w); err != nil {
		return obs, err
	}
	// Before the Sandbox, which mounts it.
	if w.Accounts.StandIns {
		if _, err := r.apply(ctx, ws, w.GitConfigMap()); err != nil {
			return obs, err
		}
	}
	cm := w.ConfigMap()
	if _, err := r.apply(ctx, ws, cm); err != nil {
		return obs, err
	}
	if _, err := r.apply(ctx, ws, w.VirtualNetwork()); err != nil {
		return obs, err
	}

	var replicas int32
	if running {
		replicas = 1
	}
	dep, err := r.apply(ctx, ws, w.Deployment(replicas, render.ConfigHash(cm.Data, ca, w.LLM)))
	if err != nil {
		return obs, err
	}
	obs.deployment = &appsv1.Deployment{}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(dep.Object, obs.deployment); err != nil {
		return obs, err
	}

	sandbox, err := w.Sandbox(running, ip)
	if err != nil {
		return obs, err
	}
	obs.sandbox, err = r.apply(ctx, ws, sandbox)
	return obs, err
}

// addGit gives the workspace the Git accounts chosen for it, and takes their servers off those
// that are only opened for reading.
func (r *Reconciler) addGit(ctx context.Context, ws *v1alpha1.Workspace, w *render.Workspace) error {
	w.Accounts.StandIns = r.Config.Accounts != nil
	accs, err := r.gitAccounts(ctx, ws)
	if err != nil {
		return err
	}
	for _, acc := range accs {
		// A grant's own GitHub token wins: gh knows one.
		if _, ok := config.GitHubTokenGrant(w.Grants); ok && acc.Spec.Provider == accounts.GitHub {
			continue
		}
		name, server, err := gitServerOf(r.Config, &acc)
		if err != nil {
			continue // gitAccounts checked it
		}
		out := render.GitAccount{ID: acc.Name, Kind: acc.Spec.Provider, Server: server}
		if c := acc.Spec.Commit; c != nil {
			out.Name, out.Email = c.Name, c.Email
		}
		w.Accounts.Accounts = append(w.Accounts.Accounts, out)
		w.Git = slices.DeleteFunc(w.Git, func(g config.GitServer) bool { return g.Name() == name })
	}
	return nil
}

// ensureNameFree refuses a name whose Service is someone else's: agent-sandbox gives the
// Sandbox a Service of its own name and would never get it.
func (r *Reconciler) ensureNameFree(ctx context.Context, ws *v1alpha1.Workspace) error {
	svc := &corev1.Service{}
	if err := r.Get(ctx, client.ObjectKeyFromObject(ws), svc); err != nil {
		return client.IgnoreNotFound(err)
	}
	if ref := metav1.GetControllerOf(svc); ref == nil || ref.Kind != sandboxGVK.Kind || ref.Name != ws.Name {
		return blockedf("Service %s exists and is not this sandbox's: use another name", ws.Name)
	}
	return nil
}

// addLLM gives the workspace its model key. It needs no answer from LiteLLM, only the
// address of its Service.
func (r *Reconciler) addLLM(ctx context.Context, ws *v1alpha1.Workspace, w *render.Workspace) error {
	l := r.Config.LiteLLM
	if l == nil {
		return nil
	}
	key, err := r.ensureKeySecret(ctx, ws)
	if err != nil {
		return err
	}
	w.LLM = &render.LLM{Host: fmt.Sprintf("%s.%s.svc", l.Service, ws.Namespace), Models: l.Models, Key: key}
	svc := &corev1.Service{}
	err = r.Get(ctx, client.ObjectKey{Namespace: ws.Namespace, Name: l.Service}, svc)
	// Without the Service the models are unreachable, and nothing else changes.
	w.LLM.IPs = svc.Spec.ClusterIPs
	return client.IgnoreNotFound(err)
}

// ensureVolume creates the volume or grows it. It never deletes one, takes over another's only
// if the workspace names it to restore, and sets no owner reference. A refused growth is returned as a warning.
func (r *Reconciler) ensureVolume(ctx context.Context, ws *v1alpha1.Workspace, w render.Workspace) (string, error) {
	want := w.Profile.Storage
	if ws.Spec.Storage != "" {
		want = ws.Spec.Storage
	}
	size, err := resource.ParseQuantity(want)
	if err != nil || size.Sign() <= 0 {
		return "", blockedf("storage %q is not a size", want)
	}

	pvc := &corev1.PersistentVolumeClaim{}
	err = r.APIReader.Get(ctx, client.ObjectKey{Namespace: ws.Namespace, Name: names.Volume(ws.Name)}, pvc)
	if apierrors.IsNotFound(err) {
		// Never an empty volume in place of the one that was asked for.
		if ws.Spec.RestoreVolumeUID != "" {
			return "", blockedf("the disk to restore does not exist")
		}
		return "", r.Create(ctx, w.PVC(size))
	}
	if err != nil {
		return "", err
	}
	if pvc.Labels[names.LabelUID] != string(ws.UID) {
		switch {
		case ws.Spec.RestoreVolumeUID != "":
			if err := r.restore(ctx, ws, w, pvc); err != nil {
				return "", err
			}
		case pvc.DeletionTimestamp != nil:
			return "", blockedf("the old disk of this name is still being deleted")
		default:
			return "", blockedf("a deleted sandbox of this name left its disk: delete that disk, or use another name")
		}
	}
	// A changed profile default leaves existing volumes alone.
	if ws.Spec.Storage == "" || size.Cmp(pvc.Spec.Resources.Requests[corev1.ResourceStorage]) <= 0 {
		return "", nil
	}
	orig := pvc.DeepCopy()
	pvc.Spec.Resources.Requests = corev1.ResourceList{corev1.ResourceStorage: size}
	err = r.Patch(ctx, pvc, client.MergeFrom(orig))
	if err != nil {
		if msg, ok := quotaMessage(err.Error(), sandboxHelp); ok {
			return growRefused + msg, nil
		}
	}
	if apierrors.IsForbidden(err) || apierrors.IsInvalid(err) {
		return fmt.Sprintf("volume %s cannot grow: %v", pvc.Name, err), nil
	}
	return "", err
}

// restore gives the kept volume of this name to the workspace: the one it names, if it is a
// disk of the owner that nothing uses any more. Its earlier workspace is gone, as this one has
// the name now.
func (r *Reconciler) restore(ctx context.Context, ws *v1alpha1.Workspace, w render.Workspace, pvc *corev1.PersistentVolumeClaim) error {
	switch {
	case pvc.UID != ws.Spec.RestoreVolumeUID:
		return blockedf("the disk to restore does not exist: the volume of this name is another one")
	case !isDisk(pvc, w.Owner):
		return blockedf("volume %s is not a disk of this user", pvc.Name)
	case pvc.DeletionTimestamp != nil:
		return blockedf("the disk to restore is being deleted and can't be brought back: delete this sandbox")
	}
	var pods corev1.PodList
	if err := r.APIReader.List(ctx, &pods, client.InNamespace(ws.Namespace)); err != nil {
		return err
	}
	if pod := mountedBy(pods.Items, pvc.Name); pod != nil {
		return pending{fmt.Sprintf("pod %s still has the disk mounted", pod.Name)}
	}
	// With the takeover, so that the old count is never left on a used volume.
	uncounted := map[string]any{}
	for _, k := range keptAnnotations {
		uncounted[k] = nil
	}
	// UID and resourceVersion bind the patch to what was checked: a deletion that was asked
	// for at the same time and this cannot both happen.
	patch, err := json.Marshal(map[string]any{"metadata": map[string]any{
		"uid": pvc.UID, "resourceVersion": pvc.ResourceVersion,
		"labels":      map[string]string{names.LabelUID: string(ws.UID)},
		"annotations": uncounted,
	}})
	if err != nil {
		return err
	}
	return r.Patch(ctx, pvc, client.RawPatch(types.MergePatchType, patch))
}

// markVolume records on the workspace's volume its owner and repository: on volumes from before
// that too. And it records on the workspace the volume's size, where the spec doesn't name one.
func (r *Reconciler) markVolume(ctx context.Context, ws *v1alpha1.Workspace) error {
	pvc := &corev1.PersistentVolumeClaim{}
	if err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: ws.Namespace, Name: names.Volume(ws.Name)}, pvc); err != nil {
		return client.IgnoreNotFound(err)
	}
	if pvc.Labels[names.LabelUID] != string(ws.UID) {
		return nil
	}
	if err := r.fillStorage(ctx, ws, pvc); err != nil {
		return err
	}
	orig := pvc.DeepCopy()
	pvc.Labels[names.LabelOwner] = names.User(ws.Spec.Owner)
	// In use: no time counts.
	for _, k := range keptAnnotations {
		delete(pvc.Annotations, k)
	}
	if repo := ws.Spec.Repository; repo != nil {
		if pvc.Annotations == nil {
			pvc.Annotations = map[string]string{}
		}
		maps.Copy(pvc.Annotations, names.RepositoryAnnotations(repo.URL, repo.Ref))
	}
	if ws.Spec.UseSetup {
		if pvc.Annotations == nil {
			pvc.Annotations = map[string]string{}
		}
		pvc.Annotations[names.AnnotationUseSetup] = "true"
	} else {
		delete(pvc.Annotations, names.AnnotationUseSetup)
	}
	if equality.Semantic.DeepEqual(orig, pvc) {
		return nil
	}
	return r.Patch(ctx, pvc, client.MergeFrom(orig))
}

// fillStorage writes the volume's size into an empty spec.storage, once: the profile's default
// only sizes a new volume, and may have changed since this one was made. With it in the spec,
// the gateway shows and counts the size there is, and it can grow from there.
func (r *Reconciler) fillStorage(ctx context.Context, ws *v1alpha1.Workspace, pvc *corev1.PersistentVolumeClaim) error {
	size, ok := pvc.Spec.Resources.Requests[corev1.ResourceStorage]
	if !ok || ws.Spec.Storage != "" {
		return nil
	}
	// The lock: not onto another workspace that has got the name since.
	orig := ws.DeepCopy()
	ws.Spec.Storage = size.String()
	err := r.Patch(ctx, ws, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{}))
	// The sandbox runs without it.
	if apierrors.IsForbidden(err) || apierrors.IsInvalid(err) {
		log.FromContext(ctx).Info("spec.storage was not set", "error", err.Error())
		ws.Spec.Storage = ""
		return nil
	}
	return client.IgnoreNotFound(err)
}

// ensureCA returns the workspace's CA certificate. An existing CA is never replaced.
func (r *Reconciler) ensureCA(ctx context.Context, ws *v1alpha1.Workspace, w render.Workspace) ([]byte, error) {
	secret := &corev1.Secret{}
	err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: ws.Namespace, Name: names.CASecret(ws.Name)}, secret)
	if apierrors.IsNotFound(err) {
		if secret, err = w.CASecret(time.Now()); err != nil {
			return nil, err
		}
		if err := r.own(ws, secret); err != nil {
			return nil, err
		}
		if err := r.Create(ctx, secret); err != nil {
			return nil, err
		}
		return secret.Data[render.CACertKey], nil
	}
	if err != nil {
		return nil, err
	}
	if !metav1.IsControlledBy(secret, ws) {
		return nil, blockedf("Secret %s exists and does not belong to this sandbox", secret.Name)
	}
	if len(secret.Data[render.CACertKey]) == 0 || len(secret.Data[render.CAKeyKey]) == 0 {
		return nil, blockedf("Secret %s has no CA; delete it to make a new one", secret.Name)
	}
	return secret.Data[render.CACertKey], nil
}

// halt stops the proxy of a workspace whose spec no longer resolves and, if it is to be off,
// suspends the sandbox.
func (r *Reconciler) halt(ctx context.Context, ws *v1alpha1.Workspace, running bool, obs *observed) error {
	patch := func(gvk schema.GroupVersionKind, name, body string) (*unstructured.Unstructured, error) {
		cur, err := r.existing(ctx, ws, gvk, name)
		var b blocked
		if errors.As(err, &b) {
			return nil, nil // not ours to stop
		}
		if err != nil || cur == nil {
			return nil, err
		}
		return cur, r.Patch(ctx, cur, client.RawPatch(types.MergePatchType, []byte(body)))
	}
	if _, err := patch(appsv1.SchemeGroupVersion.WithKind("Deployment"), names.Proxy(ws.Name), `{"spec":{"replicas":0}}`); err != nil {
		return err
	}
	if running {
		return nil
	}
	var err error
	obs.sandbox, err = patch(sandboxGVK, ws.Name, `{"spec":{"operatingMode":"Suspended"}}`)
	return err
}
