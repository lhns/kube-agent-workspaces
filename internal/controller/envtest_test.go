// SPDX-License-Identifier: Apache-2.0

// controller-runtime's envtest does not build on Windows.
//go:build !windows

package controller

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	storagev1 "k8s.io/api/storage/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	"sigs.k8s.io/yaml"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

const (
	testNS      = "workspaces"
	intakeToken = "test-token-of-the-intake"
)

const testConfig = `
profiles:
  default:
    image: img:1
    storage: 1Gi
    storageClassName: expandable
    vendorHosts: [api.anthropic.com]
    allowedHosts: [github.com]
grants:
  - name: deepseek
    hosts: [api.deepseek.com]
    secret: {name: open-model, key: key}
    env: DEEPSEEK_API_KEY
  - name: docs
    hosts: [docs.example.com]
litellm:
  service: llm
  models: [{name: deepseek/deepseek-v4-pro}]
  workspaceBudget: "5"
  userBudget: "20"
keptDisks:
  days: 14
accounts:
  intake: http://127.0.0.1:18082
`

var suite struct {
	c   client.Client // admin, uncached
	llm *fakeLLM
	// configMapReads are the Accept headers of the manager's lists and watches of ConfigMaps.
	configMapReads func() []string
}

// TestMain runs the manager as a user that holds exactly the generated Role, so a missing
// permission fails here and not first in a cluster.
func TestMain(m *testing.M) {
	if os.Getenv("KUBEBUILDER_ASSETS") == "" {
		os.Exit(m.Run()) // envtest cases skip themselves
	}
	// All that is logged, to see that no secret is in it (accounts_envtest_test.go).
	var w io.Writer = &logged
	if os.Getenv("TEST_LOG") != "" {
		w = io.MultiWriter(&logged, os.Stderr)
	}
	handler := slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug})
	slog.SetDefault(slog.New(handler))
	ctrl.SetLogger(logr.FromSlogHandler(handler))
	env := &envtest.Environment{
		CRDDirectoryPaths:     []string{"../../config/crd", "testdata"},
		ErrorIfCRDPathMissing: true,
	}
	admin, err := env.Start()
	check(err)
	scheme, err := v1alpha1.Scheme()
	check(err)
	suite.c, err = client.New(admin, client.Options{Scheme: scheme})
	check(err)

	ctx, cancel := context.WithCancel(context.Background())
	grantRole(ctx)

	cfg, err := config.Parse([]byte(testConfig))
	check(err)
	as := rest.CopyConfig(admin)
	as.Impersonate = rest.ImpersonationConfig{UserName: "controller"}
	var mu sync.Mutex
	var reads []string
	as.Wrap(func(next http.RoundTripper) http.RoundTripper {
		return roundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/configmaps") {
				mu.Lock()
				reads = append(reads, r.Header.Get("Accept"))
				mu.Unlock()
			}
			return next.RoundTrip(r)
		})
	})
	suite.configMapReads = func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(reads)
	}
	suite.llm = newFakeLLM()
	costInterval, keyRetry, sweepInterval = 200*time.Millisecond, 100*time.Millisecond, 200*time.Millisecond
	resync = time.Second
	quotaRetry = time.Second
	mgr, err := NewManager(as, cfg, Options{Namespace: testNS, MetricsAddr: "0", HealthAddr: "0", LLM: suite.llm,
		IntakeAddr: "127.0.0.1:18082", IntakeToken: intakeToken})
	check(err)
	done := make(chan struct{})
	go func() {
		defer close(done)
		check(mgr.Start(ctx))
	}()
	code := m.Run()
	cancel()
	<-done
	if err := env.Stop(); err != nil {
		println("envtest stop:", err.Error())
	}
	os.Exit(code)
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func grantRole(ctx context.Context) {
	check(suite.c.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: testNS}}))
	b, err := os.ReadFile("../../config/rbac/role.yaml")
	check(err)
	var generated rbacv1.ClusterRole
	check(yaml.Unmarshal(b, &generated))
	meta := metav1.ObjectMeta{Name: "controller", Namespace: testNS}
	check(suite.c.Create(ctx, &rbacv1.Role{ObjectMeta: meta, Rules: generated.Rules}))
	check(suite.c.Create(ctx, &rbacv1.RoleBinding{
		ObjectMeta: meta,
		RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: "controller"},
		Subjects:   []rbacv1.Subject{{Kind: "User", APIGroup: rbacv1.GroupName, Name: "controller"}},
	}))
}

