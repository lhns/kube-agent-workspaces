// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

// withConfig is a gateway whose configuration has these lines besides testConfig's profile.
func withConfig(t *testing.T, yaml string) func(*Options) {
	t.Helper()
	cfg, err := config.Parse([]byte(yaml))
	must(t, err)
	return func(o *Options) { o.Config = cfg }
}

const limited = testConfig + "userLimits: {sandboxes: 2, storage: 6Gi}\n"

func workspaceOf(t *testing.T, e *env, name string) *v1alpha1.Workspace {
	t.Helper()
	ws := &v1alpha1.Workspace{}
	must(t, e.c.Get(context.Background(), client.ObjectKey{Namespace: testNS, Name: name}, ws))
	return ws
}

func repoDisk(name, uid, url string) v1alpha1.Disk {
	d := disk(name, uid)
	d.Repository = &v1alpha1.Repository{URL: url, Ref: "v1"}
	return d
}

func TestRestoreTakesWhatTheDiskHas(t *testing.T) {
	e := newEnv(t, nil, userWith(repoDisk("demo", "1", "https://github.com/a/b"), disk("plain", "2")))
	expect(t, e.do("GET", "/.kaw/api/v1/disks", ""), 200, `"repository":{"url":"https://github.com/a/b","ref":"v1"}`)
	expect(t, e.change("POST", "workspaces", `{"name":"demo","restore":true,"repository":{"url":"https://github.com/a/other"}}`), 400, "another repository")
	expect(t, e.change("POST", "workspaces", `{"name":"demo","restore":true,"repository":{"url":"https://github.com/a/b","ref":"v2"}}`), 400, "another repository")
	expect(t, e.change("POST", "workspaces", `{"name":"demo","restore":true,"storage":"1Gi"}`), 400, "cannot be smaller")
	expect(t, e.change("POST", "workspaces", `{"name":"demo","restore":true}`), 201,
		`"storage":"2Gi"`, `"repository":{"url":"https://github.com/a/b","ref":"v1"}`)
	if ws := workspaceOf(t, e, "demo"); ws.Spec.RestoreVolumeUID != "uid-1" || ws.Spec.Owner != "alice" {
		t.Error(ws.Spec)
	}
	expect(t, e.change("POST", "workspaces", `{"name":"plain","restore":true,"storage":"3Gi"}`), 201, `"storage":"3Gi"`, `"repository":null`)
	// The list may still have it for a moment.
	expect(t, e.change("POST", "workspaces", `{"name":"demo","restore":true}`), 409, codeConflict)
	expect(t, e.change("DELETE", "disks/demo", ""), 409, "in use")
	if all := deletions(t, e); len(all) != 0 {
		t.Error("asked to delete a disk that is being restored", all)
	}
}

func TestNameOfAKeptDiskNeedsRestore(t *testing.T) {
	bob := homeUser("bob", true)
	bob.Status.Disks = []v1alpha1.Disk{disk("theirs", "2")}
	e := newEnv(t, nil, userWith(disk("demo", "1")), bob)
	expect(t, e.change("POST", "workspaces", `{"name":"demo"}`), 409, codeConflict, "deleted sandbox")
	// Another's kept disk is no business of alice's.
	expect(t, e.change("POST", "workspaces", `{"name":"theirs"}`), 201)
}

func TestMissingRepositoryIsShown(t *testing.T) {
	ws := workspace("demo", "alice")
	ws.Spec.Repository = &v1alpha1.Repository{URL: "https://github.com/a/b"}
	ws.Status.Conditions = []metav1.Condition{{Type: v1alpha1.ConditionRepositoryCloned, Status: metav1.ConditionFalse, Reason: "NotCloned"}}
	e := newEnv(t, nil, userWith(), ws)
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/demo", ""), 200, `"repositoryMissing":true`)
}

func TestRestoreOnlyOfOnesOwnDisk(t *testing.T) {
	bob := homeUser("bob", true)
	bob.Status.Disks = []v1alpha1.Disk{disk("theirs", "2")}
	e := newEnv(t, nil, userWith(repoDisk("elsewhere", "1", "https://example.internal/a/b")), bob,
		workspace("running", "alice"), workspace("others", "bob"))
	expect(t, e.change("POST", "workspaces", `{"name":"theirs","restore":true}`), 404, "no such disk")
	expect(t, e.change("POST", "workspaces", `{"name":"others","restore":true}`), 404, "no such disk")
	expect(t, e.change("POST", "workspaces", `{"name":"running","restore":true}`), 409, codeConflict)
	// The disk's repository needs what a new one would.
	expect(t, e.change("POST", "workspaces", `{"name":"elsewhere","restore":true}`), 400, "private network")
}

const grouped = `
profiles:
  default: {image: img:1, storage: 2Gi, allowedHosts: [github.com]}
  big: {image: img:1, storage: 2Gi, groups: [admins]}
grants:
  - {name: open, hosts: [a.example.com]}
  - {name: closed, hosts: [b.example.com], groups: [ops, admins]}
`

