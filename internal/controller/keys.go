// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"maps"
	"math"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/llm"
	"github.com/lhns/kube-agent-workspaces/internal/names"
	"github.com/lhns/kube-agent-workspaces/internal/render"
)

const (
	// LiteLLM reads this as a calendar month.
	userBudgetDuration = "30d"

	// What a key's metadata says, so that the sweep knows its own keys.
	metaNamespace = "kaw-namespace"
	metaWorkspace = "kaw-workspace"
	metaUID       = "kaw-uid"
)

// keyRoutes are all a workspace's key may call. LiteLLM takes each as a prefix; the chart's
// filter refuses what lies under one (kaw_filter.py).
var (
	chatRoutes = []string{"/chat/completions", "/v1/chat/completions", "/models", "/v1/models"}
	// What Claude Code and Codex call.
	keyRoutes = append(slices.Clone(chatRoutes), "/v1/messages", "/v1/messages/count_tokens", "/v1/responses")
)

// How often LiteLLM is asked again: for the spend, after a failure and for leftovers.
var (
	costInterval  = time.Minute
	keyRetry      = 15 * time.Second
	sweepInterval = time.Minute
)

// KeyReconciler registers the workspaces' keys and copies their spend. It is its own
// controller, so that a slow LiteLLM never delays a workspace.
type KeyReconciler struct {
	applier
	Namespace string
	Config    *config.LiteLLM
	LLM       llm.API
	// Accounts gives every account of the owner a key too (accounts.go).
	Accounts bool
	// filtered is set once LiteLLM was seen to check the calls of Claude Code and Codex.
	filtered atomic.Bool
}

// routes are the ones to give a key now. An upgrade restarts the controller long before
// LiteLLM's new pod is ready, and the old one would let those calls through unchecked. It may
// answer beside the new one, so the probe counts only once the chart's Deployment, named as
// the Service, has no other pods left.
func (r *KeyReconciler) routes(ctx context.Context) ([]string, error) {
	if !r.filtered.Load() {
		var d appsv1.Deployment
		switch err := r.Get(ctx, client.ObjectKey{Namespace: r.Namespace, Name: r.Config.Service}, &d); {
		case client.IgnoreNotFound(err) != nil:
			return chatRoutes, err
		case err == nil && !deploymentReady(&d):
			return chatRoutes, nil
		}
		ok, err := r.LLM.FiltersModelCalls(ctx)
		if err != nil || !ok {
			return chatRoutes, err
		}
		r.filtered.Store(true)
	}
	return keyRoutes, nil
}

func (r *KeyReconciler) SetupWithManager(mgr ctrl.Manager) error {
	// A user's budget applies through any of their workspaces.
	byOwner := handler.EnqueueRequestsFromMapFunc(func(ctx context.Context, o client.Object) []reconcile.Request {
		var list v1alpha1.WorkspaceList
		if err := r.List(ctx, &list, client.InNamespace(o.GetNamespace())); err != nil {
			return nil
		}
		var out []reconcile.Request
		for _, ws := range list.Items {
			if names.User(ws.Spec.Owner) == o.GetName() {
				out = append(out, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&ws)})
			}
		}
		return out
	})
	if err := mgr.Add(&sweeper{r}); err != nil {
		return err
	}
	// Only spec changes matter; the rest comes with the requeue.
	changed := builder.WithPredicates(predicate.GenerationChangedPredicate{})
	b := ctrl.NewControllerManagedBy(mgr).
		Named("key").
		For(&v1alpha1.Workspace{}, changed).
		Watches(&v1alpha1.User{}, byOwner, changed)
	if r.Accounts {
		b.Watches(&v1alpha1.Account{}, accountWorkspaces(r.Client), accountChanged)
	}
	return b.WithOptions(controller.Options{MaxConcurrentReconciles: 4}).Complete(r)
}

