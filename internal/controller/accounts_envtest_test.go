// SPDX-License-Identifier: Apache-2.0

// controller-runtime's envtest does not build on Windows.
//go:build !windows

package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/llm"
	"github.com/lhns/kube-agent-workspaces/internal/names"
	"github.com/lhns/kube-agent-workspaces/internal/render"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

var logged syncBuffer

// intake posts to the controller's intake and returns status and body.
func intake(t *testing.T, token, path string, body any) (int, string) {
	t.Helper()
	b, ok := body.(string)
	if !ok {
		j, err := json.Marshal(body)
		check(err)
		b = string(j)
	}
	var res *http.Response
	eventually(t, "intake", func() bool {
		req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:18082"+path, strings.NewReader(b))
		check(err)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err = http.DefaultClient.Do(req)
		return err == nil
	})
	defer res.Body.Close()
	out, err := io.ReadAll(res.Body)
	check(err)
	return res.StatusCode, string(out)
}

func newUser(t *testing.T, name string) *v1alpha1.User {
	t.Helper()
	u := &v1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Name: names.User(name), Namespace: testNS},
		Spec:       v1alpha1.UserSpec{Name: name},
	}
	if err := suite.c.Create(t.Context(), u); err != nil && !apierrors.IsAlreadyExists(err) {
		t.Fatal(err)
	}
	get(t, u.Name, u)
	return u
}

func addAccount(t *testing.T, req accounts.CreateRequest) *v1alpha1.Account {
	t.Helper()
	status, body := intake(t, intakeToken, accounts.PathCreate, req)
	if status != http.StatusCreated {
		t.Fatal(status, body)
	}
	if strings.Contains(body, req.Key) {
		t.Fatal("the key is in the answer")
	}
	var made accounts.CreateResponse
	check(json.Unmarshal([]byte(body), &made))
	acc := &v1alpha1.Account{}
	get(t, made.ID, acc)
	return acc
}

func waitAccount(t *testing.T, name, what string, f func(*v1alpha1.Account) bool) *v1alpha1.Account {
	t.Helper()
	acc := &v1alpha1.Account{}
	defer func() {
		if t.Failed() {
			t.Logf("account: %+v", acc.Status)
		}
	}()
	eventually(t, "account "+what, func() bool { return suite.c.Get(t.Context(), key(name), acc) == nil && f(acc) })
	return acc
}

func ready(a *v1alpha1.Account) bool { return a.Status.Phase == v1alpha1.AccountReady }

