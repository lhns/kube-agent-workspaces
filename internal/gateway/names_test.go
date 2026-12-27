// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

// asBob makes a request of env.change bob's.
var asBob = []string{"Remote-User", "bob"}

func suffixed(name, owner string) *v1alpha1.Workspace {
	return workspace(names.Object(name, owner), owner)
}

func ownDisk(name, owner, uid string) v1alpha1.Disk { return disk(names.Object(name, owner), uid) }

func exists(t *testing.T, e *env, object string) bool {
	t.Helper()
	err := e.c.Get(t.Context(), client.ObjectKey{Namespace: testNS, Name: object}, &v1alpha1.Workspace{})
	if !apierrors.IsNotFound(err) {
		must(t, err)
	}
	return err == nil
}

// expectPlain also refuses an answer that shows any of the object names.
func expectPlain(t *testing.T, e *env, target, contains string, headers ...string) {
	t.Helper()
	rec := e.do("GET", "/.kaw/api/v1/"+target, "", headers...)
	expect(t, rec, 200, contains)
	for _, user := range []string{"alice", "bob"} {
		if strings.Contains(rec.Body.String(), names.Suffix(user)) {
			t.Errorf("%s shows an object name: %s", target, rec.Body)
		}
	}
}

func TestTwoUsersUseOneName(t *testing.T) {
	e := newEnv(t, nil, userWith(), homeUser("bob", true))
	expect(t, e.change("POST", "workspaces", `{"name":"notes"}`), 201, `"name":"notes"`)
	expect(t, e.change("POST", "workspaces", `{"name":"notes"}`, asBob...), 201, `"name":"notes"`)
	for _, user := range []string{"alice", "bob"} {
		if ws := workspaceOf(t, e, names.Object("notes", user)); ws.Spec.Owner != user {
			t.Error(ws.Spec)
		}
		expectPlain(t, e, "workspaces", `"name":"notes"`, "Remote-User", user)
		expectPlain(t, e, "workspaces/notes", `"name":"notes"`, "Remote-User", user)
	}
	expect(t, e.change("POST", "workspaces", `{"name":"notes"}`), 409, codeConflict)
	expect(t, e.change("PATCH", "workspaces/notes", `{"powerState":"Off"}`), 200, `"name":"notes"`, `"powerState":"Off"`)
	if ws := workspaceOf(t, e, names.Object("notes", "bob")); ws.Spec.PowerState == v1alpha1.PowerOff {
		t.Error("bob's was stopped")
	}
	expect(t, e.change("DELETE", "workspaces/notes", ""), 202, `"volume":"`+names.Volume(names.Object("notes", "alice"))+`"`)
	if exists(t, e, names.Object("notes", "alice")) || !exists(t, e, names.Object("notes", "bob")) {
		t.Error("deleted the wrong one")
	}
}

func TestKeptDisksOfOneName(t *testing.T) {
	bob := homeUser("bob", true)
	bob.Status.Disks = []v1alpha1.Disk{ownDisk("notes", "bob", "b")}
	e := newEnv(t, nil, userWith(), bob)
	// Another's kept disk blocks nothing, and can't be reached.
	expect(t, e.change("POST", "workspaces", `{"name":"notes","restore":true}`), 404, "no such disk")
	expect(t, e.change("DELETE", "disks/notes", ""), 404)
	expect(t, e.change("POST", "workspaces", `{"name":"notes"}`), 201)
	// Bob restores while alice's exists.
	expectPlain(t, e, "disks", `"name":"notes"`, asBob...)
	expect(t, e.change("POST", "workspaces", `{"name":"notes","restore":true}`, asBob...), 201, `"name":"notes"`)
	if ws := workspaceOf(t, e, names.Object("notes", "bob")); ws.Spec.RestoreVolumeUID != "uid-b" || ws.Spec.Owner != "bob" {
		t.Error(ws.Spec)
	}
}

func TestDeletingOnesDiskLeavesAnothersOfThatName(t *testing.T) {
	bob := homeUser("bob", true)
	bob.Status.Disks = []v1alpha1.Disk{ownDisk("notes", "bob", "b")}
	e := newEnv(t, nil, userWith(ownDisk("notes", "alice", "a")), bob)
	expect(t, e.change("POST", "workspaces", `{"name":"notes"}`), 409, "deleted sandbox")
	expect(t, e.change("DELETE", "disks/notes", ""), 202)
	all := deletions(t, e)
	want := v1alpha1.DiskDeletionSpec{User: names.User("alice"), Workspace: names.Object("notes", "alice"), VolumeUID: "uid-a"}
	if len(all) != 1 || all[0].Spec != want {
		t.Fatal(all)
	}
}