func need(t *testing.T) context.Context {
	t.Helper()
	if suite.c == nil {
		t.Skip("KUBEBUILDER_ASSETS not set")
	}
	return t.Context()
}

func newWS(name string, mod ...func(*v1alpha1.Workspace)) *v1alpha1.Workspace {
	ws := &v1alpha1.Workspace{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNS},
		Spec:       v1alpha1.WorkspaceSpec{Owner: "alice"},
	}
	for _, f := range mod {
		f(ws)
	}
	return ws
}

func key(name string) client.ObjectKey { return client.ObjectKey{Namespace: testNS, Name: name} }

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

func get(t *testing.T, name string, obj client.Object) {
	t.Helper()
	eventually(t, "get "+name, func() bool { return suite.c.Get(t.Context(), key(name), obj) == nil })
}

func waitPhase(t *testing.T, name string, want v1alpha1.Phase, message string) *v1alpha1.Workspace {
	t.Helper()
	ws := &v1alpha1.Workspace{}
	defer func() {
		if t.Failed() {
			t.Logf("status: %+v", ws.Status)
		}
	}()
	eventually(t, name+" phase "+string(want)+" "+message, func() bool {
		return suite.c.Get(t.Context(), key(name), ws) == nil && ws.Status.Phase == want &&
			strings.Contains(ws.Status.Message, message) && ws.Status.ObservedGeneration == ws.Generation
	})
	return ws
}

func sandbox() *unstructured.Unstructured {
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(sandboxGVK)
	return u
}

func mode(t *testing.T, name string) string {
	t.Helper()
	u := sandbox()
	get(t, name, u)
	s, _, _ := unstructured.NestedString(u.Object, "spec", "operatingMode")
	return s
}

func update(t *testing.T, name string, mod func(*v1alpha1.Workspace)) error {
	t.Helper()
	for {
		ws := &v1alpha1.Workspace{}
		get(t, name, ws)
		mod(ws)
		if err := suite.c.Update(t.Context(), ws); !apierrors.IsConflict(err) {
			return err
		}
	}
}

// startPods does what agent-sandbox, the Deployment controller and the kubelet would.
func startPods(t *testing.T, name string) {
	t.Helper()
	ctx := t.Context()
	u := sandbox()
	get(t, name, u)
	containers, _, _ := unstructured.NestedSlice(u.Object, "spec", "podTemplate", "spec", "containers")
	var env []corev1.EnvVar
	for _, e := range containers[0].(map[string]any)["env"].([]any) {
		env = append(env, corev1.EnvVar{Name: e.(map[string]any)["name"].(string)})
	}
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNS, Labels: map[string]string{names.LabelName: name, names.LabelRole: names.RoleSandbox}},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "session-server", Image: "img:1", Env: env}}},
	}
	check(suite.c.Create(ctx, pod))
	pod.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}
	check(suite.c.Status().Update(ctx, pod))

	eventually(t, "proxy available", func() bool {
		d := &appsv1.Deployment{}
		if suite.c.Get(ctx, key(names.Proxy(name)), d) != nil {
			return false
		}
		d.Status = appsv1.DeploymentStatus{ObservedGeneration: d.Generation, Replicas: 1, UpdatedReplicas: 1, AvailableReplicas: 1, ReadyReplicas: 1}
		return suite.c.Status().Update(ctx, d) == nil
	})
}

func stopSandboxPod(t *testing.T, name string) {
	t.Helper()
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNS}}
	check(suite.c.Delete(t.Context(), pod, client.GracePeriodSeconds(0)))
}