func deploymentsOf(account string) (out []llm.Deployment) {
	suite.llm.change(func() {
		for _, d := range suite.llm.deployments {
			if d.Info[infoAccount] == account {
				out = append(out, d)
			}
		}
	})
	slices.SortFunc(out, func(a, b llm.Deployment) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func keysOf(account string) (out map[string]llm.Key) {
	suite.llm.change(func() {
		out = map[string]llm.Key{}
		for value, k := range suite.llm.keys {
			if k.Metadata[metaAccount] == account {
				out[value] = k
			}
		}
	})
	return out
}

func sandboxAccounts(t *testing.T, ws string) string {
	t.Helper()
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(sandboxGVK)
	get(t, ws, u)
	containers, _, _ := unstructured.NestedSlice(u.Object, "spec", "podTemplate", "spec", "containers")
	env, _, _ := unstructured.NestedSlice(containers[0].(map[string]any), "env")
	for _, e := range env {
		if v := e.(map[string]any); v["name"] == render.EnvAccounts {
			return v["value"].(string)
		}
	}
	return ""
}

// sandboxList is the list of accounts that the sandbox's pod is to show.
func sandboxList(t *testing.T, ws string) string {
	t.Helper()
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(sandboxGVK)
	get(t, ws, u)
	list, _, _ := unstructured.NestedString(u.Object, "spec", "podTemplate", "metadata", "annotations", names.AnnotationAccounts)
	return list
}

// noSecret fails if any object but the Secrets, or the log, holds one of the values.
func noSecret(t *testing.T, values ...string) {
	t.Helper()
	ctx := context.Background()
	var all strings.Builder
	all.WriteString(logged.String())
	for _, kind := range []struct{ version, kind string }{
		{"workspaces.lhns.github.io/v1alpha1", "AccountList"}, {"workspaces.lhns.github.io/v1alpha1", "WorkspaceList"},
		{"workspaces.lhns.github.io/v1alpha1", "UserList"}, {"v1", "ConfigMapList"}, {"v1", "EventList"},
		{"apps/v1", "DeploymentList"}, {"agents.x-k8s.io/v1beta1", "SandboxList"},
	} {
		list := &unstructured.UnstructuredList{}
		list.SetAPIVersion(kind.version)
		list.SetKind(kind.kind)
		check(suite.c.List(ctx, list, client.InNamespace(testNS)))
		b, err := list.MarshalJSON()
		check(err)
		all.Write(b)
	}
	for _, v := range values {
		if strings.Contains(all.String(), v) {
			t.Errorf("a secret is in an object or the log: ...%s", v[len(v)-4:])
		}
	}
}

func TestAccount(t *testing.T) {
	ctx := need(t)
	const secret, second = "sk-ant-api03-made-up-first-0001", "sk-ant-api03-made-up-second-0002"
	user := newUser(t, "erin")
	check(suite.c.Create(ctx, newWS("acc-one", func(w *v1alpha1.Workspace) { w.Spec.Owner = "erin" })))
	waitCost(t, "acc-one", "0", "5")
	proxy := &appsv1.Deployment{}
	get(t, "acc-one-proxy", proxy)
	if sandboxAccounts(t, "acc-one") != "" {
		t.Fatal("accounts without any")
	}
	// A pod from before the account.
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "acc-one", Namespace: testNS, Labels: map[string]string{names.LabelName: "acc-one", names.LabelRole: names.RoleSandbox}},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "session-server", Image: "img:1"}}},
	}
	check(suite.c.Create(ctx, pod))

	acc := addAccount(t, accounts.CreateRequest{User: user.Name, Provider: "anthropic", Label: "Work $(HOME)", Key: secret,
		Models: []string{"claude-opus-5-6", "my-own-model"}, Harnesses: []string{"claude", "opencode"}})
	if acc.Annotations[v1alpha1.AnnotationOmp] == "" {
		t.Error("omp would be added to what the user chose")
	}
	if ref := metav1.GetControllerOf(acc); ref == nil || ref.Kind != "User" || ref.UID != user.UID {
		t.Error("the account is not owned by its user", ref)
	}
	s := &corev1.Secret{}
	get(t, names.AccountSecret(acc.Name), s)
	if !metav1.IsControlledBy(s, acc) || string(s.Data["key"]) != secret {
		t.Error("the Secret is wrong")
	}
	waitAccount(t, acc.Name, "ready", ready)
	full := "u/" + user.Name + "/" + acc.Name + "/claude-opus-5-6"
	d := deploymentsOf(acc.Name)
	if len(d) != 2 || d[0].Name != full || d[0].Model != "anthropic/claude-opus-5-6" || d[0].APIBase != "https://api.anthropic.com" || d[0].APIKey != secret || d[0].Free ||
		d[0].Price == nil || d[0].Price.Output != 20 || d[0].Price.WebSearch != 10 || d[1].Price != nil {
		t.Fatalf("deployments: %d", len(d))
	}
	var own llm.User
	var there bool
	suite.llm.change(func() { own, there = suite.llm.users[user.Name+".own"] })
	if !there || own.MaxBudget != 0 {
		t.Error("the second user", there, own)
	}

	// The sandbox gets a stand-in, its proxy the key that stands for it.
	var value string
	var k llm.Key
	eventually(t, "account key", func() bool {
		for v, got := range keysOf(acc.Name) {
			value, k = v, got
		}
		return value != ""
	})
	ws := &v1alpha1.Workspace{}
	get(t, "acc-one", ws)
	if k.UserID != user.Name+".own" || k.MaxBudget != 0 || k.Aliases["claude-opus-5-6"] != full || len(k.Models) != 2 ||
		!slices.Equal(k.Routes, keyRoutes) || k.Alias != "acc-one-"+string(ws.UID)+"-"+acc.Name {
		t.Errorf("key: %+v", k)
	}
	stored := &corev1.Secret{}
	get(t, "acc-one-accounts", stored)
	if !metav1.IsControlledBy(stored, ws) || render.AccountKey(stored.Data[render.LLMSecretKey], acc.Name) != value {
		t.Error("the sandbox's Secret")
	}
	placeholder := render.AccountPlaceholder(acc.Name)
	eventually(t, "sandbox env", func() bool { return sandboxAccounts(t, "acc-one") != "" })
	// $( is escaped, or Kubernetes would expand it.
	if env := sandboxAccounts(t, "acc-one"); !strings.Contains(env, `"Work $$(HOME)"`) || !strings.Contains(env, placeholder) || strings.Contains(env, value) {
		t.Error("sandbox env", env)
	}
	// The sandbox's pod is to show the list, and the proxy is the one from before the account.
	if list := sandboxList(t, "acc-one"); !strings.Contains(list, `"Work $(HOME)"`) || !strings.Contains(list, placeholder) || strings.Contains(list, value) {
		t.Error("the sandbox's list", list)
	}
	same := &appsv1.Deployment{}
	get(t, "acc-one-proxy", same)
	if same.Generation != proxy.Generation {
		t.Error("the account replaced the proxy")
	}
	// This pod says nothing of following the list, as one of an older image: a restart is needed.
	eventually(t, "restart needed", func() bool {
		return suite.c.Get(ctx, key("acc-one"), ws) == nil && meta.IsStatusConditionFalse(ws.Status.Conditions, v1alpha1.ConditionAccountsApplied)
	})
	if strings.Contains(ws.Status.Message, render.EnvAccounts) {
		t.Error(ws.Status.Message)
	}

	// Nobody else gets it: not their sandboxes, nor through the intake.
	other := newUser(t, "frank")
	check(suite.c.Create(ctx, newWS("acc-other", func(w *v1alpha1.Workspace) { w.Spec.Owner = "frank" })))
	waitCost(t, "acc-other", "0", "5")
	for path, body := range map[string]any{
		accounts.PathKey:  accounts.KeyRequest{User: other.Name, Account: acc.Name, Key: second},
		accounts.PathTest: accounts.TestRequest{User: other.Name, Account: acc.Name},
	} {
		if status, answer := intake(t, intakeToken, path, body); status != http.StatusNotFound {
			t.Error(path, status, answer)
		}
	}
	if sandboxAccounts(t, "acc-other") != "" {
		t.Error("another user's sandbox has the account")
	}
	for _, token := range []string{"", "wrong"} {
		if status, _ := intake(t, token, accounts.PathKey, accounts.KeyRequest{User: user.Name, Account: acc.Name, Key: second}); status != http.StatusUnauthorized {
			t.Error("token", token, status)
		}
	}
	// A body that is no request is not quoted.
	if status, answer := intake(t, intakeToken, accounts.PathCreate, `{"`+second+`":1}`); status != http.StatusBadRequest || strings.Contains(answer, second) {
		t.Error(status, answer)
	}

	// The cost: what the sandbox's key spent.
	suite.llm.change(func() {
		k := suite.llm.keys[value]
		k.Spend = 1.5
		suite.llm.keys[value] = k
	})
	waitAccount(t, acc.Name, "spend", func(a *v1alpha1.Account) bool { return a.Status.Spend == "1.5" })

	// A replaced key reaches LiteLLM without restarting a proxy.
	get(t, "acc-one-proxy", proxy)
	hash := proxy.Spec.Template.Annotations[names.AnnotationConfigHash]
	if status, answer := intake(t, intakeToken, accounts.PathKey, accounts.KeyRequest{User: user.Name, Account: acc.Name, Key: second}); status != http.StatusOK {
		t.Fatal(status, answer)
	}
	eventually(t, "new key in LiteLLM", func() bool {
		d := deploymentsOf(acc.Name)
		return len(d) == 2 && d[0].APIKey == second && d[1].APIKey == second
	})
	get(t, "acc-one-proxy", proxy)
	if proxy.Spec.Template.Annotations[names.AnnotationConfigHash] != hash {
		t.Error("the proxy rolled")
	}

	// An emptied database is filled again.
	suite.llm.change(func() {
		clear(suite.llm.deployments)
		maps.DeleteFunc(suite.llm.keys, func(string, llm.Key) bool { return true })
		delete(suite.llm.users, user.Name+".own")
	})
	eventually(t, "registered again", func() bool {
		_, ok := suite.llm.key(value)
		return ok && len(deploymentsOf(acc.Name)) == 2
	})

	// A test uses the account's key, and only the kind of error leaves.
	suite.llm.change(func() { suite.llm.testSays = "litellm.AuthenticationError: the key " + second + " is wrong" })
	status, answer := intake(t, intakeToken, accounts.PathTest, accounts.TestRequest{User: user.Name, Account: acc.Name})
	if status != http.StatusOK || strings.TrimSpace(answer) != `{"result":"refused"}` {
		t.Error(status, answer)
	}
	var tested llm.Deployment
	suite.llm.change(func() { tested = suite.llm.tested })
	if tested.APIKey != second || tested.Model != "anthropic/claude-haiku-5-5" {
		t.Error("tested", tested.Model)
	}

	noSecret(t, secret, second, value)

	// The sandbox goes: its key goes, what it spent stays with the account.
	suite.llm.change(func() {
		for v := range suite.llm.keys {
			if v == value {
				k := suite.llm.keys[v]
				k.Spend = 2
				suite.llm.keys[v] = k
			}
		}
	})
	check(suite.c.Delete(ctx, ws))
	check(suite.c.Delete(ctx, pod, client.GracePeriodSeconds(0)))
	eventually(t, "key swept", func() bool { return len(keysOf(acc.Name)) == 0 })
	waitAccount(t, acc.Name, "spend kept", func(a *v1alpha1.Account) bool { return a.Status.Spend == "2" && a.Status.DeletedSpend == "2" })

	// Deleting the account takes it out of LiteLLM. Its Secret goes by the owner reference.
	check(suite.c.Delete(ctx, acc))
	eventually(t, "removed", func() bool { return len(deploymentsOf(acc.Name)) == 0 && len(keysOf(acc.Name)) == 0 })
	noSecret(t, secret, second, value)
}