// Sandboxes and disks from before names had an owner keep their object name.
func TestPlainNamedObjectsKeepWorking(t *testing.T) {
	e := newEnv(t, nil, userWith(disk("kept", "1")), workspace("notes", "alice"), homeUser("bob", true))
	expectPlain(t, e, "workspaces", `"name":"notes"`)
	expectPlain(t, e, "workspaces/notes", `"name":"notes"`)
	expect(t, e.change("POST", "workspaces", `{"name":"notes"}`), 409, codeConflict)
	expect(t, e.change("POST", "workspaces", `{"name":"notes","restore":true}`), 409, codeConflict)
	expect(t, e.change("DELETE", "disks/notes", ""), 409, "in use")
	expect(t, e.change("PATCH", "workspaces/notes", `{"powerState":"Off"}`), 200, `"powerState":"Off"`)
	// It is not in the way of anybody else.
	expect(t, e.change("POST", "workspaces", `{"name":"notes"}`, asBob...), 201)
	expect(t, e.change("POST", "workspaces", `{"name":"kept","restore":true}`), 201, `"name":"kept"`)
	if ws := workspaceOf(t, e, "kept"); ws.Spec.RestoreVolumeUID != "uid-1" {
		t.Error("the disk's object name is not kept", ws.Spec)
	}
	expect(t, e.change("DELETE", "workspaces/notes", ""), 202, `"volume":"notes-home"`)
}

// A disk named when names could be longer is still restorable and deletable.
func TestLongKeptDisk(t *testing.T) {
	long := strings.Repeat("a", 32)
	e := newEnv(t, nil, userWith(disk(long, "1")))
	expect(t, e.change("DELETE", "disks/"+long, ""), 202)
	expect(t, e.change("POST", "workspaces", `{"name":"`+long+`","restore":true}`), 201, `"name":"`+long+`"`)
}

func TestNameLength(t *testing.T) {
	e := newEnv(t, nil, userWith())
	max := names.MaxName(testNS)
	expect(t, e.do("GET", "/.kaw/api/v1/options", ""), 200, `"maxNameLength":25`)
	expect(t, e.change("POST", "workspaces", `{"name":"`+strings.Repeat("a", max)+`"}`), 201)
	expect(t, e.change("POST", "workspaces", `{"name":"`+strings.Repeat("a", max+1)+`"}`), 400, "at most 25 characters")
}

// No spelling of a name reaches another's sandbox or disk.
func TestCraftedNames(t *testing.T) {
	theirs := names.Object("notes", "bob")
	old := names.Object("old", "alice") // bob's, whatever it is called
	bob := homeUser("bob", true)
	bob.Status.Disks = []v1alpha1.Disk{ownDisk("kept", "bob", "b")}
	e := newEnv(t, nil, userWith(), bob, suffixed("notes", "bob"), workspace("legacy", "bob"), workspace(old, "bob"), suffixed("mine", "alice"))
	for _, name := range []string{"notes", theirs, "legacy", "old", old, "mine" + names.Suffix("alice")} {
		expect(t, e.do("GET", "/.kaw/api/v1/workspaces/"+name, ""), 404)
		expect(t, e.change("PATCH", "workspaces/"+name, `{"powerState":"Off"}`), 404)
		expect(t, e.change("DELETE", "workspaces/"+name, ""), 404)
	}
	for _, name := range []string{"kept", names.Object("kept", "bob")} {
		expect(t, e.change("DELETE", "disks/"+name, ""), 404)
		expect(t, e.change("POST", "workspaces", `{"name":"`+name+`","restore":true}`), 404)
	}
	if len(deletions(t, e)) != 0 || !exists(t, e, theirs) || !exists(t, e, "legacy") || !exists(t, e, old) {
		t.Fatal("another's was touched")
	}
	// Another's object name is a name like any other: it makes one of one's own.
	if len(theirs) <= names.MaxName(testNS) {
		expect(t, e.change("POST", "workspaces", `{"name":"`+theirs+`"}`), 201, `"name":"`+theirs+`"`)
		if ws := workspaceOf(t, e, names.Object(theirs, "alice")); ws.Spec.Owner != "alice" {
			t.Error(ws.Spec)
		}
		expectPlain(t, e, "workspaces/mine", `"name":"mine"`)
	}
}
