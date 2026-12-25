// SPDX-License-Identifier: Apache-2.0

// controller-runtime's envtest does not build on Windows.
//go:build !windows

package controller

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/llm"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

// fakeLLM is LiteLLM as far as the controller sees it.
type fakeLLM struct {
	mu    sync.Mutex
	users map[string]llm.User
	keys  map[string]llm.Key // by value; the ID is "id-" and the value
	down  bool
	// writes counts the calls that change something.
	writes int
	// deployments by ID; unpriced names the models without a known price.
	deployments map[string]llm.Deployment
	unpriced    map[string]bool
	// testSays is the error of the next tests, and tested what was last tested.
	testSays string
	tested   llm.Deployment
}

func newFakeLLM() *fakeLLM {
	return &fakeLLM{users: map[string]llm.User{}, keys: map[string]llm.Key{}, deployments: map[string]llm.Deployment{}, unpriced: map[string]bool{}}
}

func (f *fakeLLM) Deployments(context.Context) ([]llm.Deployment, error) {
	unlock, err := f.locked(false)
	if err != nil {
		return nil, err
	}
	defer unlock()
	var out []llm.Deployment
	for _, d := range f.deployments {
		// As the client reads them: no parameters.
		out = append(out, llm.Deployment{ID: d.ID, Name: d.Name, Info: maps.Clone(d.Info), Priced: d.Free || !f.unpriced[d.Model]})
	}
	return out, nil
}

func (f *fakeLLM) CreateDeployment(_ context.Context, d llm.Deployment) error {
	unlock, err := f.locked(true)
	if err != nil {
		return err
	}
	defer unlock()
	if _, ok := f.deployments[d.ID]; ok {
		return errors.New("id taken")
	}
	f.deployments[d.ID] = d
	return nil
}

func (f *fakeLLM) DeleteDeployment(_ context.Context, id string) error {
	unlock, err := f.locked(true)
	if err != nil {
		return err
	}
	defer unlock()
	delete(f.deployments, id)
	return nil
}

func (f *fakeLLM) TestDeployment(_ context.Context, d llm.Deployment) (string, error) {
	unlock, err := f.locked(false)
	if err != nil {
		return "", err
	}
	defer unlock()
	f.tested = d
	return f.testSays, nil
}

var errDown = errors.New("LiteLLM is not reachable")

func (f *fakeLLM) locked(write bool) (func(), error) {
	f.mu.Lock()
	if f.down {
		f.mu.Unlock()
		return nil, errDown
	}
	if write {
		f.writes++
	}
	return f.mu.Unlock, nil
}

func (f *fakeLLM) User(_ context.Context, id string) (*llm.User, error) {
	unlock, err := f.locked(false)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if u, ok := f.users[id]; ok {
		return &u, nil
	}
	return nil, nil
}

func (f *fakeLLM) setUser(id string, u llm.User) error {
	unlock, err := f.locked(true)
	if err != nil {
		return err
	}
	defer unlock()
	u.Spend = f.users[id].Spend // as in LiteLLM, settings leave the spend alone
	f.users[id] = u
	return nil
}

func (f *fakeLLM) CreateUser(_ context.Context, id string, u llm.User) error { return f.setUser(id, u) }
func (f *fakeLLM) UpdateUser(_ context.Context, id string, u llm.User) error { return f.setUser(id, u) }

func (f *fakeLLM) DeleteUser(_ context.Context, id string) error {
	unlock, err := f.locked(true)
	if err != nil {
		return err
	}
	defer unlock()
	delete(f.users, id)
	return nil
}

func (f *fakeLLM) Key(_ context.Context, value string) (*llm.Key, error) {
	unlock, err := f.locked(false)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if k, ok := f.keys[value]; ok {
		return &k, nil
	}
	return nil, nil
}

func (f *fakeLLM) CreateKey(_ context.Context, value string, k llm.Key) error {
	unlock, err := f.locked(true)
	if err != nil {
		return err
	}
	defer unlock()
	if _, ok := f.users[k.UserID]; !ok {
		return errors.New("key before its user")
	}
	for _, o := range f.keys {
		if o.Alias == k.Alias {
			return errors.New("alias taken")
		}
	}
	k.ID = "id-" + value
	f.keys[value] = k
	return nil
}

func (f *fakeLLM) UpdateKey(_ context.Context, value string, k llm.Key) error {
	unlock, err := f.locked(true)
	if err != nil {
		return err
	}
	defer unlock()
	cur := f.keys[value]
	cur.UserID, cur.Models, cur.Aliases, cur.Routes, cur.MaxBudget = k.UserID, k.Models, k.Aliases, k.Routes, k.MaxBudget
	f.keys[value] = cur
	return nil
}

func (f *fakeLLM) Keys(context.Context) ([]llm.Key, error) {
	unlock, err := f.locked(false)
	if err != nil {
		return nil, err
	}
	defer unlock()
	return slices.Collect(maps.Values(f.keys)), nil
}

