// SPDX-License-Identifier: Apache-2.0

// controller-runtime's envtest does not build on Windows.
//go:build !windows

package gateway

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/yaml"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

// TestAgainstAPIServer runs the gateway as a user that holds exactly its generated Role, for
// what the fake client does not do: permissions, CEL, defaults and write preconditions.
func TestAgainstAPIServer(t *testing.T) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		t.Skip("KUBEBUILDER_ASSETS not set")
	}
	api := &envtest.Environment{CRDDirectoryPaths: []string{"../../config/crd"}, ErrorIfCRDPathMissing: true}
	restCfg, err := api.Start()
	must(t, err)
	t.Cleanup(func() { _ = api.Stop() })
	scheme, err := v1alpha1.Scheme()
	must(t, err)
	admin, err := client.New(restCfg, client.Options{Scheme: scheme})
	must(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	must(t, admin.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: testNS}}))
	b, err := os.ReadFile("../../config/rbac/gateway/role.yaml")
	must(t, err)
	var generated rbacv1.ClusterRole
	must(t, yaml.Unmarshal(b, &generated))
	meta := metav1.ObjectMeta{Name: "gateway", Namespace: testNS}
	must(t, admin.Create(ctx, &rbacv1.Role{ObjectMeta: meta, Rules: generated.Rules}))
	must(t, admin.Create(ctx, &rbacv1.RoleBinding{
		ObjectMeta: meta,
		RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: "gateway"},
		Subjects:   []rbacv1.Subject{{Kind: "User", APIGroup: rbacv1.GroupName, Name: "gateway"}},
	}))

	home := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("home")) }))
	t.Cleanup(home.Close)
	target, err := url.Parse(home.URL)
	must(t, err)
	as := rest.CopyConfig(restCfg)
	as.Impersonate = rest.ImpersonationConfig{UserName: "gateway"}
	direct, users, err := Clients(ctx, as, testNS)
	must(t, err)
	cfg, err := config.Parse([]byte(testConfig))
	must(t, err)
	h, err := New(Options{
		Namespace: testNS, Config: cfg, TrustedCIDRs: []string{"192.0.2.0/24"},
		Client: direct, Users: users, Home: func(string) *url.URL { return target },
	})
	must(t, err)
	e := &env{h: h, c: admin}

	// First sign-in, with an informer that lags.
	for range 3 {
		expect(t, e.do("GET", "/", "", "Accept", "text/html"), 200, "Starting")
	}
	u := &v1alpha1.User{}
	must(t, admin.Get(ctx, client.ObjectKey{Namespace: testNS, Name: names.User("alice")}, u))
	u.Status.Conditions = []metav1.Condition{{Type: v1alpha1.ConditionReady, Status: metav1.ConditionTrue, Reason: "Running", LastTransitionTime: metav1.Now()}}
	must(t, admin.Status().Update(ctx, u))
	deadline := time.Now().Add(10 * time.Second)
	for e.do("GET", "/", "").Body.String() != "home" {
		if time.Now().After(deadline) {
			t.Fatal("ready home server not proxied")
		}
		time.Sleep(50 * time.Millisecond)
	}

	expect(t, e.change("POST", "workspaces", `{"name":"demo","storage":"2Gi"}`), 201, `"powerState":"On"`, `"phase":"Starting"`)
	expect(t, e.change("POST", "workspaces", `{"name":"demo"}`), 409, codeConflict)
	// The cluster's words, without the object's name.
	rec := e.change("POST", "workspaces", `{"name":"ref","repository":{"url":"https://github.com/a/b","ref":"-x"}}`)
	expect(t, rec, 400, codeInvalid)
	if strings.Contains(rec.Body.String(), names.Suffix("alice")) {
		t.Error(rec.Body)
	}
	expect(t, e.change("PATCH", "workspaces/demo", `{"powerState":"Off","storage":"3Gi"}`), 200, `"powerState":"Off"`, `"storage":"3Gi"`)
	expect(t, e.change("PATCH", "workspaces/demo", `{"storage":"1Gi"}`), 400, "can only grow")
	// The names a project may have pass the CRD too.
	expect(t, e.change("POST", "workspaces", `{"name":"proj","project":{"kind":"clone","url":"https://codeberg.org/me/.github","name":"Ünï <x>","branch":"a/b"}}`), 201, `"folder":".github"`)
	expect(t, e.change("POST", "workspaces/proj/projects", `{"kind":"existing","name":"My Föld er"}`), 201)
	expect(t, e.change("POST", "workspaces/proj/projects", `{"kind":"clone","url":"https://example.org/a/b"}`), 201)
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/proj/projects", ""), 200, `"answered":false`, "My Föld er", "/workspace/b")
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/proj", ""), 200, `"gitServers":["codeberg.org","example.org"]`)
	// The longest name makes an object that the CRD takes.
	expect(t, e.change("POST", "workspaces", `{"name":"`+strings.Repeat("a", names.MaxName(testNS))+`"}`), 201)
	expect(t, e.change("POST", "workspaces", `{"name":"demo"}`, asBob...), 201, `"name":"demo"`)

	// A workspace that is replaced between the ownership check and the write stays untouched.
	stale := &v1alpha1.Workspace{}
	key := client.ObjectKey{Namespace: testNS, Name: names.Object("demo", "alice")}
	must(t, admin.Get(ctx, key, stale))
	must(t, admin.Delete(ctx, stale.DeepCopy()))
	must(t, admin.Create(ctx, workspace(key.Name, "bob")))
	for _, method := range []string{"PATCH", "DELETE"} {
		behind := h.o.Client
		h.o.Client = &staleGet{Client: behind, ws: stale}
		rec := e.change(method, "workspaces/demo", `{"powerState":"Off"}`)
		h.o.Client = behind
		expect(t, rec, 404, codeNotFound)
	}
	now := &v1alpha1.Workspace{}
	must(t, admin.Get(ctx, key, now))
	if now.Spec.Owner != "bob" || now.Spec.PowerState != v1alpha1.PowerOn || !now.DeletionTimestamp.IsZero() {
		t.Fatal("another user's workspace changed", now.Spec)
	}

	// Accounts: the gateway reads, changes and deletes its user's, and has no rights on Secrets.
	cfg.Accounts = &config.Accounts{Intake: "http://127.0.0.1:1"}
	must(t, admin.Get(ctx, client.ObjectKeyFromObject(u), u))
	acc := &v1alpha1.Account{
		ObjectMeta: metav1.ObjectMeta{Name: "a0123456789ab", Namespace: testNS, OwnerReferences: []metav1.OwnerReference{
			{APIVersion: v1alpha1.GroupVersion.String(), Kind: "User", Name: u.Name, UID: u.UID, Controller: new(true)},
		}},
		Spec: v1alpha1.AccountSpec{User: u.Name, Provider: "deepseek", Label: "mine", Models: []string{"m"}, Harnesses: []string{"opencode"}},
	}
	must(t, admin.Create(ctx, acc))
	expect(t, e.do("GET", "/.kaw/api/v1/accounts", ""), 200, `"id":"a0123456789ab"`)
	expect(t, e.change("PATCH", "accounts/a0123456789ab", `{"label":"other","harnesses":[]}`), 200, `"label":"other"`)
	expect(t, e.change("PATCH", "accounts/a0123456789ab", `{"label":"x"}`, asBob...), 404)
	expect(t, e.change("DELETE", "accounts/a0123456789ab", "", asBob...), 404)
	expect(t, e.change("DELETE", "accounts/a0123456789ab", ""), 202)
	if err := direct.Get(ctx, client.ObjectKey{Namespace: testNS, Name: "account-a0123456789ab"}, &corev1.Secret{}); !apierrors.IsForbidden(err) {
		t.Error("the gateway reads Secrets", err)
	}

	// A kept disk: listed from the User, and all the gateway can do is ask.
	must(t, admin.Get(ctx, client.ObjectKeyFromObject(u), u))
	u.Status.Disks = []v1alpha1.Disk{{Name: "old", Storage: "2Gi", UID: "uid-old", CreatedAt: metav1.Now()}}
	must(t, admin.Status().Update(ctx, u))
	deadline = time.Now().Add(10 * time.Second)
	for !strings.Contains(e.do("GET", "/.kaw/api/v1/disks", "").Body.String(), `"old"`) {
		if time.Now().After(deadline) {
			t.Fatal("disk not listed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	for range 2 {
		expect(t, e.change("DELETE", "disks/old", ""), 202)
	}
	request := &v1alpha1.DiskDeletion{}
	must(t, admin.Get(ctx, client.ObjectKey{Namespace: testNS, Name: "disk-uid-old"}, request))
	changed := request.DeepCopy()
	changed.Spec.Workspace = "demo"
	if err := admin.Update(ctx, changed); !apierrors.IsInvalid(err) {
		t.Error("request changed:", err)
	}

	// A restore passes the CRD, and what it names stays.
	must(t, admin.Get(ctx, client.ObjectKeyFromObject(u), u))
	u.Status.Disks = []v1alpha1.Disk{{
		Name: "back", Storage: "2Gi", UID: "uid-back", CreatedAt: metav1.Now(),
		Repository: &v1alpha1.Repository{URL: "https://github.com/a/b"},
	}}
	must(t, admin.Status().Update(ctx, u))
	expect(t, e.change("POST", "workspaces", `{"name":"back","restore":true}`), 201, `"storage":"2Gi"`, `"url":"https://github.com/a/b"`)
	restored := &v1alpha1.Workspace{}
	must(t, admin.Get(ctx, client.ObjectKey{Namespace: testNS, Name: "back"}, restored))
	restored.Spec.RestoreVolumeUID = ""
	if err := admin.Update(ctx, restored); !apierrors.IsInvalid(err) {
		t.Error("restoreVolumeUID removed:", err)
	}

	// The Role reaches no further.
	for name, err := range map[string]error{
		"secrets":        direct.List(ctx, &corev1.SecretList{}, client.InNamespace(testNS)),
		"delete users":   direct.Delete(ctx, u),
		"user status":    direct.Status().Update(ctx, u),
		"other objects":  direct.List(ctx, &corev1.PodList{}, client.InNamespace(testNS)),
		"list volumes":   direct.List(ctx, &corev1.PersistentVolumeClaimList{}, client.InNamespace(testNS)),
		"delete volume":  direct.Delete(ctx, &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "demo-home", Namespace: testNS}}),
		"get request":    direct.Get(ctx, client.ObjectKeyFromObject(request), &v1alpha1.DiskDeletion{}),
		"delete request": direct.Delete(ctx, request),
	} {
		if !apierrors.IsForbidden(err) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// The setup: made and changed with exactly this Role, also at the size that is allowed and
	// with what the cluster writes longest.
	const owner = "alice"
	first := read[setupSaved](t, e.change("PUT", "setup/file", `{"path":"a&<b>","content":"one"}`), 200)
	big := `{"path":"big","content":"` + strings.Repeat("<", 890_000) + `"}`
	second := read[setupSaved](t, e.change("PUT", "setup/file", big), 200)
	expect(t, e.change("PUT", "setup/file", `{"path":"more","content":"`+strings.Repeat("&", 20_000)+`"}`), 400, "900 KB fit")
	expect(t, e.change("PUT", "setup/file", `{"path":"a&<b>","version":"`+first.File.Version+`","content":"two"}`), 200)
	expect(t, e.change("PUT", "setup/file", `{"path":"a&<b>","version":"`+first.File.Version+`","content":"three"}`), 409, "another window")
	expect(t, e.change("DELETE", "setup/file?path=big&version="+second.File.Version, ""), 200)
	expect(t, e.change("PUT", "setup/script", `{"content":"mise install\n"}`), 200)
	stored := &v1alpha1.Setup{}
	must(t, admin.Get(ctx, client.ObjectKey{Namespace: testNS, Name: names.User(owner)}, stored))
	if len(stored.Spec.Files) != 1 || string(stored.Spec.Files["a&<b>"].Content) != "two" || string(stored.Spec.Script.Content) != "mise install\n" ||
		metav1.GetControllerOf(stored) == nil {
		t.Errorf("%+v", stored)
	}
	for name, err := range map[string]error{
		"list setups":   direct.List(ctx, &v1alpha1.SetupList{}, client.InNamespace(testNS)),
		"delete setups": direct.Delete(ctx, stored),
		"update setups": direct.Update(ctx, stored),
		"patch users":   direct.Patch(ctx, u, client.RawPatch(types.MergePatchType, []byte(`{"spec":{"budget":"1000"}}`))),
		"update users":  direct.Update(ctx, u),
	} {
		if !apierrors.IsForbidden(err) {
			t.Errorf("%s: %v", name, err)
		}
	}

	// The CRD of a version before projects, which would drop them without a word.
	old := &unstructured.Unstructured{}
	old.SetAPIVersion("apiextensions.k8s.io/v1")
	old.SetKind("CustomResourceDefinition")
	must(t, admin.Get(ctx, client.ObjectKey{Name: "workspaces.workspaces.lhns.github.io"}, old))
	versions, _, _ := unstructured.NestedSlice(old.Object, "spec", "versions")
	unstructured.RemoveNestedField(versions[0].(map[string]any), "schema", "openAPIV3Schema", "properties", "spec", "properties", "projects")
	must(t, unstructured.SetNestedSlice(old.Object, versions, "spec", "versions"))
	must(t, admin.Update(ctx, old))
	deadline = time.Now().Add(20 * time.Second)
	for e.change("POST", "workspaces/proj/projects", `{"kind":"folder","name":"late"}`).Code != 503 {
		if time.Now().After(deadline) {
			t.Fatal("a project that isn't kept is accepted")
		}
		time.Sleep(200 * time.Millisecond)
	}
	expect(t, e.change("POST", "workspaces", `{"name":"late","project":{"kind":"folder","name":"late"}}`), 503, "update the platform's CRDs")
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/late", ""), 404)

	// CRDs from before the setup: what can't be kept is refused, and nothing is dropped.
	without := func(crd string, path ...string) {
		old := &unstructured.Unstructured{}
		old.SetAPIVersion("apiextensions.k8s.io/v1")
		old.SetKind("CustomResourceDefinition")
		must(t, admin.Get(ctx, client.ObjectKey{Name: crd}, old))
		versions, _, _ := unstructured.NestedSlice(old.Object, "spec", "versions")
		unstructured.RemoveNestedField(versions[0].(map[string]any), append([]string{"schema", "openAPIV3Schema", "properties", "spec", "properties"}, path...)...)
		must(t, unstructured.SetNestedSlice(old.Object, versions, "spec", "versions"))
		must(t, admin.Update(ctx, old))
	}
	until := func(what string, f func() bool) {
		for deadline := time.Now().Add(20 * time.Second); !f(); time.Sleep(200 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatal(what)
			}
		}
	}
	const update = "Your setup can't be saved yet: the administrator has to update the platform"
	without("workspaces.workspaces.lhns.github.io", "useSetup")
	n := 0
	until("a switch that isn't kept is accepted", func() bool {
		n++
		return e.change("PATCH", "workspaces/proj", fmt.Sprintf(`{"useSetup":%v}`, n%2 == 0)).Code == 503
	})
	expect(t, e.change("PATCH", "workspaces/proj", `{"useSetup":true}`), 503, update)
	expect(t, e.change("POST", "workspaces", `{"name":"wanted","useSetup":true}`), 503, update)
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/wanted", ""), 404)
	// Nobody asked for the setup here.
	expect(t, e.change("POST", "workspaces", `{"name":"unasked"}`), 201, `"useSetup":false`)

	without("setups.workspaces.lhns.github.io", "files", "additionalProperties", "properties", "executable")
	until("a field that isn't kept is accepted", func() bool {
		n++
		return e.change("PUT", "setup/file", fmt.Sprintf(`{"path":"x%d","content":"","executable":true}`, n)).Code == 503
	})
	expect(t, e.change("PUT", "setup/file", `{"path":"run","content":"","executable":true}`), 503, update)
	expect(t, e.do("GET", "/.kaw/api/v1/setup", ""), 200)
	if strings.Contains(e.do("GET", "/.kaw/api/v1/setup", "").Body.String(), `"path":"run"`) {
		t.Error("something of it was stored")
	}

	// And none at all.
	crd := &unstructured.Unstructured{}
	crd.SetAPIVersion("apiextensions.k8s.io/v1")
	crd.SetKind("CustomResourceDefinition")
	crd.SetName("setups.workspaces.lhns.github.io")
	must(t, admin.Delete(ctx, crd))
	until("a setup is saved without its CRD", func() bool {
		n++
		rec := e.change("PUT", "setup/file", fmt.Sprintf(`{"path":"y%d","content":""}`, n))
		return rec.Code == 503 && strings.Contains(rec.Body.String(), "update the platform")
	})
}

// staleGet answers the first read with what was there before.
type staleGet struct {
	client.Client
	ws   *v1alpha1.Workspace
	read bool
}

func (s *staleGet) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if ws, ok := obj.(*v1alpha1.Workspace); ok && !s.read {
		s.read = true
		s.ws.DeepCopyInto(ws)
		return nil
	}
	return s.Client.Get(ctx, key, obj, opts...)
}