// ensureKeySecret makes the value of a workspace's key and stores it before anyone registers
// it, so that there is no key nobody knows of.
func (a applier) ensureKeySecret(ctx context.Context, ws *v1alpha1.Workspace) ([]byte, error) {
	secret := &corev1.Secret{}
	err := a.APIReader.Get(ctx, client.ObjectKey{Namespace: ws.Namespace, Name: names.LLMSecret(ws.Name)}, secret)
	if apierrors.IsNotFound(err) {
		value := []byte("sk-" + rand.Text())
		secret = &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name: names.LLMSecret(ws.Name), Namespace: ws.Namespace,
				Labels: map[string]string{names.LabelName: ws.Name, names.LabelRole: names.RoleProxy},
			},
			Type: corev1.SecretTypeOpaque,
			Data: map[string][]byte{render.LLMSecretKey: value},
		}
		if err := a.own(ws, secret); err != nil {
			return nil, err
		}
		return value, a.Create(ctx, secret)
	}
	if err != nil {
		return nil, err
	}
	if !metav1.IsControlledBy(secret, ws) {
		return nil, blockedf("Secret %s exists and does not belong to this sandbox", secret.Name)
	}
	if len(secret.Data[render.LLMSecretKey]) == 0 {
		return nil, blockedf("Secret %s has no key; delete it to make a new one", secret.Name)
	}
	return secret.Data[render.LLMSecretKey], nil
}

func (r *KeyReconciler) Reconcile(ctx context.Context, req reconcile.Request) (reconcile.Result, error) {
	ws := &v1alpha1.Workspace{}
	if err := r.Get(ctx, req.NamespacedName, ws); err != nil {
		return reconcile.Result{}, client.IgnoreNotFound(err)
	}
	if !ws.DeletionTimestamp.IsZero() {
		return reconcile.Result{}, nil
	}
	cost, err := r.sync(ctx, ws)
	result := reconcile.Result{RequeueAfter: costInterval}
	condition := metav1.Condition{
		Type: v1alpha1.ConditionModelsReady, Status: metav1.ConditionTrue, Reason: "KeyRegistered",
		ObservedGeneration: ws.Generation,
	}
	if err != nil {
		// Debug: the condition says it, and this repeats for as long as it lasts.
		slog.Debug("model key not ready", "workspace", ws.Name, "error", err)
		condition.Status, condition.Reason, condition.Message = metav1.ConditionFalse, "NotRegistered", err.Error()
		result.RequeueAfter = keyRetry
	}
	base := ws.DeepCopy()
	if cost != nil {
		ws.Status.Cost = cost
	}
	meta.SetStatusCondition(&ws.Status.Conditions, condition)
	if equality.Semantic.DeepEqual(&ws.Status, &base.Status) {
		return result, nil
	}
	// The lock: the workspace's controller writes the same list of conditions.
	err = r.Status().Patch(ctx, ws, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{}))
	if apierrors.IsConflict(err) {
		return reconcile.Result{RequeueAfter: time.Second}, nil
	}
	return result, client.IgnoreNotFound(err)
}

