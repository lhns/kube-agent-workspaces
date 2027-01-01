// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
)

// userWith is alice's User with kept disks, as the controller writes them.
func userWith(disks ...v1alpha1.Disk) *v1alpha1.User {
	u := homeUser("alice", true)
	u.Status.Disks = disks
	return u
}

func disk(name, uid string) v1alpha1.Disk {
	return v1alpha1.Disk{
		Name: name, Storage: "2Gi", UID: types.UID("uid-" + uid),
		CreatedAt: metav1.NewTime(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)),
	}
}

func deletions(t *testing.T, e *env) []v1alpha1.DiskDeletion {
	t.Helper()
	var list v1alpha1.DiskDeletionList
	must(t, e.c.List(context.Background(), &list, client.InNamespace(testNS)))
	return list.Items
}

func TestDisksAreListedWithoutTheirUID(t *testing.T) {
	e := newEnv(t, nil, userWith(disk("demo", "1")))
	rec := e.do("GET", "/.kaw/api/v1/disks", "")
	expect(t, rec, 200)
	if got, want := rec.Body.String(), `{"disks":[{"name":"demo","storage":"2Gi","createdAt":"2026-01-02T03:04:05Z","useSetup":false}]}`+"\n"; got != want {
		t.Errorf("body %q, want %q", got, want)
	}
	expect(t, newEnv(t, nil, userWith()).do("GET", "/.kaw/api/v1/disks", ""), 200, `{"disks":[]}`)
}

// The day a disk goes, and the number of days, are only said where disks are not kept for ever.
func TestKeptDaysAndDate(t *testing.T) {
	d := disk("demo", "1")
	d.DeletesAt = &metav1.Time{Time: time.Date(2026, 2, 3, 4, 5, 6, 0, time.FixedZone("", 3600))}
	e := newEnv(t, func(o *Options) { o.Config.KeptDisks.Days = 14 }, userWith(d))
	expect(t, e.do("GET", "/.kaw/api/v1/disks", ""), 200, `"deletesAt":"2026-02-03T03:05:06Z"`)
	expect(t, e.do("GET", "/.kaw/api/v1/options", ""), 200, `"keptDiskDays":14`)
	if body := newEnv(t, nil, userWith()).do("GET", "/.kaw/api/v1/options", "").Body.String(); strings.Contains(body, "keptDiskDays") {
		t.Error(body)
	}
}

func TestDeleteDiskAsksOnce(t *testing.T) {
	e := newEnv(t, nil, userWith(disk("demo", "1")))
	for range 2 {
		expect(t, e.change("DELETE", "disks/demo", ""), 202)
	}
	all := deletions(t, e)
	if len(all) != 1 || all[0].Name != "disk-uid-1" {
		t.Fatal(all)
	}
	want := v1alpha1.DiskDeletionSpec{User: homeUser("alice", true).Name, Workspace: "demo", VolumeUID: "uid-1"}
	if all[0].Spec != want {
		t.Errorf("spec %+v, want %+v", all[0].Spec, want)
	}
}

func TestDeleteDiskOnlyOfOnesOwnList(t *testing.T) {
	bob := homeUser("bob", true)
	bob.Status.Disks = []v1alpha1.Disk{disk("theirs", "2")}
	e := newEnv(t, nil, userWith(disk("demo", "1")), bob,
		workspace("running", "alice"), workspace("others", "bob"))
	expect(t, e.change("DELETE", "disks/theirs", ""), 404, codeNotFound)
	expect(t, e.change("DELETE", "disks/others", ""), 404, codeNotFound)
	expect(t, e.change("DELETE", "disks/none", ""), 404, codeNotFound)
	expect(t, e.change("DELETE", "disks/Not_A_Name", ""), 404, codeNotFound)
	// The disk of one's own workspace is in use.
	expect(t, e.change("DELETE", "disks/running", ""), 409, codeConflict)
	// No UID from the request: it has no body to take one from.
	expect(t, e.do("DELETE", "/.kaw/api/v1/disks/demo", ""), 403, codeForbidden)
	expect(t, e.do("POST", "/.kaw/api/v1/disks/demo", ""), 405)
	expect(t, e.do("GET", "/.kaw/api/v1/disks/demo/more", ""), 404)
	if all := deletions(t, e); len(all) != 0 {
		t.Fatal(all)
	}
}