func TestHappyPath(t *testing.T) {
	ctx := need(t)
	ws := newWS("happy", func(w *v1alpha1.Workspace) {
		w.Spec.Grants = []string{"deepseek"}
		w.Spec.Repository = &v1alpha1.Repository{URL: "https://github.com/a/b"}
	})
	check(suite.c.Create(ctx, ws))
	got := waitPhase(t, "happy", v1alpha1.PhaseStarting, "")
	if got.Spec.Profile != "default" || got.Spec.PowerState != v1alpha1.PowerOn {
		t.Errorf("defaults: %+v", got.Spec)
	}
	if got.Status.URL != "http://happy.workspaces.svc:6767" || got.Status.ServerID != names.ServerID(string(got.UID)) {
		t.Errorf("status: %+v", got.Status)
	}

	svc := &corev1.Service{}
	get(t, "happy-proxy", svc)
	sb := sandbox()
	get(t, "happy", sb)
	aliases, _, _ := unstructured.NestedSlice(sb.Object, "spec", "podTemplate", "spec", "hostAliases")
	if len(aliases) != 1 || aliases[0].(map[string]any)["ip"] != svc.Spec.ClusterIP {
		t.Errorf("hostAliases %v, service %s", aliases, svc.Spec.ClusterIP)
	}

	vnet := &unstructured.Unstructured{}
	vnet.SetAPIVersion("kube-vnet.lhns.de/v1alpha1")
	vnet.SetKind("VirtualNetwork")
	children := map[string][]client.Object{
		"happy":          {sandbox()},
		"happy-proxy":    {&corev1.Service{}, &corev1.ServiceAccount{}, &corev1.ConfigMap{}, &appsv1.Deployment{}, vnet},
		"happy-proxy-ca": {&corev1.Secret{}},
	}
	for name, objs := range children {
		for _, o := range objs {
			get(t, name, o)
			if !metav1.IsControlledBy(o, got) {
				t.Errorf("%T %s is not owned", o, name)
			}
		}
	}
	pvc := &corev1.PersistentVolumeClaim{}
	get(t, "happy-home", pvc)
	if len(pvc.OwnerReferences) != 0 || pvc.Labels[names.LabelUID] != string(got.UID) ||
		*pvc.Spec.StorageClassName != "expandable" || pvc.Spec.Resources.Requests.Storage().String() != "1Gi" {
		t.Errorf("pvc: %+v", pvc)
	}

	startPods(t, "happy")
	got = waitPhase(t, "happy", v1alpha1.PhaseRunning, "")
	if got.Status.PodName != "happy" {
		t.Error("podName", got.Status.PodName)
	}
}

func TestSuspendResume(t *testing.T) {
	ctx := need(t)
	check(suite.c.Create(ctx, newWS("power")))
	startPods(t, "power")
	waitPhase(t, "power", v1alpha1.PhaseRunning, "")

	check(update(t, "power", func(w *v1alpha1.Workspace) { w.Spec.PowerState = v1alpha1.PowerOff }))
	waitPhase(t, "power", v1alpha1.PhaseStopping, "")
	if m := mode(t, "power"); m != "Suspended" {
		t.Error(m)
	}
	d := &appsv1.Deployment{}
	get(t, "power-proxy", d)
	if *d.Spec.Replicas != 0 {
		t.Error("proxy not scaled to 0")
	}
	stopSandboxPod(t, "power")
	d.Status = appsv1.DeploymentStatus{ObservedGeneration: d.Generation}
	check(suite.c.Status().Update(ctx, d))
	waitPhase(t, "power", v1alpha1.PhaseOff, "")

	check(update(t, "power", func(w *v1alpha1.Workspace) { w.Spec.PowerState = v1alpha1.PowerOn }))
	waitPhase(t, "power", v1alpha1.PhaseStarting, "")
	if m := mode(t, "power"); m != "Running" {
		t.Error(m)
	}
}

func TestUnknownGrantAndProfile(t *testing.T) {
	ctx := need(t)
	check(suite.c.Create(ctx, newWS("unknown", func(w *v1alpha1.Workspace) { w.Spec.Grants = []string{"nope"} })))
	waitPhase(t, "unknown", v1alpha1.PhaseError, `unknown grant "nope"`)
	if err := suite.c.Get(ctx, key("unknown-home"), &corev1.PersistentVolumeClaim{}); !apierrors.IsNotFound(err) {
		t.Error("created a volume", err)
	}
	check(suite.c.Create(ctx, newWS("noprofile", func(w *v1alpha1.Workspace) { w.Spec.Profile = "huge" })))
	waitPhase(t, "noprofile", v1alpha1.PhaseError, `unknown profile "huge"`)
}

