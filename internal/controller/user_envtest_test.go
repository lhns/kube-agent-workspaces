// SPDX-License-Identifier: Apache-2.0

// controller-runtime's envtest does not build on Windows.
//go:build !windows

package controller

import (
	"context"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

func ownedBy(owner string) func(*v1alpha1.Workspace) {
	return func(w *v1alpha1.Workspace) { w.Spec.Owner = owner }
}

func hostList(t *testing.T, user string) string {
	t.Helper()
	cm := &corev1.ConfigMap{}
	if suite.c.Get(t.Context(), key(names.Home(user)), cm) != nil {
		return ""
	}
	return cm.Data["workspaces.json"]
}

func waitUser(t *testing.T, name string, want v1alpha1.Phase, message string) *v1alpha1.User {
	t.Helper()
	u := &v1alpha1.User{}
	defer func() {
		if t.Failed() {
			t.Logf("status: %+v", u.Status)
		}
	}()
	eventually(t, name+" phase "+string(want)+" "+message, func() bool {
		return suite.c.Get(t.Context(), key(name), u) == nil && u.Status.Phase == want &&
			strings.Contains(u.Status.Message, message) && u.Status.ObservedGeneration == u.Generation
	})
	return u
}

func TestTwoOwnersUseOneName(t *testing.T) {
	ctx := need(t)
	for _, owner := range []string{"gina", "hank"} {
		check(suite.c.Create(ctx, newWS(names.Object("notes", owner), ownedBy(owner))))
	}
	for _, owner := range []string{"gina", "hank"} {
		object := names.Object("notes", owner)
		startPods(t, object)
		waitPhase(t, object, v1alpha1.PhaseRunning, "")
		// The home server shows the owner's name and connects to the object's.
		eventually(t, owner+"'s list", func() bool {
			list := hostList(t, names.User(owner))
			return strings.Contains(list, `"name":"notes",`) && strings.Contains(list, `"address":"`+object+`.`)
		})
		spec := sandboxSpec(t, object)
		if host, _, _ := unstructured.NestedString(spec, "spec", "podTemplate", "spec", "hostname"); host != "notes" {
			t.Errorf("host name %q", host)
		}
	}
}

// homeObjects are a User's children.
func homeObjects() map[string]client.Object {
	vnet := &unstructured.Unstructured{}
	vnet.SetAPIVersion("kube-vnet.lhns.de/v1alpha1")
	vnet.SetKind("VirtualNetwork")
	return map[string]client.Object{
		"Deployment": &appsv1.Deployment{}, "Service": &corev1.Service{}, "ConfigMap": &corev1.ConfigMap{},
		"PersistentVolumeClaim": &corev1.PersistentVolumeClaim{}, "VirtualNetwork": vnet,
	}
}

func TestOwnerGetsHomeServer(t *testing.T) {
	ctx := need(t)
	carol, dave := names.User("carol"), names.User("dave")
	check(suite.c.Create(ctx, newWS("carol-one", ownedBy("carol"))))
	check(suite.c.Create(ctx, newWS("dave-one", ownedBy("dave"))))

	user := &v1alpha1.User{}
	get(t, carol, user)
	if user.Spec.Name != "carol" || len(user.OwnerReferences) != 0 {
		t.Fatal(user)
	}
	for kind, obj := range homeObjects() {
		get(t, names.Home(carol), obj)
		if o := metav1.GetControllerOf(obj); o == nil || o.Kind != "User" || o.UID != user.UID {
			t.Errorf("%s: owner %v", kind, o)
		}
	}
	eventually(t, "lists", func() bool {
		return strings.Contains(hostList(t, carol), `"carol-one"`) && strings.Contains(hostList(t, dave), `"dave-one"`)
	})
	if strings.Contains(hostList(t, carol), "dave") || strings.Contains(hostList(t, dave), "carol") {
		t.Error("another user's workspace is listed")
	}
	// The workspace joins its owner's network, and of the shared ones only the gateway's, where
	// sandboxes accept and never connect, so they don't reach each other (ADR 0041).
	labels, _, _ := unstructured.NestedStringMap(sandboxSpec(t, "carol-one"), "spec", "podTemplate", "metadata", "labels")
	for k, v := range labels {
		if k == "kube-vnet/net.boxes" && v == "ingress" {
			continue
		}
		if strings.HasPrefix(k, "kube-vnet/") && k != "kube-vnet/net.carol-one-proxy" && (k != "kube-vnet/net."+names.Home(carol) || v != "ingress") {
			t.Errorf("label %s=%s", k, v)
		}
	}
	if labels["kube-vnet/net."+names.Home(carol)] != "ingress" {
		t.Error(labels)
	}

	// Running once the Deployment is.
	waitUser(t, carol, v1alpha1.PhaseStarting, "")
	eventually(t, "home available", func() bool {
		d := &appsv1.Deployment{}
		if suite.c.Get(ctx, key(names.Home(carol)), d) != nil {
			return false
		}
		d.Status = appsv1.DeploymentStatus{ObservedGeneration: d.Generation, Replicas: 1, UpdatedReplicas: 1, AvailableReplicas: 1, ReadyReplicas: 1}
		return suite.c.Status().Update(ctx, d) == nil
	})
	waitUser(t, carol, v1alpha1.PhaseRunning, "")

	second := newWS("carol-two", ownedBy("carol"))
	check(suite.c.Create(ctx, second))
	eventually(t, "second listed", func() bool { return strings.Contains(hostList(t, carol), `"carol-two"`) })
	check(suite.c.Delete(ctx, second))
	eventually(t, "second gone", func() bool { return !strings.Contains(hostList(t, carol), `"carol-two"`) })
}

func sandboxSpec(t *testing.T, name string) map[string]any {
	t.Helper()
	u := sandbox()
	get(t, name, u)
	return u.Object
}

func TestUserRecreatedWhileWorkspacesExist(t *testing.T) {
	ctx := need(t)
	erin := names.User("erin")
	ws := newWS("erin-one", ownedBy("erin"))
	check(suite.c.Create(ctx, ws))
	old := &v1alpha1.User{}
	get(t, erin, old)
	get(t, names.Home(erin), &appsv1.Deployment{})

	check(suite.c.Delete(ctx, old))
	user := &v1alpha1.User{}
	eventually(t, "recreated", func() bool { return suite.c.Get(ctx, key(erin), user) == nil && user.UID != old.UID })
	// envtest collects no garbage: the old children are another User's until removed.
	waitUser(t, erin, v1alpha1.PhaseError, "does not belong to this user")
	// The claim first: it is not watched, the others' going is what retries. envtest keeps its
	// protection finalizer, which a cluster's controller removes.
	pvc := &corev1.PersistentVolumeClaim{}
	get(t, names.Home(erin), pvc)
	check(suite.c.Delete(ctx, pvc))
	get(t, names.Home(erin), pvc)
	pvc.Finalizers = nil
	check(client.IgnoreNotFound(suite.c.Update(ctx, pvc)))
	for kind, obj := range homeObjects() {
		if kind == "PersistentVolumeClaim" {
			continue
		}
		obj.SetName(names.Home(erin))
		obj.SetNamespace(testNS)
		check(client.IgnoreNotFound(suite.c.Delete(ctx, obj)))
	}
	eventually(t, "new children", func() bool {
		d := &appsv1.Deployment{}
		return suite.c.Get(ctx, key(names.Home(erin)), d) == nil && metav1.IsControlledBy(d, user)
	})
	if err := suite.c.Get(ctx, key("erin-one"), &v1alpha1.Workspace{}); err != nil {
		t.Error("workspace gone:", err)
	}

	// Without workspaces, a deleted User stays deleted.
	check(suite.c.Delete(ctx, ws))
	eventually(t, "list emptied", func() bool { return hostList(t, erin) == `{"workspaces":[]}` })
	check(suite.c.Delete(ctx, user))
	gone := func() bool { return apierrors.IsNotFound(suite.c.Get(ctx, key(erin), &v1alpha1.User{})) }
	eventually(t, "gone", gone)
	consistently(ctx, t, "stays gone", gone)
}

func TestUserNameIsChecked(t *testing.T) {
	ctx := need(t)
	wrong := &v1alpha1.User{ObjectMeta: metav1.ObjectMeta{Name: "frank", Namespace: testNS}, Spec: v1alpha1.UserSpec{Name: "frank"}}
	check(suite.c.Create(ctx, wrong))
	waitUser(t, "frank", v1alpha1.PhaseError, "must be named "+names.User("frank"))
	if !apierrors.IsNotFound(suite.c.Get(ctx, key(names.Home("frank")), &appsv1.Deployment{})) {
		t.Error("home server created")
	}
	wrong.Spec.Name = "grace"
	eventually(t, "immutable name", func() bool {
		u := &v1alpha1.User{}
		get(t, "frank", u)
		u.Spec.Name = "grace"
		err := suite.c.Update(ctx, u)
		return apierrors.IsInvalid(err) && strings.Contains(err.Error(), "immutable")
	})
	long := &v1alpha1.User{ObjectMeta: metav1.ObjectMeta{Name: strings.Repeat("a", 30), Namespace: testNS}, Spec: v1alpha1.UserSpec{Name: "x"}}
	if err := suite.c.Create(ctx, long); !apierrors.IsInvalid(err) {
		t.Error("long name:", err)
	}
	if err := suite.c.Create(ctx, newWS("home-"+names.User("alice"))); !apierrors.IsInvalid(err) {
		t.Error("a workspace may take a home server's name:", err)
	}
}

func TestForeignHomeObject(t *testing.T) {
	ctx := need(t)
	henry := names.User("henry")
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: names.Home(henry), Namespace: testNS},
		Spec:       corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: 1}}},
	}
	check(suite.c.Create(ctx, svc))
	check(suite.c.Create(ctx, &v1alpha1.User{ObjectMeta: metav1.ObjectMeta{Name: henry, Namespace: testNS}, Spec: v1alpha1.UserSpec{Name: "henry"}}))
	waitUser(t, henry, v1alpha1.PhaseError, "exists and does not belong to this user")
	got := &corev1.Service{}
	get(t, names.Home(henry), got)
	if got.Spec.Ports[0].Port != 1 || len(got.OwnerReferences) != 0 {
		t.Error("foreign service changed")
	}
}

func consistently(ctx context.Context, t *testing.T, what string, f func() bool) {
	t.Helper()
	for range 20 {
		if !f() {
			t.Fatal(what)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}
