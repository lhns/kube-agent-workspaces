// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/llm"
	"github.com/lhns/kube-agent-workspaces/internal/names"
	"github.com/lhns/kube-agent-workspaces/internal/render"
)

// +kubebuilder:rbac:groups=workspaces.lhns.github.io,resources=accounts,verbs=get;list;watch;create;patch;delete
// +kubebuilder:rbac:groups=workspaces.lhns.github.io,resources=accounts/status,verbs=get;patch
// +kubebuilder:rbac:groups="",resources=secrets,verbs=patch

const (
	// accountSecretKey is the entry of an account's Secret; a plain Git server's also has a
	// user name.
	accountSecretKey   = "key"
	accountUsernameKey = "username"

	// What keys and deployments say about themselves, so that the sweep knows its own.
	metaAccount = "kaw-account"
	// infoVersion is the version of the secret a deployment was made with.
	infoVersion = "kaw_version"
	infoAccount = "kaw_account"
	infoNS      = "kaw_namespace"
	// infoFree marks a deployment given a price of 0, as none is known.
	infoFree = "kaw_free"

	// ownSuffix names the second LiteLLM user of a user, on whom their own accounts are
	// counted, without a budget, so that the administrator's stays untouched.
	ownSuffix = ".own"
)

// accountModel is the name of an account's model in LiteLLM. Only the account's keys may call it.
func accountModel(user, account, model string) string {
	return config.UserAccountPrefix + user + "/" + account + "/" + model
}

// checkAccount validates an Account as stored: the gateway may patch it, so what the intake
// checked is checked again.
func checkAccount(a *v1alpha1.Account) (accounts.Provider, error) {
	p, ok := accounts.ProviderByID(a.Spec.Provider)
	if !ok {
		return p, errors.New("unknown provider")
	}
	return p, errors.Join(accounts.CheckLabel(a.Spec.Label), accounts.CheckModels(a.Spec.Models), accounts.CheckHarnesses(p, a.Spec.Harnesses))
}

// usersAccount reports whether the account is this User's: by name and by owner reference.
func usersAccount(a *v1alpha1.Account, user *v1alpha1.User) bool {
	ref := metav1.GetControllerOf(a)
	return a.Spec.User == user.Name && ref != nil && ref.Kind == "User" && ref.UID == user.UID
}

// accountSecret reads an account's secret and its resource version.
func (a applier) accountSecret(ctx context.Context, acc *v1alpha1.Account) (*corev1.Secret, error) {
	secret := &corev1.Secret{}
	if err := a.APIReader.Get(ctx, client.ObjectKey{Namespace: acc.Namespace, Name: names.AccountSecret(acc.Name)}, secret); err != nil {
		return nil, client.IgnoreNotFound(err)
	}
	if !metav1.IsControlledBy(secret, acc) {
		return nil, blockedf("Secret %s does not belong to this account", secret.Name)
	}
	return secret, nil
}