func (f *fakeLLM) DeleteKey(_ context.Context, id string) error {
	unlock, err := f.locked(true)
	if err != nil {
		return err
	}
	defer unlock()
	delete(f.keys, strings.TrimPrefix(id, "id-"))
	return nil
}

func (f *fakeLLM) FiltersModelCalls(context.Context) (bool, error) {
	unlock, err := f.locked(false)
	if err != nil {
		return false, err
	}
	defer unlock()
	return true, nil
}

func (f *fakeLLM) change(do func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	do()
}

func (f *fakeLLM) key(value string) (k llm.Key, ok bool) {
	f.change(func() { k, ok = f.keys[value] })
	return k, ok
}

func keyOf(t *testing.T, ws string) string {
	t.Helper()
	s := &corev1.Secret{}
	get(t, ws+"-llm", s)
	return string(s.Data["key"])
}

// waitCost waits for the status to say this, with the condition True.
func waitCost(t *testing.T, name, spend, budget string) *v1alpha1.Workspace {
	t.Helper()
	ws := &v1alpha1.Workspace{}
	eventually(t, name+" cost "+spend+"/"+budget, func() bool {
		return suite.c.Get(t.Context(), key(name), ws) == nil && ws.Status.Cost != nil &&
			*ws.Status.Cost == v1alpha1.Cost{Spend: spend, Budget: budget} &&
			meta.IsStatusConditionTrue(ws.Status.Conditions, v1alpha1.ConditionModelsReady)
	})
	return ws
}

func TestKey(t *testing.T) {
	ctx := need(t)
	check(suite.c.Create(ctx, newWS("keyed", func(w *v1alpha1.Workspace) { w.Spec.Owner = "carol" })))
	ws := waitCost(t, "keyed", "0", "5")
	value := keyOf(t, "keyed")
	if !strings.HasPrefix(value, "sk-") || len(value) < 24 {
		t.Error("key value")
	}
	s := &corev1.Secret{}
	get(t, "keyed-llm", s)
	if !metav1.IsControlledBy(s, ws) {
		t.Error("the Secret is not owned")
	}
	user := names.User("carol")
	k, _ := suite.llm.key(value)
	if k.Alias != "keyed-"+string(ws.UID) || k.UserID != user || k.MaxBudget != 5 || !slices.Equal(k.Models, []string{"deepseek/deepseek-v4-pro"}) ||
		!slices.Equal(k.Routes, keyRoutes) || k.Metadata[metaWorkspace] != "keyed" || k.Metadata[metaUID] != string(ws.UID) {
		t.Errorf("key: %+v", k)
	}
	var u llm.User
	suite.llm.change(func() { u = suite.llm.users[user] })
	if u != (llm.User{MaxBudget: 20, BudgetDuration: "30d"}) {
		t.Errorf("user: %+v", u)
	}

	// The spend as LiteLLM counts it, then a raised budget and a changed user budget.
	suite.llm.change(func() {
		k := suite.llm.keys[value]
		k.Spend = 0.020195999999999992
		suite.llm.keys[value] = k
	})
	waitCost(t, "keyed", "0.020196", "5")
	check(update(t, "keyed", func(w *v1alpha1.Workspace) { w.Spec.Budget = "7.50" }))
	waitCost(t, "keyed", "0.020196", "7.5")
	if k, _ := suite.llm.key(value); k.MaxBudget != 7.5 {
		t.Error("budget not raised", k.MaxBudget)
	}
	owner := &v1alpha1.User{}
	eventually(t, "user budget", func() bool {
		if suite.c.Get(ctx, key(user), owner) != nil {
			return false
		}
		owner.Spec.Budget = "30"
		return suite.c.Update(ctx, owner) == nil
	})
	eventually(t, "user updated", func() (ok bool) {
		suite.llm.change(func() { ok = suite.llm.users[user].MaxBudget == 30 })
		return ok
	})

	// The user's month, also with a changed budget.
	suite.llm.change(func() {
		u := suite.llm.users[user]
		u.Spend = 1.25
		suite.llm.users[user] = u
	})
	eventually(t, "user cost", func() bool {
		return suite.c.Get(ctx, key(user), owner) == nil && owner.Status.Cost != nil &&
			*owner.Status.Cost == v1alpha1.Cost{Spend: "1.25", Budget: "30"}
	})

	// Drift is put right; nothing else is written.
	suite.llm.change(func() {
		k := suite.llm.keys[value]
		k.Routes = []string{"llm_api_routes"}
		suite.llm.keys[value] = k
	})
	eventually(t, "routes restored", func() bool { k, _ := suite.llm.key(value); return slices.Equal(k.Routes, keyRoutes) })
}