// sync brings the user and the key in LiteLLM up to date and returns what was spent.
func (r *KeyReconciler) sync(ctx context.Context, ws *v1alpha1.Workspace) (*v1alpha1.Cost, error) {
	secret := &corev1.Secret{}
	err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: ws.Namespace, Name: names.LLMSecret(ws.Name)}, secret)
	if apierrors.IsNotFound(err) {
		return nil, errors.New("the key has not been made yet")
	}
	if err != nil {
		return nil, err
	}
	value := string(secret.Data[render.LLMSecretKey])
	if !metav1.IsControlledBy(secret, ws) || value == "" {
		return nil, blockedf("Secret %s is not this sandbox's key", secret.Name)
	}

	// The user and their limit come first: a key of an unknown user has no user budget.
	user := names.User(ws.Spec.Owner)
	userBudget, err := r.userBudget(ctx, ws)
	if err != nil {
		return nil, err
	}
	want := llm.User{MaxBudget: userBudget, BudgetDuration: userBudgetDuration}
	got, err := r.LLM.User(ctx, user)
	switch {
	case err != nil:
		return nil, err
	case got == nil:
		err = r.LLM.CreateUser(ctx, user, want)
	case !sameAmount(got.MaxBudget, want.MaxBudget) || got.BudgetDuration != want.BudgetDuration:
		err = r.LLM.UpdateUser(ctx, user, want)
	}
	if err != nil {
		return nil, err
	}

	budget, err := budgetOr(ws.Spec.Budget, r.Config.WorkspaceBudget)
	if err != nil {
		return nil, err
	}
	routes, err := r.routes(ctx)
	if err != nil {
		return nil, err
	}
	key := llm.Key{
		// Aliases are unique, and names of workspaces are used again.
		Alias: ws.Name + "-" + string(ws.UID), UserID: user, Routes: routes, MaxBudget: budget,
		Metadata: map[string]string{metaNamespace: ws.Namespace, metaWorkspace: ws.Name, metaUID: string(ws.UID)},
	}
	for _, m := range r.Config.Models {
		key.Models = append(key.Models, m.Name)
	}
	// Registering a known value changes nothing and reports success, so look first.
	cur, err := r.LLM.Key(ctx, value)
	if err != nil {
		return nil, err
	}
	var spend float64
	switch {
	case cur == nil:
		if key.Spend, err = r.replaced(ctx, key.Alias); err != nil {
			return nil, err
		}
		spend = key.Spend
		err = r.LLM.CreateKey(ctx, value, key)
	default:
		spend = cur.Spend
		if cur.UserID != key.UserID || !sameAmount(cur.MaxBudget, key.MaxBudget) ||
			!sameSet(cur.Models, key.Models) || !sameSet(cur.Routes, key.Routes) {
			err = r.LLM.UpdateKey(ctx, value, key)
		}
	}
	if err != nil {
		return nil, err
	}
	cost := &v1alpha1.Cost{Spend: llm.Dollars(spend), Budget: llm.Dollars(budget)}
	// The shared key's cost stands also if an account's key fails.
	return cost, r.syncAccountKeys(ctx, ws, routes)
}

// syncAccountKeys registers the workspace's key of each account: its models, under their plain
// names, counted on the owner's second user and without a budget (ADR 0031).
func (r *KeyReconciler) syncAccountKeys(ctx context.Context, ws *v1alpha1.Workspace, routes []string) error {
	if !r.Accounts {
		return nil
	}
	accs, err := r.offered(ctx, ws)
	if err != nil || len(accs) == 0 {
		return err
	}
	secret := &corev1.Secret{}
	err = r.APIReader.Get(ctx, client.ObjectKey{Namespace: ws.Namespace, Name: names.LLMAccountsSecret(ws.Name)}, secret)
	if apierrors.IsNotFound(err) {
		return errors.New("the keys of your accounts have not been made yet")
	}
	if err != nil {
		return err
	}
	if !metav1.IsControlledBy(secret, ws) {
		return blockedf("Secret %s is not this sandbox's", secret.Name)
	}
	own := names.User(ws.Spec.Owner) + ownSuffix
	if got, err := r.LLM.User(ctx, own); err != nil {
		return err
	} else if got == nil {
		if err := r.LLM.CreateUser(ctx, own, llm.User{}); err != nil {
			return err
		}
	}
	var errs []error
	for _, acc := range accs {
		value := string(secret.Data[acc.Name])
		if value == "" {
			errs = append(errs, errors.New("the keys of your accounts have not been made yet"))
			continue
		}
		key := llm.Key{
			Alias: ws.Name + "-" + string(ws.UID) + "-" + acc.Name, UserID: own, Routes: routes,
			Aliases:  map[string]string{},
			Metadata: map[string]string{metaNamespace: ws.Namespace, metaWorkspace: ws.Name, metaUID: string(ws.UID), metaAccount: acc.Name},
		}
		for _, m := range acc.Spec.Models {
			full := accountModel(acc.Spec.User, acc.Name, m)
			key.Models = append(key.Models, full)
			key.Aliases[m] = full
		}
		errs = append(errs, r.ensureKey(ctx, value, key))
	}
	return errors.Join(errs...)
}

// ensureKey registers an account's key or brings it up to date.
func (r *KeyReconciler) ensureKey(ctx context.Context, value string, key llm.Key) error {
	cur, err := r.LLM.Key(ctx, value)
	if err != nil {
		return err
	}
	if cur == nil {
		if key.Spend, err = r.replaced(ctx, key.Alias); err != nil {
			return err
		}
		return r.LLM.CreateKey(ctx, value, key)
	}
	if cur.UserID != key.UserID || !sameSet(cur.Models, key.Models) || !sameSet(cur.Routes, key.Routes) || !maps.Equal(cur.Aliases, key.Aliases) {
		return r.LLM.UpdateKey(ctx, value, key)
	}
	return nil
}