// owner is the User object of a workspace's owner, or nil.
func (a applier) owner(ctx context.Context, ws *v1alpha1.Workspace) (*v1alpha1.User, error) {
	user := &v1alpha1.User{}
	err := a.Get(ctx, client.ObjectKey{Namespace: ws.Namespace, Name: names.User(ws.Spec.Owner)}, user)
	// A hash collision must not give one user another's accounts.
	if apierrors.IsNotFound(err) || err == nil && user.Spec.Name != ws.Spec.Owner {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return user, nil
}

// offered are the owner's accounts that a workspace gets: valid, offered in a harness and with
// a secret. It goes by what exists and not by the phase, so that a LiteLLM that doesn't answer
// takes no account away.
func (a applier) offered(ctx context.Context, ws *v1alpha1.Workspace) ([]v1alpha1.Account, error) {
	user, err := a.owner(ctx, ws)
	if user == nil || err != nil {
		return nil, err
	}
	var list v1alpha1.AccountList
	if err := a.List(ctx, &list, client.InNamespace(ws.Namespace)); err != nil {
		return nil, err
	}
	var out []v1alpha1.Account
	for _, acc := range list.Items {
		if !usersAccount(&acc, user) || !acc.DeletionTimestamp.IsZero() || len(acc.Spec.Harnesses) == 0 {
			continue
		}
		if _, err := checkAccount(&acc); err != nil {
			continue
		}
		secret, err := a.accountSecret(ctx, &acc)
		var b blocked
		if errors.As(err, &b) || err == nil && secret == nil {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, acc)
	}
	slices.SortFunc(out, func(x, y v1alpha1.Account) int {
		return cmp.Or(x.CreationTimestamp.Compare(y.CreationTimestamp.Time), cmp.Compare(x.Name, y.Name))
	})
	return out, nil
}

// ensureAccountsKey makes what a workspace's keys of its owner's accounts start with, before
// there is an account, so that the first one finds the proxy ready (render.AccountKey).
func (a applier) ensureAccountsKey(ctx context.Context, ws *v1alpha1.Workspace) ([]byte, error) {
	name := names.LLMAccountsSecret(ws.Name)
	secret := &corev1.Secret{}
	err := a.APIReader.Get(ctx, client.ObjectKey{Namespace: ws.Namespace, Name: name}, secret)
	missing := apierrors.IsNotFound(err)
	if err != nil && !missing {
		return nil, err
	}
	if !missing && !metav1.IsControlledBy(secret, ws) {
		return nil, blockedf("Secret %s exists and does not belong to this sandbox", name)
	}
	if value := secret.Data[render.LLMSecretKey]; len(value) > 0 {
		return value, nil
	}
	value := []byte("sk-" + rand.Text())
	data := map[string][]byte{render.LLMSecretKey: value}
	if missing {
		secret = &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{
				Name: name, Namespace: ws.Namespace,
				Labels: map[string]string{names.LabelName: ws.Name, names.LabelRole: names.RoleProxy},
			},
			Type: corev1.SecretTypeOpaque,
			Data: data,
		}
		if err := a.own(ws, secret); err != nil {
			return nil, err
		}
		return value, a.Create(ctx, secret)
	}
	// One from before, with a key per account: LiteLLM's are replaced with it.
	orig := secret.DeepCopy()
	secret.Data = data
	return value, a.Patch(ctx, secret, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{}))
}

// addAccounts gives the workspace's proxy and sandbox the owner's accounts.
func (r *Reconciler) addAccounts(ctx context.Context, ws *v1alpha1.Workspace, w *render.Workspace) error {
	if r.Config.Accounts == nil || w.LLM == nil {
		return nil
	}
	accs, err := r.offered(ctx, ws)
	if err != nil {
		return err
	}
	if w.LLM.AccountsKey, err = r.ensureAccountsKey(ctx, ws); err != nil {
		return err
	}
	for _, acc := range accs {
		p, _ := accounts.ProviderByID(acc.Spec.Provider) // offered checked it
		out := render.Account{ID: acc.Name, Label: acc.Spec.Label, Harnesses: acc.Spec.Harnesses, AtAnthropic: p.AtAnthropic()}
		for _, m := range acc.Spec.Models {
			out.Models = append(out.Models, p.Model(m))
		}
		w.LLM.Accounts = append(w.LLM.Accounts, out)
	}
	return nil
}

// accountsApplied says whether the running pod has the accounts the sandbox would start with
// now. Without accounts there is nothing to say, nor where the sandbox follows the list itself.
func accountsApplied(ws *v1alpha1.Workspace, desired *unstructured.Unstructured, pod *corev1.Pod) {
	var want, have string
	if desired != nil {
		containers, _, _ := unstructured.NestedSlice(desired.Object, "spec", "podTemplate", "spec", "containers")
		if len(containers) > 0 {
			env, _, _ := unstructured.NestedSlice(containers[0].(map[string]any), "env")
			for _, e := range env {
				if v, _ := e.(map[string]any); v["name"] == render.EnvAccounts {
					want, _ = v["value"].(string)
				}
			}
		}
	}
	if pod != nil && len(pod.Spec.Containers) > 0 {
		for _, e := range pod.Spec.Containers[0].Env {
			if e.Name == render.EnvAccounts {
				have = e.Value
			}
		}
	}
	// A sandbox from before has no stand-ins for the Git accounts chosen for it.
	gitMissing := len(ws.Spec.GitAccounts) > 0 && pod != nil && len(pod.Spec.Containers) > 0 &&
		!slices.ContainsFunc(pod.Spec.Containers[0].Env, func(e corev1.EnvVar) bool { return e.Name == render.EnvGitAccounts })
	if desired == nil || pod == nil || (want == have || render.TakesAccounts(pod)) && !gitMissing {
		meta.RemoveStatusCondition(&ws.Status.Conditions, v1alpha1.ConditionAccountsApplied)
		return
	}
	meta.SetStatusCondition(&ws.Status.Conditions, metav1.Condition{
		Type: v1alpha1.ConditionAccountsApplied, Status: metav1.ConditionFalse, Reason: "RestartNeeded",
		Message: "stop and start the sandbox to apply your accounts", ObservedGeneration: ws.Generation,
	})
}