// A grant that no longer resolves must not stay in use.
func TestHaltOnUnknownGrant(t *testing.T) {
	ctx := need(t)
	check(suite.c.Create(ctx, newWS("revoke", func(w *v1alpha1.Workspace) { w.Spec.Grants = []string{"deepseek"} })))
	waitPhase(t, "revoke", v1alpha1.PhaseStarting, "")
	check(update(t, "revoke", func(w *v1alpha1.Workspace) { w.Spec.Grants = []string{"gone"} }))
	waitPhase(t, "revoke", v1alpha1.PhaseError, "unknown grant")
	d := &appsv1.Deployment{}
	eventually(t, "proxy stopped", func() bool {
		return suite.c.Get(ctx, key("revoke-proxy"), d) == nil && *d.Spec.Replicas == 0
	})
	check(update(t, "revoke", func(w *v1alpha1.Workspace) { w.Spec.PowerState = v1alpha1.PowerOff }))
	eventually(t, "suspended", func() bool { return mode(t, "revoke") == "Suspended" })
}

func TestForeignVolume(t *testing.T) {
	ctx := need(t)
	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "foreign-home", Namespace: testNS, Labels: map[string]string{names.LabelUID: "someone-else"}},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			Resources:   corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("1Gi")}},
		},
	}
	check(suite.c.Create(ctx, pvc))
	check(suite.c.Create(ctx, newWS("foreign")))
	waitPhase(t, "foreign", v1alpha1.PhaseError, "left its disk")
	if err := suite.c.Get(ctx, key("foreign"), sandbox()); !apierrors.IsNotFound(err) {
		t.Error("sandbox created", err)
	}
}

func TestForeignChild(t *testing.T) {
	ctx := need(t)
	check(suite.c.Create(ctx, &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: "taken-proxy", Namespace: testNS},
		Data:       map[string]string{"keep": "me"},
	}))
	check(suite.c.Create(ctx, newWS("taken")))
	waitPhase(t, "taken", v1alpha1.PhaseError, "ConfigMap taken-proxy exists")
	cm := &corev1.ConfigMap{}
	get(t, "taken-proxy", cm)
	if cm.Data["keep"] != "me" || len(cm.OwnerReferences) != 0 {
		t.Error("overwritten", cm)
	}
}

// agent-sandbox gives the Sandbox a Service of its name, so a taken one can't work.
func TestTakenServiceName(t *testing.T) {
	ctx := need(t)
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "release-gateway", Namespace: testNS},
		Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 8080}}},
	}
	check(suite.c.Create(ctx, svc))
	check(suite.c.Create(ctx, newWS("release-gateway")))
	waitPhase(t, "release-gateway", v1alpha1.PhaseError, "Service release-gateway exists")
	for name, obj := range map[string]client.Object{"release-gateway": sandbox(), "release-gateway-home": &corev1.PersistentVolumeClaim{}} {
		if err := suite.c.Get(ctx, key(name), obj); !apierrors.IsNotFound(err) {
			t.Error(name, "was made", err)
		}
	}
}

func TestGrantChangeRollsProxy(t *testing.T) {
	ctx := need(t)
	check(suite.c.Create(ctx, newWS("roll")))
	startPods(t, "roll")
	waitPhase(t, "roll", v1alpha1.PhaseRunning, "")
	d := &appsv1.Deployment{}
	get(t, "roll-proxy", d)
	before := d.Spec.Template.Annotations[names.AnnotationConfigHash]
	rolled := func(secrets int) func() bool {
		return func() bool {
			if suite.c.Get(ctx, key("roll-proxy"), d) != nil {
				return false
			}
			hash := d.Spec.Template.Annotations[names.AnnotationConfigHash]
			defer func() { before = hash }()
			// The model key and that of the accounts are among the variables.
			return hash != before && len(d.Spec.Template.Spec.Containers[0].Env) == secrets+2
		}
	}

	check(update(t, "roll", func(w *v1alpha1.Workspace) { w.Spec.Grants = []string{"deepseek"} }))
	eventually(t, "rolled", rolled(1))
	// The sandbox keeps running and learns the new variable at its next start.
	waitPhase(t, "roll", v1alpha1.PhaseStarting, "DEEPSEEK_API_KEY")

	// Server-side apply removes what is no longer wanted.
	check(update(t, "roll", func(w *v1alpha1.Workspace) { w.Spec.Grants = nil }))
	eventually(t, "rolled back", rolled(0))
}