// What LiteLLM would resolve itself is refused in every field a user enters, also in an Account
// changed past the intake.
func TestAccountRefusedValues(t *testing.T) {
	ctx := need(t)
	user := newUser(t, "grace")
	good := accounts.CreateRequest{User: user.Name, Provider: "deepseek", Label: "ok", Key: "sk-made-up-deepseek-1"}
	for _, bad := range []string{"os.environ/LITELLM_MASTER_KEY", "  OS.Environ/X", "oidc/google/x", "OIDC/x", "sk-made\nup-key", "\tos.environ/X", "sk-made-up\x00-key"} {
		for field, change := range map[string]func(*accounts.CreateRequest){
			"key":   func(r *accounts.CreateRequest) { r.Key = bad },
			"label": func(r *accounts.CreateRequest) { r.Label = bad },
			"model": func(r *accounts.CreateRequest) { r.Models = []string{bad} },
		} {
			req := good
			change(&req)
			status, answer := intake(t, intakeToken, accounts.PathCreate, req)
			if status != http.StatusBadRequest || strings.Contains(answer, "MASTER") {
				t.Error(field, bad, status, answer)
			}
		}
		if status, _ := intake(t, intakeToken, accounts.PathTest, accounts.TestRequest{User: user.Name, Provider: "deepseek", Key: good.Key, Model: bad}); status != http.StatusBadRequest {
			t.Error("test model", bad, status)
		}
	}
	var list v1alpha1.AccountList
	check(suite.c.List(ctx, &list, client.InNamespace(testNS)))
	for _, a := range list.Items {
		if a.Spec.User == user.Name {
			t.Error("stored", a.Spec)
		}
	}

	acc := addAccount(t, good)
	waitAccount(t, acc.Name, "ready", ready)
	eventually(t, "patched", func() bool {
		if suite.c.Get(ctx, key(acc.Name), acc) != nil {
			return false
		}
		acc.Spec.Models = []string{"os.environ/LITELLM_MASTER_KEY"}
		return suite.c.Update(ctx, acc) == nil
	})
	waitAccount(t, acc.Name, "failed", func(a *v1alpha1.Account) bool { return a.Status.Phase == v1alpha1.AccountFailed })
	eventually(t, "removed", func() bool { return len(deploymentsOf(acc.Name)) == 0 })
	// The name is what the CRD and the checks allow.
	if err := suite.c.Create(ctx, &v1alpha1.Account{
		ObjectMeta: metav1.ObjectMeta{Name: "short", Namespace: testNS},
		Spec:       v1alpha1.AccountSpec{User: user.Name, Provider: "deepseek", Label: "x", Models: []string{"m"}},
	}); !apierrors.IsInvalid(err) {
		t.Error("name", err)
	}
	check(suite.c.Delete(ctx, acc))
}