// AccountReconciler registers accounts in LiteLLM and copies what they cost. Deployments lost
// with LiteLLM's database are made again from the Secrets.
type AccountReconciler struct {
	applier
	Namespace string
	LLM       llm.API
}

func (r *AccountReconciler) SetupWithManager(mgr ctrl.Manager) error {
	// The annotation changes when the secret does.
	return ctrl.NewControllerManagedBy(mgr).
		Named("account").
		For(&v1alpha1.Account{}).
		WithOptions(controller.Options{MaxConcurrentReconciles: 2}).
		Complete(r)
}

func (r *AccountReconciler) Reconcile(ctx context.Context, req reconcile.Request) (reconcile.Result, error) {
	acc := &v1alpha1.Account{}
	err := r.Get(ctx, req.NamespacedName, acc)
	if apierrors.IsNotFound(err) || err == nil && !acc.DeletionTimestamp.IsZero() {
		if err := r.remove(ctx, req.Name); err != nil {
			slog.Debug("account not removed", "account", req.Name, "error", err)
			return reconcile.Result{RequeueAfter: keyRetry}, nil
		}
		return reconcile.Result{}, nil
	}
	if err != nil {
		return reconcile.Result{}, err
	}

	// Of a Git server: nothing to register, nothing to cost, and LiteLLM doesn't get it.
	if accounts.IsGit(acc.Spec.Provider) {
		return r.ready(ctx, acc)
	}
	if err := r.offerInOmp(ctx, acc); err != nil {
		return reconcile.Result{}, client.IgnoreNotFound(err)
	}
	base := acc.DeepCopy()
	message, spend, err := r.sync(ctx, acc)
	result := reconcile.Result{RequeueAfter: costInterval}
	condition := metav1.Condition{
		Type: v1alpha1.ConditionRegistered, Status: metav1.ConditionTrue, Reason: "Registered",
		Message: message, ObservedGeneration: acc.Generation,
	}
	acc.Status.Phase, acc.Status.Message = v1alpha1.AccountReady, message
	var b blocked
	switch {
	case errors.As(err, &b):
		acc.Status.Phase = v1alpha1.AccountFailed
		// What may not be used must not stay registered.
		// The second user first: without the models nothing says whose it was.
		rerr := r.removeSecondUser(ctx, acc.Name)
		if rerr == nil {
			rerr = r.removeDeployments(ctx, acc.Name)
		}
		if rerr != nil {
			result.RequeueAfter = keyRetry
		}
	case err != nil:
		acc.Status.Phase, result.RequeueAfter = v1alpha1.AccountPending, keyRetry
	}
	if err != nil {
		acc.Status.Message = err.Error()
		condition.Status, condition.Reason, condition.Message = metav1.ConditionFalse, "NotRegistered", err.Error()
	} else {
		acc.Status.Spend = llm.Dollars(spend)
	}
	meta.SetStatusCondition(&acc.Status.Conditions, condition)
	if equality.Semantic.DeepEqual(&acc.Status, &base.Status) {
		return result, nil
	}
	// The lock: the sweep writes deletedSpend.
	err = r.Status().Patch(ctx, acc, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{}))
	if apierrors.IsConflict(err) {
		return reconcile.Result{RequeueAfter: keyRetry}, nil
	}
	return result, client.IgnoreNotFound(err)
}