func TestExistingCAKept(t *testing.T) {
	ctx := need(t)
	check(suite.c.Create(ctx, newWS("ca")))
	s := &corev1.Secret{}
	get(t, "ca-proxy-ca", s)
	cert := string(s.Data["ca.crt"])
	check(update(t, "ca", func(w *v1alpha1.Workspace) { w.Spec.Grants = []string{"docs"} }))
	waitPhase(t, "ca", v1alpha1.PhaseStarting, "")
	get(t, "ca-proxy-ca", s)
	if string(s.Data["ca.crt"]) != cert {
		t.Error("CA replaced")
	}
}

func TestImmutableAndValidation(t *testing.T) {
	ctx := need(t)
	refused := func(err error, want string) {
		t.Helper()
		if !apierrors.IsInvalid(err) || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	for name, want := range map[string]string{
		strings.Repeat("a", 33): "at most 32",
		"9lives":                "starting with a letter",
		"has.dot":               "DNS label",
		"my-proxy":              "-proxy",
	} {
		refused(suite.c.Create(ctx, newWS(name)), want)
	}
	for _, repo := range []v1alpha1.Repository{
		{URL: "http://github.com/a/b"}, {URL: "https://u:p@github.com/a/b"}, {URL: "-x"},
		{URL: "https://github.com/a/b", Ref: "--upload-pack=x"},
	} {
		refused(suite.c.Create(ctx, newWS("badrepo", func(w *v1alpha1.Workspace) { w.Spec.Repository = &repo })), "spec.repository")
	}

	check(suite.c.Create(ctx, newWS("fixed", func(w *v1alpha1.Workspace) {
		w.Spec.Repository = &v1alpha1.Repository{URL: "https://github.com/a/b"}
	})))
	check(suite.c.Create(ctx, newWS("norepo")))
	refused(update(t, "fixed", func(w *v1alpha1.Workspace) { w.Spec.Owner = "bob" }), "owner is immutable")
	refused(update(t, "fixed", func(w *v1alpha1.Workspace) { w.Spec.Repository.URL = "https://github.com/a/c" }), "repository is immutable")
	refused(update(t, "fixed", func(w *v1alpha1.Workspace) { w.Spec.Repository.Ref = "main" }), "repository is immutable")
	refused(update(t, "fixed", func(w *v1alpha1.Workspace) { w.Spec.Repository = nil }), "repository is immutable")
	refused(update(t, "norepo", func(w *v1alpha1.Workspace) {
		w.Spec.Repository = &v1alpha1.Repository{URL: "https://github.com/a/b"}
	}), "repository is immutable")
}

// The controller names the disk's size in the spec. A GitOps tool that applies the Workspace
// without a size leaves it there.
func TestStorageFilled(t *testing.T) {
	ctx := need(t)
	// A kept disk of another size than the profile's: as one made before the default changed.
	old := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "old-home", Namespace: testNS, Labels: map[string]string{
			names.LabelName: "old", names.LabelRole: names.RoleSandbox, names.LabelUID: "gone", names.LabelOwner: names.User("alice"),
		}},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			Resources:   corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("5Gi")}},
		},
	}
	check(suite.c.Create(ctx, old))
	check(suite.c.Create(ctx, newWS("old", func(w *v1alpha1.Workspace) { w.Spec.RestoreVolumeUID = old.UID })))
	check(suite.c.Create(ctx, newWS("new")))
	for name, want := range map[string]string{"old": "5Gi", "new": "1Gi"} {
		eventually(t, name+" has "+want, func() bool {
			ws := &v1alpha1.Workspace{}
			return suite.c.Get(ctx, key(name), ws) == nil && ws.Spec.Storage == want
		})
	}

	manifest := &unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{"owner": "alice"}}}
	manifest.SetGroupVersionKind(v1alpha1.GroupVersion.WithKind("Workspace"))
	manifest.SetNamespace(testNS)
	manifest.SetName("new")
	check(suite.c.Apply(ctx, client.ApplyConfigurationFromUnstructured(manifest), client.FieldOwner("gitops"), client.ForceOwnership))
	ws := &v1alpha1.Workspace{}
	check(suite.c.Get(ctx, key("new"), ws))
	if ws.Spec.Storage != "1Gi" {
		t.Errorf("an apply without a size left %q", ws.Spec.Storage)
	}
}