// accountWorkspaces are those of an account's user.
func accountWorkspaces(c client.Client) handler.EventHandler {
	return handler.EnqueueRequestsFromMapFunc(func(ctx context.Context, o client.Object) []reconcile.Request {
		acc, ok := o.(*v1alpha1.Account)
		var list v1alpha1.WorkspaceList
		if !ok || c.List(ctx, &list, client.InNamespace(o.GetNamespace())) != nil {
			return nil
		}
		var out []reconcile.Request
		for _, ws := range list.Items {
			if names.User(ws.Spec.Owner) == acc.Spec.User {
				out = append(out, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&ws)})
			}
		}
		return out
	})
}

// accountChanged leaves out the status, which changes with every cost.
var accountChanged = builder.WithPredicates(predicate.Or(predicate.GenerationChangedPredicate{}, predicate.AnnotationChangedPredicate{}))

// replaced removes the key of an earlier value, whose Secret was deleted: its alias is taken.
// What it spent still counts against the workspace.
func (r *KeyReconciler) replaced(ctx context.Context, alias string) (float64, error) {
	keys, err := r.LLM.Keys(ctx)
	if err != nil {
		return 0, err
	}
	for _, k := range keys {
		if k.Alias == alias {
			return k.Spend, r.LLM.DeleteKey(ctx, k.ID)
		}
	}
	return 0, nil
}

// userBudget is the owner's own limit, or the default while there is no User yet.
func (r *KeyReconciler) userBudget(ctx context.Context, ws *v1alpha1.Workspace) (float64, error) {
	user := &v1alpha1.User{}
	err := r.Get(ctx, client.ObjectKey{Namespace: ws.Namespace, Name: names.User(ws.Spec.Owner)}, user)
	if client.IgnoreNotFound(err) != nil {
		return 0, err
	}
	return budgetOr(user.Spec.Budget, r.Config.UserBudget)
}

// UserCostReconciler copies what LiteLLM counted for a user this month. It goes by User and
// not by workspace: what deleted workspaces spent still counts.
type UserCostReconciler struct {
	client.Client
	LLM llm.API
}