// offerInOmp adds omp, once, to an account from before it could be offered there: where it is
// offered in OpenCode, as a new one would be.
func (r *AccountReconciler) offerInOmp(ctx context.Context, acc *v1alpha1.Account) error {
	if acc.Annotations[v1alpha1.AnnotationOmp] != "" {
		return nil
	}
	orig := acc.DeepCopy()
	metav1.SetMetaDataAnnotation(&acc.ObjectMeta, v1alpha1.AnnotationOmp, "true")
	p, _ := accounts.ProviderByID(acc.Spec.Provider)
	if slices.Contains(acc.Spec.Harnesses, accounts.HarnessOpenCode) && slices.Contains(p.Harnesses, accounts.HarnessOmp) &&
		!slices.Contains(acc.Spec.Harnesses, accounts.HarnessOmp) {
		acc.Spec.Harnesses = append(slices.Clone(acc.Spec.Harnesses), accounts.HarnessOmp)
	}
	// The lock: the user may be changing the list.
	err := r.Patch(ctx, acc, client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{}))
	if apierrors.IsInvalid(err) {
		// The CRD is still the old one. The account works as before, and is tried again.
		slog.Info("account not offered in omp: apply the chart's CRDs", "account", acc.Name)
		orig.DeepCopyInto(acc)
		return nil
	}
	return err
}

func (r *AccountReconciler) ready(ctx context.Context, acc *v1alpha1.Account) (reconcile.Result, error) {
	if acc.Status.Phase == v1alpha1.AccountReady {
		return reconcile.Result{}, nil
	}
	base := acc.DeepCopy()
	acc.Status.Phase = v1alpha1.AccountReady
	return reconcile.Result{}, client.IgnoreNotFound(r.Status().Patch(ctx, acc, client.MergeFrom(base)))
}

// sync brings LiteLLM's deployments of the account up to date. The message is a remark for a
// registered account.
func (r *AccountReconciler) sync(ctx context.Context, acc *v1alpha1.Account) (message string, spend float64, err error) {
	p, err := checkAccount(acc)
	if err != nil {
		return "", 0, blocked{err.Error()}
	}
	user := &v1alpha1.User{}
	if err := r.Get(ctx, client.ObjectKey{Namespace: acc.Namespace, Name: acc.Spec.User}, user); apierrors.IsNotFound(err) {
		return "", 0, blockedf("its user does not exist")
	} else if err != nil {
		return "", 0, err
	}
	if !usersAccount(acc, user) {
		return "", 0, blockedf("it is not its user's")
	}
	secret, err := r.accountSecret(ctx, acc)
	if err != nil {
		return "", 0, err
	}
	if secret == nil {
		return "", 0, blockedf("it has no key: replace the key")
	}
	key := string(secret.Data[accountSecretKey])
	if err := accounts.CheckKey(p, key); err != nil {
		return "", 0, blocked{err.Error()}
	}

	// Without a budget: LiteLLM counts what is spent here and limits nothing.
	own := acc.Spec.User + ownSuffix
	if got, err := r.LLM.User(ctx, own); err != nil {
		return "", 0, err
	} else if got == nil {
		if err := r.LLM.CreateUser(ctx, own, llm.User{}); err != nil {
			return "", 0, err
		}
	}

	want := map[string]llm.Deployment{}
	for _, m := range acc.Spec.Models {
		sum := sha256.Sum256([]byte(m))
		id := "kaw-" + acc.Namespace + "-" + acc.Name + "-" + hex.EncodeToString(sum[:8])
		d := llm.Deployment{
			ID: id, Name: accountModel(acc.Spec.User, acc.Name, m),
			Model: p.Prefix + "/" + m, APIBase: p.APIBase, APIKey: key,
			Info: map[string]string{infoNS: acc.Namespace, infoAccount: acc.Name, infoVersion: secret.ResourceVersion},
		}
		if price := p.Model(m).Price; price != nil {
			d.Price = new(llm.Price(*price))
			// A new price registers the model anew.
			d.Info[infoVersion] += fmt.Sprint(" ", *price)
		}
		want[id] = d
	}
	unpriced, err := r.register(ctx, acc, want)
	if err != nil {
		return "", 0, err
	}
	spend, err = r.spend(ctx, acc)
	if err != nil {
		return "", 0, err
	}
	if len(unpriced) > 0 {
		slices.Sort(unpriced)
		message = "no price is known for " + strconv.Quote(strings.TrimPrefix(unpriced[0], p.Prefix+"/")) + ": its use counts as $0"
	}
	return message, spend, nil
}