func TestStorageOnlyGrows(t *testing.T) {
	ctx := need(t)
	// Expansion is refused by admission without a class that allows it.
	allow := true
	check(suite.c.Create(ctx, &storagev1.StorageClass{ObjectMeta: metav1.ObjectMeta{Name: "expandable"}, Provisioner: "test", AllowVolumeExpansion: &allow}))
	check(suite.c.Create(ctx, newWS("grow")))
	pvc := &corev1.PersistentVolumeClaim{}
	get(t, "grow-home", pvc)
	pvc.Status.Phase = corev1.ClaimBound
	check(suite.c.Status().Update(ctx, pvc))

	check(update(t, "grow", func(w *v1alpha1.Workspace) { w.Spec.Storage = "2Gi" }))
	eventually(t, "grown", func() bool {
		return suite.c.Get(ctx, key("grow-home"), pvc) == nil && pvc.Spec.Resources.Requests.Storage().String() == "2Gi"
	})
	for _, smaller := range []string{"1Gi", "2000Mi", ""} {
		err := update(t, "grow", func(w *v1alpha1.Workspace) { w.Spec.Storage = smaller })
		if !apierrors.IsInvalid(err) || !strings.Contains(err.Error(), "only grow") {
			t.Errorf("%q: %v", smaller, err)
		}
	}
}

// volumeQuota allows n volumes. envtest has no quota controller, so the status is written by hand.
func volumeQuota(t *testing.T, n string) *corev1.ResourceQuota {
	t.Helper()
	ctx := need(t)
	quota := &corev1.ResourceQuota{
		ObjectMeta: metav1.ObjectMeta{Name: "volumes", Namespace: testNS},
		Spec:       corev1.ResourceQuotaSpec{Hard: corev1.ResourceList{corev1.ResourcePersistentVolumeClaims: resource.MustParse(n)}},
	}
	check(suite.c.Create(ctx, quota))
	t.Cleanup(func() { check(client.IgnoreNotFound(suite.c.Delete(context.Background(), quota))) })
	quota.Status = corev1.ResourceQuotaStatus{Hard: quota.Spec.Hard, Used: quota.Spec.Hard}
	check(suite.c.Status().Update(ctx, quota))
	return quota
}

// pace checks that a refusal is no error, which would be retried with a growing back-off, but is
// asked again after quotaRetry.
func pace(t *testing.T, r reconcile.Reconciler, name string) {
	t.Helper()
	res, err := r.Reconcile(t.Context(), reconcile.Request{NamespacedName: key(name)})
	if err != nil || res.RequeueAfter != quotaRetry {
		t.Errorf("retried after %v, %v", res.RequeueAfter, err)
	}
}

// What a quota refuses is said in words, and asked for again until there is room.
func TestRefusedByQuota(t *testing.T) {
	ctx := need(t)
	quota := volumeQuota(t, "0")
	check(suite.c.Create(ctx, newWS("quota")))
	ws := waitPhase(t, "quota", v1alpha1.PhaseStarting, "There is no room for another disk: 0 of 0 are used. Delete one of your deleted sandboxes")
	if c := meta.FindStatusCondition(ws.Status.Conditions, v1alpha1.ConditionReady); c == nil || c.Reason != reasonNoRoom {
		t.Errorf("condition: %+v", c)
	}
	cfg, err := config.Parse([]byte(testConfig))
	check(err)
	pace(t, &Reconciler{applier: applier{Client: suite.c, APIReader: suite.c}, Config: cfg}, "quota")
	check(suite.c.Delete(ctx, quota))
	eventually(t, "volume", func() bool { return suite.c.Get(ctx, key("quota-home"), &corev1.PersistentVolumeClaim{}) == nil })
}