// A deleted Secret gets a new key, which keeps what the old one spent.
func TestNewKeyKeepsSpend(t *testing.T) {
	ctx := need(t)
	check(suite.c.Create(ctx, newWS("renewed")))
	waitCost(t, "renewed", "0", "5")
	old := keyOf(t, "renewed")
	suite.llm.change(func() {
		k := suite.llm.keys[old]
		k.Spend = 3
		suite.llm.keys[old] = k
	})
	check(suite.c.Delete(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "renewed-llm", Namespace: testNS}}))
	// Nothing watches Secrets: the resync brings it back.
	waitCost(t, "renewed", "3", "5")
	value := keyOf(t, "renewed")
	if _, ok := suite.llm.key(old); ok || value == old {
		t.Error("the old key stayed")
	}
}

func TestLiteLLMDownDoesNotBlock(t *testing.T) {
	ctx := need(t)
	suite.llm.change(func() { suite.llm.down = true })
	defer suite.llm.change(func() { suite.llm.down = false })
	check(suite.c.Create(ctx, newWS("offline")))
	startPods(t, "offline")
	ws := waitPhase(t, "offline", v1alpha1.PhaseRunning, "")
	eventually(t, "the condition", func() bool {
		get(t, "offline", ws)
		c := meta.FindStatusCondition(ws.Status.Conditions, v1alpha1.ConditionModelsReady)
		return c != nil && c.Status == metav1.ConditionFalse && strings.Contains(c.Message, "not reachable")
	})
	if ws.Status.Cost != nil || ws.Status.Phase != v1alpha1.PhaseRunning {
		t.Errorf("%+v", ws.Status)
	}
	suite.llm.change(func() { suite.llm.down = false })
	waitCost(t, "offline", "0", "5")
}

func TestSweep(t *testing.T) {
	ctx := need(t)
	check(suite.c.Create(ctx, newWS("swept")))
	ws := waitCost(t, "swept", "0", "5")
	value := keyOf(t, "swept")
	// Keys of others: without our marker, and of another namespace's installation.
	suite.llm.change(func() {
		suite.llm.keys["by-hand"] = llm.Key{ID: "id-by-hand", Alias: "laptop"}
		suite.llm.keys["elsewhere"] = llm.Key{ID: "id-elsewhere", Alias: "a-1", Metadata: map[string]string{metaNamespace: "other", metaWorkspace: "a", metaUID: "1"}}
	})
	check(suite.c.Delete(ctx, ws))
	eventually(t, "key deleted", func() bool { _, ok := suite.llm.key(value); return !ok })
	for _, other := range []string{"by-hand", "elsewhere"} {
		if _, ok := suite.llm.key(other); !ok {
			t.Error("deleted a key that is not ours:", other)
		}
	}
}

func TestBudgetPattern(t *testing.T) {
	ctx := need(t)
	for i, bad := range []string{"0", "0.00", "-1", "1e3", "Inf", "1.1234567", "0.1234567", "007", "$5"} {
		ws := newWS("bad-budget-"+strconv.Itoa(i), func(w *v1alpha1.Workspace) { w.Spec.Budget = bad })
		if err := suite.c.Create(ctx, ws); err == nil {
			t.Error("accepted", bad)
			check(suite.c.Delete(ctx, ws, client.GracePeriodSeconds(0)))
		}
		u := &v1alpha1.User{ObjectMeta: metav1.ObjectMeta{Name: names.User("bad-budget"), Namespace: testNS}, Spec: v1alpha1.UserSpec{Name: "bad-budget", Budget: bad}}
		if err := suite.c.Create(ctx, u); err == nil {
			t.Error("accepted for a user", bad)
			check(suite.c.Delete(ctx, u))
		}
	}
}

// The proxy learns the address of LiteLLM's Service, also when that appears later.
func TestLiteLLMAddress(t *testing.T) {
	ctx := need(t)
	check(suite.c.Create(ctx, newWS("address")))
	cm := &corev1.ConfigMap{}
	get(t, "address-proxy", cm)
	if !strings.Contains(cm.Data["tls.yaml"], "10.0.0.0/8") || !strings.Contains(cm.Data["tls.yaml"], "llm.workspaces.svc") {
		t.Error(cm.Data["tls.yaml"])
	}
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "llm", Namespace: testNS},
		Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 4000}}},
	}
	check(suite.c.Create(ctx, svc))
	defer func() { check(suite.c.Delete(ctx, svc)) }()
	if !strings.HasPrefix(svc.Spec.ClusterIP, "10.") {
		t.Skip("the test's Services are not in 10.0.0.0/8: ", svc.Spec.ClusterIP)
	}
	eventually(t, "the address cut out", func() bool {
		return suite.c.Get(ctx, key("address-proxy"), cm) == nil && !strings.Contains(cm.Data["tls.yaml"], "10.0.0.0/8") &&
			strings.Contains(cm.Data["sni.yaml"], "10.0.0.0/8")
	})
}