// A model LiteLLM has no price for is registered as free, or it would be refused.
func TestAccountUnpricedModel(t *testing.T) {
	ctx := need(t)
	user := newUser(t, "heidi")
	suite.llm.change(func() { suite.llm.unpriced["openrouter/new/model"] = true })
	acc := addAccount(t, accounts.CreateRequest{User: user.Name, Provider: "openrouter", Label: "r", Key: "sk-or-made-up-1", Models: []string{"new/model"}})
	got := waitAccount(t, acc.Name, "ready", ready)
	// The message names the model as the user did.
	if !strings.Contains(got.Status.Message, `"new/model"`) {
		t.Error(got.Status.Message)
	}
	if d := deploymentsOf(acc.Name); len(d) != 1 || !d[0].Free || !strings.Contains(got.Status.Message, "no price") {
		t.Error(got.Status.Message)
	}
	check(suite.c.Delete(ctx, acc))
}

// Deleting a user removes everything. envtest has no garbage collector, so the test does what
// the owner references ask of one.
func TestAccountUserDeleted(t *testing.T) {
	ctx := need(t)
	user := newUser(t, "ivan")
	check(suite.c.Create(ctx, newWS("acc-ivan", func(w *v1alpha1.Workspace) { w.Spec.Owner = "ivan" })))
	waitCost(t, "acc-ivan", "0", "5")
	acc := addAccount(t, accounts.CreateRequest{User: user.Name, Provider: "deepseek", Label: "i", Key: "sk-made-up-ivan-01"})
	waitAccount(t, acc.Name, "ready", ready)
	secret := &corev1.Secret{}
	get(t, names.AccountSecret(acc.Name), secret)
	if !metav1.IsControlledBy(acc, user) || !metav1.IsControlledBy(secret, acc) {
		t.Fatal("not owned: the collector would leave them")
	}
	eventually(t, "set up", func() bool { return len(keysOf(acc.Name)) == 1 && sandboxAccounts(t, "acc-ivan") != "" })

	check(suite.c.Delete(ctx, user))
	// Recreated for the sandbox that remains, with another UID: what was not collected yet is
	// not the new User's.
	again := &v1alpha1.User{}
	eventually(t, "the user again", func() bool { return suite.c.Get(ctx, key(user.Name), again) == nil && again.UID != user.UID })
	// The sandbox loses the stand-in, and with it the way to use the account's key, which goes
	// with the account.
	eventually(t, "not the new user's", func() bool {
		return sandboxAccounts(t, "acc-ivan") == "" && len(deploymentsOf(acc.Name)) == 0
	})
	if status, _ := intake(t, intakeToken, accounts.PathTest, accounts.TestRequest{User: user.Name, Account: acc.Name}); status != http.StatusNotFound {
		t.Error("the new user reaches the old account", status)
	}

	check(suite.c.Delete(ctx, acc))
	check(suite.c.Delete(ctx, secret))
	eventually(t, "all gone", func() bool { return len(deploymentsOf(acc.Name)) == 0 && len(keysOf(acc.Name)) == 0 })
	check(suite.c.Delete(ctx, newWS("acc-ivan")))
}