// Pods a quota refuses show on their Deployment and Sandbox, which are nudged to try again.
func TestPodsRefusedByQuota(t *testing.T) {
	ctx := need(t)
	check(suite.c.Create(ctx, newWS("nopods")))
	const refusal = `pods "x" is forbidden: exceeded quota: q, requested: pods=1, used: pods=3, limited: pods=3`
	dep := &appsv1.Deployment{}
	get(t, "nopods-proxy", dep)
	sb := sandbox()
	get(t, "nopods", sb)
	// As the controllers that make pods report it; envtest runs neither.
	dep.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentReplicaFailure, Status: corev1.ConditionTrue, Message: refusal}}
	check(suite.c.Status().Update(ctx, dep))
	waitPhase(t, "nopods", v1alpha1.PhaseStarting, "There is no room to start this sandbox: 3 of 3 pods are running.")
	eventually(t, "nudged", func() bool {
		return suite.c.Get(ctx, key("nopods-proxy"), dep) == nil && dep.Annotations[retryAnnotation] != ""
	})
	first := dep.Annotations[retryAnnotation]
	eventually(t, "nudged again", func() bool {
		return suite.c.Get(ctx, key("nopods-proxy"), dep) == nil && dep.Annotations[retryAnnotation] != first
	})
	check(unstructured.SetNestedSlice(sb.Object, []any{map[string]any{
		"type": "Ready", "status": "False", "reason": "ReconcilerError", "message": "Error seen: " + refusal,
		"lastTransitionTime": "2026-01-01T00:00:00Z",
	}}, "status", "conditions"))
	dep.Status.Conditions = []appsv1.DeploymentCondition{}
	check(suite.c.Status().Update(ctx, dep))
	check(suite.c.Status().Update(ctx, sb))
	eventually(t, "sandbox nudged", func() bool {
		return suite.c.Get(ctx, key("nopods"), sb) == nil && sb.GetAnnotations()[retryAnnotation] != ""
	})
	waitPhase(t, "nopods", v1alpha1.PhaseStarting, "3 of 3 pods are running")
}

// The home server's volume too.
func TestHomeRefusedByQuota(t *testing.T) {
	ctx := need(t)
	quota := volumeQuota(t, "0")
	name := names.User("quinn")
	check(suite.c.Create(ctx, &v1alpha1.User{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNS}, Spec: v1alpha1.UserSpec{Name: "quinn"}}))
	u := waitUser(t, name, v1alpha1.PhaseStarting, "There is no room for another disk: 0 of 0 are used. Ask the administrator for more.")
	if c := meta.FindStatusCondition(u.Status.Conditions, v1alpha1.ConditionReady); c == nil || c.Reason != reasonNoRoom {
		t.Errorf("condition: %+v", c)
	}
	cfg, err := config.Parse([]byte(testConfig))
	check(err)
	pace(t, &UserReconciler{applier: applier{Client: suite.c, APIReader: suite.c}, Config: cfg}, name)
	check(suite.c.Delete(ctx, quota))
	eventually(t, "volume", func() bool {
		return suite.c.Get(ctx, key(names.Home(name)), &corev1.PersistentVolumeClaim{}) == nil
	})
	waitUser(t, name, v1alpha1.PhaseStarting, "")
}

// envtest has no garbage collector: that the children go is left to hack/e2e.sh.
func TestDeleteKeepsVolume(t *testing.T) {
	ctx := need(t)
	ws := newWS("gone")
	check(suite.c.Create(ctx, ws))
	pvc := &corev1.PersistentVolumeClaim{}
	get(t, "gone-home", pvc)
	sb := sandbox()
	get(t, "gone", sb)
	check(suite.c.Delete(ctx, ws))
	eventually(t, "workspace gone", func() bool {
		return apierrors.IsNotFound(suite.c.Get(ctx, key("gone"), &v1alpha1.Workspace{}))
	})
	get(t, "gone-home", pvc)
	if pvc.DeletionTimestamp != nil {
		t.Error("volume being deleted")
	}

	// The name's next workspace gets neither the old volume nor the leftovers.
	check(suite.c.Create(ctx, newWS("gone")))
	waitPhase(t, "gone", v1alpha1.PhaseError, "left its disk")
}