func TestGroups(t *testing.T) {
	has := workspace("has", "alice")
	has.Spec.Grants = []string{"closed"}
	old := workspace("old", "alice")
	old.Spec.Profile = "big"
	e := newEnv(t, withConfig(t, grouped), userWith(), has, old)
	options := e.do("GET", "/.kaw/api/v1/options", "", "Remote-Groups", "users").Body.String()
	if !strings.Contains(options, `"open"`) || strings.Contains(options, `"closed"`) || strings.Contains(options, `"big"`) {
		t.Error(options)
	}
	expect(t, e.do("GET", "/.kaw/api/v1/options", "", "Remote-Groups", "users, admins"), 200, `"closed"`, `"big"`)

	member := []string{"Remote-Groups", "ops"}
	expect(t, e.change("POST", "workspaces", `{"name":"a","profile":"big"}`), 403, `the profile \"big\"`)
	expect(t, e.change("POST", "workspaces", `{"name":"a","grants":["closed"]}`), 403, `the grant \"closed\"`)
	expect(t, e.change("POST", "workspaces", `{"name":"a","profile":"big"}`, member...), 403)
	expect(t, e.change("POST", "workspaces", `{"name":"a","grants":["closed"]}`, member...), 201)
	// What exists keeps running, and keeps what it has.
	expect(t, e.change("PATCH", "workspaces/has", `{"grants":["closed","open"],"powerState":"On"}`), 200)
	expect(t, e.change("PATCH", "workspaces/old", `{"powerState":"Off"}`), 200)
	expect(t, e.change("PATCH", "workspaces/old", `{"grants":["closed"]}`), 403, "closed")
	// Giving one up and taking it again is adding it.
	expect(t, e.change("PATCH", "workspaces/has", `{"grants":[]}`), 200)
	expect(t, e.change("PATCH", "workspaces/has", `{"grants":["closed"]}`), 403)
}

// slowList widens the time between counting and creating.
type slowList struct{ client.Client }

func (s slowList) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	err := s.Client.List(ctx, list, opts...)
	time.Sleep(20 * time.Millisecond)
	return err
}

func TestSandboxLimitHoldsAgainstConcurrentCreates(t *testing.T) {
	e := newEnv(t, withConfig(t, limited), userWith(), workspace("theirs", "bob"))
	e.h.o.Client = slowList{e.h.o.Client}
	var wg sync.WaitGroup
	codes := make([]int, 6)
	for i := range codes {
		wg.Go(func() {
			codes[i] = e.change("POST", "workspaces", fmt.Sprintf(`{"name":"w%d","storage":"1Gi"}`, i)).Code
		})
	}
	wg.Wait()
	created := 0
	for _, c := range codes {
		if c == 201 {
			created++
		} else if c != 403 {
			t.Error("status", c)
		}
	}
	if created != 2 {
		t.Fatal("created", created)
	}
}

func TestSandboxLimitCountsRestores(t *testing.T) {
	e := newEnv(t, withConfig(t, limited), userWith(disk("kept", "1")), workspace("a", "alice"), workspace("b", "alice"))
	expect(t, e.change("POST", "workspaces", `{"name":"kept","restore":true}`), 403, "delete one first")
}

func TestStorageLimit(t *testing.T) {
	// 2Gi in use and 2Gi kept, of 6Gi.
	a := workspace("a", "alice")
	a.Spec.Storage = "2Gi"
	e := newEnv(t, withConfig(t, testConfig+"userLimits: {storage: 6Gi}\n"), userWith(disk("kept", "1")), a)
	expect(t, e.change("POST", "workspaces", `{"name":"big","storage":"3Gi"}`), 403, "7Gi", "6Gi")
	expect(t, e.change("PATCH", "workspaces/a", `{"storage":"5Gi"}`), 403, "7Gi")
	expect(t, e.change("PATCH", "workspaces/a", `{"storage":"3Gi"}`), 200)
	// The kept disk is counted once when it is restored: 5Gi in all.
	expect(t, e.change("POST", "workspaces", `{"name":"kept","restore":true}`), 201)
	expect(t, e.change("POST", "workspaces", `{"name":"more","storage":"2Gi"}`), 403)
	expect(t, e.change("POST", "workspaces", `{"name":"more","storage":"1Gi"}`), 201)
}

func TestStorageLimitThatWasLowered(t *testing.T) {
	a := workspace("a", "alice")
	a.Spec.Storage = "2Gi"
	e := newEnv(t, withConfig(t, testConfig+"userLimits: {storage: 1Gi}\n"), userWith(disk("kept", "1")), a)
	// A restore needs nothing more; anything that does is refused.
	expect(t, e.change("POST", "workspaces", `{"name":"kept","restore":true,"storage":"3Gi"}`), 403)
	expect(t, e.change("POST", "workspaces", `{"name":"kept","restore":true}`), 201)
	expect(t, e.change("POST", "workspaces", `{"name":"b","storage":"1Gi"}`), 403)
	expect(t, e.change("PATCH", "workspaces/a", `{"powerState":"Off","storage":"2Gi"}`), 200)
}

func TestStorageLimitWithMoreDisksThanListed(t *testing.T) {
	var many []v1alpha1.Disk
	for i := range listedDisks {
		d := disk(fmt.Sprintf("d%d", i), fmt.Sprint(i))
		d.Storage = "1Mi"
		many = append(many, d)
	}
	e := newEnv(t, withConfig(t, limited), userWith(many...))
	expect(t, e.change("POST", "workspaces", `{"name":"a","storage":"1Gi"}`), 403, "too many deleted sandboxes")
}

// The app adds the first project with the ID of the answer to the creation, when the controller
// hasn't seen the sandbox yet.
func TestServerIDWithoutStatus(t *testing.T) {
	h := &Handler{o: Options{Config: &config.Config{}}}
	ws := &v1alpha1.Workspace{ObjectMeta: metav1.ObjectMeta{Name: "a", UID: "u"}}
	if got := h.view(ws).ServerID; got != names.ServerID("u") {
		t.Errorf("%q", got)
	}
}