func (r *UserCostReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		Named("usercost").
		For(&v1alpha1.User{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		Complete(r)
}

func (r *UserCostReconciler) Reconcile(ctx context.Context, req reconcile.Request) (reconcile.Result, error) {
	user := &v1alpha1.User{}
	if err := r.Get(ctx, req.NamespacedName, user); err != nil {
		return reconcile.Result{}, client.IgnoreNotFound(err)
	}
	got, err := r.LLM.User(ctx, user.Name)
	if err != nil {
		// The last figure stays.
		slog.Debug("user cost not read", "user", user.Name, "error", err)
		return reconcile.Result{RequeueAfter: keyRetry}, nil
	}
	base := user.DeepCopy()
	user.Status.Cost = nil
	if got != nil {
		user.Status.Cost = &v1alpha1.Cost{Spend: llm.Dollars(got.Spend), Budget: llm.Dollars(got.MaxBudget)}
	}
	result := reconcile.Result{RequeueAfter: costInterval}
	if equality.Semantic.DeepEqual(&user.Status, &base.Status) {
		return result, nil
	}
	// Only the cost is in the patch: the home server's controller writes the rest.
	return result, client.IgnoreNotFound(r.Status().Patch(ctx, user, client.MergeFrom(base)))
}

// budgetOr fails closed: without a budget there is no key.
func budgetOr(own, fallback string) (float64, error) {
	if own == "" {
		own = fallback
	}
	return config.ParseDollars(own)
}

func sameAmount(a, b float64) bool { return math.Abs(a-b) < 5e-7 }

func sameSet(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// sweeper deletes the keys of workspaces that are gone, so that no finalizer is needed.
type sweeper struct{ *KeyReconciler }

func (s *sweeper) NeedLeaderElection() bool { return true }

func (s *sweeper) Start(ctx context.Context) error {
	for {
		if err := s.sweep(ctx); err != nil && ctx.Err() == nil {
			slog.Info("keys not swept", "error", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(sweepInterval):
		}
	}
}

func (s *sweeper) sweep(ctx context.Context) error {
	// The keys first: a workspace newer than the list of keys cannot lose one.
	keys, err := s.LLM.Keys(ctx)
	if err != nil {
		return err
	}
	var list v1alpha1.WorkspaceList
	if err := s.APIReader.List(ctx, &list, client.InNamespace(s.Namespace)); err != nil {
		return err
	}
	live := map[types.UID]bool{}
	for _, ws := range list.Items {
		live[ws.UID] = true
	}
	if s.Accounts {
		if err := s.sweepAccounts(ctx, keys, list.Items); err != nil {
			return err
		}
	}
	for _, k := range keys {
		ns, name, uid := k.Metadata[metaNamespace], k.Metadata[metaWorkspace], k.Metadata[metaUID]
		// Only keys the controller made.
		if ns != s.Namespace || name == "" || uid == "" || k.Alias != name+"-"+uid || live[types.UID(uid)] {
			continue
		}
		if err := s.LLM.DeleteKey(ctx, k.ID); err != nil {
			return err
		}
		slog.Info("deleted the model key of a deleted workspace", "workspace", name)
	}
	return nil
}

// sweepAccounts deletes what LiteLLM has of accounts that are gone or no longer offered, and of
// gone workspaces' keys of them. Deployments are listed before the accounts, as keys are above,
// so that nothing newer than the list is taken for a leftover.
func (s *sweeper) sweepAccounts(ctx context.Context, keys []llm.Key, workspaces []v1alpha1.Workspace) error {
	deployments, err := s.LLM.Deployments(ctx)
	if err != nil {
		return err
	}
	var list v1alpha1.AccountList
	if err := s.APIReader.List(ctx, &list, client.InNamespace(s.Namespace)); err != nil {
		return err
	}
	accs := map[string]*v1alpha1.Account{}
	for i := range list.Items {
		accs[list.Items[i].Name] = &list.Items[i]
	}
	live := map[types.UID]bool{}
	for _, ws := range workspaces {
		live[ws.UID] = true
	}
	for _, k := range keys {
		ns, name, uid, id := k.Metadata[metaNamespace], k.Metadata[metaWorkspace], k.Metadata[metaUID], k.Metadata[metaAccount]
		if ns != s.Namespace || id == "" || k.Alias != name+"-"+uid+"-"+id {
			continue
		}
		acc := accs[id]
		if acc != nil && live[types.UID(uid)] && len(acc.Spec.Harnesses) > 0 {
			continue
		}
		// What it spent stays with the account: recorded before the key is gone, and only once.
		if acc != nil && !slices.Contains(acc.Status.DeletedKeys, keyMark(k)) {
			orig := acc.DeepCopy()
			before, _ := strconv.ParseFloat(cmp.Or(acc.Status.DeletedSpend, "0"), 64)
			acc.Status.DeletedSpend = llm.Dollars(before + k.Spend)
			// Marks of keys that are gone from the list are done with.
			acc.Status.DeletedKeys = append(slices.DeleteFunc(acc.Status.DeletedKeys, func(mark string) bool {
				return !slices.ContainsFunc(keys, func(o llm.Key) bool { return keyMark(o) == mark })
			}), keyMark(k))
			if err := s.Status().Patch(ctx, acc, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{})); err != nil {
				return err
			}
		}
		if err := s.LLM.DeleteKey(ctx, k.ID); err != nil {
			return err
		}
		slog.Info("deleted a model key of an account", "account", id, "workspace", name)
	}
	for _, d := range deployments {
		if d.Info[infoNS] != s.Namespace || d.Info[infoAccount] == "" || accs[d.Info[infoAccount]] != nil {
			continue
		}
		if err := s.LLM.DeleteDeployment(ctx, d.ID); err != nil {
			return err
		}
		slog.Info("deleted a model of a deleted account", "account", d.Info[infoAccount])
	}
	return nil
}