// With no sandbox left, nothing makes the User again: the second LiteLLM user goes too.
func TestAccountSecondUserDeleted(t *testing.T) {
	ctx := need(t)
	user := newUser(t, "judy")
	acc := addAccount(t, accounts.CreateRequest{User: user.Name, Provider: "deepseek", Label: "j", Key: "sk-made-up-judy-01"})
	waitAccount(t, acc.Name, "ready", ready)
	has := func() (ok bool) {
		suite.llm.change(func() { _, ok = suite.llm.users[user.Name+ownSuffix] })
		return ok
	}
	if !has() {
		t.Fatal("no second user")
	}
	// An account deleted by its user leaves it.
	other := addAccount(t, accounts.CreateRequest{User: user.Name, Provider: "deepseek", Label: "k", Key: "sk-made-up-judy-02"})
	waitAccount(t, other.Name, "ready", ready)
	check(suite.c.Delete(ctx, other))
	eventually(t, "the other gone", func() bool { return len(deploymentsOf(other.Name)) == 0 })
	if !has() {
		t.Fatal("the second user went with one account")
	}

	check(suite.c.Delete(ctx, user))
	check(suite.c.Delete(ctx, acc))
	eventually(t, "gone", func() bool { return len(deploymentsOf(acc.Name)) == 0 && !has() })
}