// register makes LiteLLM's deployments of the account those wanted, and returns the models
// without a known price. A second look is needed for those: only LiteLLM knows.
func (r *AccountReconciler) register(ctx context.Context, acc *v1alpha1.Account, want map[string]llm.Deployment) ([]string, error) {
	for range 3 {
		have, err := r.LLM.Deployments(ctx)
		if err != nil {
			return nil, err
		}
		var unpriced []string
		missing := maps.Clone(want)
		for _, d := range have {
			if d.Info[infoNS] != acc.Namespace || d.Info[infoAccount] != acc.Name {
				continue
			}
			w, wanted := want[d.ID]
			current := wanted && d.Name == w.Name && d.Info[infoVersion] == w.Info[infoVersion]
			switch {
			case current && (d.Priced || d.Info[infoFree] != ""):
				delete(missing, d.ID)
				if d.Info[infoFree] != "" {
					unpriced = append(unpriced, w.Model)
				}
				continue
			case current:
				// LiteLLM knows no price for it and would refuse its calls.
				w.Free, w.Info = true, maps.Clone(w.Info)
				w.Info[infoFree] = "true"
				want[d.ID], missing[d.ID] = w, w
			}
			if err := r.LLM.DeleteDeployment(ctx, d.ID); err != nil {
				return nil, err
			}
		}
		if len(missing) == 0 {
			return unpriced, nil
		}
		for _, id := range slices.Sorted(maps.Keys(missing)) {
			if err := r.LLM.CreateDeployment(ctx, missing[id]); err != nil {
				return nil, err
			}
		}
	}
	return nil, errors.New("LiteLLM does not list the models yet")
}

// keyMark stands for a key in an Account, without being anything LiteLLM knows it by.
func keyMark(k llm.Key) string {
	sum := sha256.Sum256([]byte(k.ID))
	return hex.EncodeToString(sum[:8])
}

// spend adds up the account's keys, those of sandboxes that are gone included.
func (r *AccountReconciler) spend(ctx context.Context, acc *v1alpha1.Account) (float64, error) {
	keys, err := r.LLM.Keys(ctx)
	if err != nil {
		return 0, err
	}
	total, _ := strconv.ParseFloat(cmp.Or(acc.Status.DeletedSpend, "0"), 64)
	for _, k := range keys {
		if k.Metadata[metaNamespace] == acc.Namespace && k.Metadata[metaAccount] == acc.Name && !slices.Contains(acc.Status.DeletedKeys, keyMark(k)) {
			total += k.Spend
		}
	}
	return total, nil
}

func (r *AccountReconciler) removeDeployments(ctx context.Context, account string) error {
	have, err := r.LLM.Deployments(ctx)
	if err != nil {
		return err
	}
	for _, d := range have {
		if d.Info[infoNS] == r.Namespace && d.Info[infoAccount] == account {
			if err := r.LLM.DeleteDeployment(ctx, d.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// remove takes a deleted account out of LiteLLM, its keys first.
func (r *AccountReconciler) remove(ctx context.Context, account string) error {
	keys, err := r.LLM.Keys(ctx)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if k.Metadata[metaNamespace] == r.Namespace && k.Metadata[metaAccount] == account {
			if err := r.LLM.DeleteKey(ctx, k.ID); err != nil {
				return err
			}
		}
	}
	if err := r.removeSecondUser(ctx, account); err != nil {
		return err
	}
	return r.removeDeployments(ctx, account)
}

// removeSecondUser deletes "<user>.own" of an account whose User is gone. Only the account's
// models still say whose it was.
func (r *AccountReconciler) removeSecondUser(ctx context.Context, account string) error {
	have, err := r.LLM.Deployments(ctx)
	if err != nil {
		return err
	}
	for _, d := range have {
		parts := strings.SplitN(d.Name, "/", 3)
		if d.Info[infoNS] != r.Namespace || d.Info[infoAccount] != account || len(parts) < 3 {
			continue
		}
		// Past the cache, which may still show a User deleted just now: nothing asks again.
		err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: r.Namespace, Name: parts[1]}, &v1alpha1.User{})
		if !apierrors.IsNotFound(err) {
			return err
		}
		return r.LLM.DeleteUser(ctx, parts[1]+ownSuffix)
	}
	return nil
}