// A lost Secret is made anew by a new key, as the account's message asks.
func TestAccountLostKey(t *testing.T) {
	ctx := need(t)
	user := newUser(t, "heidi")
	acc := addAccount(t, accounts.CreateRequest{User: user.Name, Provider: "deepseek", Label: "lost", Key: "sk-made-up-deepseek-1"})
	name := names.AccountSecret(acc.Name)
	check(suite.c.Delete(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNS}}))
	const key = "sk-made-up-deepseek-2"
	if status, answer := intake(t, intakeToken, accounts.PathKey, accounts.KeyRequest{User: user.Name, Account: acc.Name, Key: key}); status != http.StatusOK {
		t.Fatal(status, answer)
	}
	made := &corev1.Secret{}
	get(t, name, made)
	get(t, acc.Name, acc)
	if !metav1.IsControlledBy(made, acc) || string(made.Data["key"]) != key {
		t.Error("the new Secret is not the account's")
	}
	check(suite.c.Delete(ctx, acc))
}

// An account from before omp gets it once, where it is offered in OpenCode; what the user takes
// away afterwards stays away.
func TestAccountGetsOmp(t *testing.T) {
	ctx := need(t)
	user := newUser(t, "karl")
	old := func(name string, harnesses ...string) *v1alpha1.Account {
		acc := &v1alpha1.Account{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNS},
			Spec:       v1alpha1.AccountSpec{User: user.Name, Provider: "deepseek", Label: name, Models: []string{"m"}, Harnesses: harnesses},
		}
		check(controllerutil.SetControllerReference(user, acc, suite.c.Scheme()))
		check(suite.c.Create(ctx, acc))
		return acc
	}
	both, claude := old("a0000000000b1", "opencode"), old("a0000000000b2", "claude")
	seen := func(a *v1alpha1.Account) bool { return a.Annotations[v1alpha1.AnnotationOmp] != "" }
	if got := waitAccount(t, both.Name, "looked at", seen); !slices.Equal(got.Spec.Harnesses, []string{"opencode", "omp"}) {
		t.Error(got.Spec.Harnesses)
	}
	if got := waitAccount(t, claude.Name, "looked at", seen); !slices.Equal(got.Spec.Harnesses, []string{"claude"}) {
		t.Error(got.Spec.Harnesses)
	}
	get(t, both.Name, both)
	orig := both.DeepCopy()
	both.Spec.Harnesses = []string{"opencode"}
	check(suite.c.Patch(ctx, both, client.MergeFrom(orig)))
	waitAccount(t, both.Name, "looked at again", func(a *v1alpha1.Account) bool {
		c := meta.FindStatusCondition(a.Status.Conditions, v1alpha1.ConditionRegistered)
		return c != nil && c.ObservedGeneration == a.Generation
	})
	get(t, both.Name, both)
	if slices.Contains(both.Spec.Harnesses, "omp") {
		t.Error("omp came back")
	}
	check(suite.c.Delete(ctx, both))
	check(suite.c.Delete(ctx, claude))
}

// An Account CRD from before omp, which Helm doesn't update: accounts are added without it, and
// get it once the CRD is there.
func TestAccountOldCRD(t *testing.T) {
	ctx := need(t)
	user := newUser(t, "lena")
	// harnesses sets what the CRD allows and waits until the API server goes by it.
	harnesses := func(allowed ...any) {
		eventually(t, "CRD changed", func() bool {
			crd := &unstructured.Unstructured{}
			crd.SetAPIVersion("apiextensions.k8s.io/v1")
			crd.SetKind("CustomResourceDefinition")
			check(suite.c.Get(ctx, client.ObjectKey{Name: "accounts.workspaces.lhns.github.io"}, crd))
			versions, _, _ := unstructured.NestedSlice(crd.Object, "spec", "versions")
			check(unstructured.SetNestedSlice(versions[0].(map[string]any), allowed,
				"schema", "openAPIV3Schema", "properties", "spec", "properties", "harnesses", "items", "enum"))
			check(unstructured.SetNestedSlice(crd.Object, versions, "spec", "versions"))
			return suite.c.Update(ctx, crd) == nil
		})
		probe := &v1alpha1.Account{
			ObjectMeta: metav1.ObjectMeta{Name: "a0000000000c1", Namespace: testNS},
			Spec:       v1alpha1.AccountSpec{User: user.Name, Provider: "deepseek", Label: "probe", Models: []string{"m"}, Harnesses: []string{"omp"}},
		}
		eventually(t, "CRD in use", func() bool {
			err := suite.c.Create(ctx, probe.DeepCopy(), client.DryRunAll)
			return apierrors.IsInvalid(err) != slices.Contains(allowed, any("omp"))
		})
	}
	harnesses("claude", "codex", "opencode")
	restored := false
	defer func() {
		if !restored {
			harnesses("claude", "codex", "opencode", "omp")
		}
	}()

	acc := addAccount(t, accounts.CreateRequest{User: user.Name, Provider: "deepseek", Label: "old", Key: "sk-made-up-lena-01"})
	if !slices.Equal(acc.Spec.Harnesses, []string{"opencode"}) || acc.Annotations[v1alpha1.AnnotationOmp] != "" {
		t.Error(acc.Spec.Harnesses, acc.Annotations)
	}
	waitAccount(t, acc.Name, "ready", ready)

	harnesses("claude", "codex", "opencode", "omp")
	restored = true
	waitAccount(t, acc.Name, "offered in omp", func(a *v1alpha1.Account) bool { return slices.Contains(a.Spec.Harnesses, "omp") })
	check(suite.c.Delete(ctx, acc))
}
