// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
)

// helper stands for the sandbox: it says what answer holds.
type helper struct {
	*httptest.Server
	answer string
	asked  int
}

func newHelper(t *testing.T) (*helper, func(*Options)) {
	s := &helper{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.asked++
		_, _ = io.WriteString(w, s.answer)
	}))
	t.Cleanup(s.Close)
	target, err := url.Parse(s.URL)
	must(t, err)
	return s, func(o *Options) { o.Projects = func(*v1alpha1.Workspace) *url.URL { return target } }
}

func runningWith(name, owner string, mod func(*v1alpha1.Workspace)) *v1alpha1.Workspace {
	ws := workspace(name, owner)
	ws.Status.Phase = v1alpha1.PhaseRunning
	if mod != nil {
		mod(ws)
	}
	return ws
}

func (e *env) wants(t *testing.T, name string) v1alpha1.WorkspaceSpec {
	t.Helper()
	ws := &v1alpha1.Workspace{}
	must(t, e.c.Get(t.Context(), client.ObjectKey{Namespace: testNS, Name: name}, ws))
	return ws.Spec
}

func read[T any](t *testing.T, rec *httptest.ResponseRecorder, status int) T {
	t.Helper()
	expect(t, rec, status)
	var v T
	must(t, json.Unmarshal(rec.Body.Bytes(), &v))
	return v
}

func said(p Project, attempt int, rest string) string {
	return fmt.Sprintf(`{"projects":[{"id":%q,"attempt":%d,%s}]}`, p.ID, attempt, rest)
}

// One request makes the sandbox and asks for its project, or does neither.
func TestCreateWithProject(t *testing.T) {
	e := newEnv(t, nil, homeUser("alice", true))
	rec := e.change("POST", "workspaces", `{"name":"shop","project":{"kind":"clone","url":" https://codeberg.org/me/Shop.git ","branch":"dev"}}`)
	ws := read[Workspace](t, rec, 201)
	if len(ws.Projects) != 1 || ws.Projects[0].Name != "Shop" || ws.Projects[0].Path != "/workspace/Shop" || ws.Projects[0].Branch != "dev" ||
		!slices.Equal(ws.GitServers, []string{"codeberg.org"}) {
		t.Fatal(rec.Body)
	}
	list := read[projectList](t, e.do("GET", "/.kaw/api/v1/workspaces/shop/projects", ""), 200)
	if list.Answered || len(list.Projects) != 1 || list.Projects[0].State != "waiting" || list.Projects[0].ID != ws.Projects[0].ID {
		t.Error(list)
	}
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces", ""), 200, `"id":"`+ws.Projects[0].ID+`"`)
	// github.com is reached by the profile: nothing is opened for it.
	ws = read[Workspace](t, e.change("POST", "workspaces", `{"name":"hub","project":{"kind":"clone","url":"https://github.com/me/x"}}`), 201)
	if len(ws.GitServers) != 0 {
		t.Error(ws.GitServers)
	}

	for _, project := range []string{`{"kind":"folder"}`, `{"kind":"clone","url":"https://10.0.0.1/me/x"}`, `{"kind":"clone","url":"https://kubernetes.default.svc/x/y"}`} {
		expect(t, e.change("POST", "workspaces", `{"name":"none","project":`+project+`}`), 400, `"field":`)
	}
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/none", ""), 404)
}

// The cases of plugin/shared/projects.ts, and what the server refuses besides.
func TestCheckProject(t *testing.T) {
	const address, noName = "Use the address you clone from", "Give the project a name."
	clone := func(url, branch string) newProject { return newProject{Kind: "clone", URL: url, Branch: branch} }
	for _, tc := range []struct {
		p    newProject
		want string
	}{
		{newProject{Kind: "folder", Name: "My Things & more"}, ""},
		{newProject{Kind: "folder", Name: "  "}, noName},
		{newProject{Kind: "existing"}, noName},
		{newProject{Kind: "folder", Name: strings.Repeat("ä", 100)}, ""},
		{newProject{Kind: "folder", Name: strings.Repeat("a", 101)}, "at most 100"},
		{newProject{Kind: "folder", Name: "a\nb"}, "control characters"},
		{newProject{Kind: "folder", Name: "a/b"}, ""},
		{newProject{Kind: "existing", Name: "a/b"}, "without /"},
		{newProject{Kind: "existing", Name: `a\b`}, "without /"},
		{newProject{Kind: "existing", Name: ".."}, "without /"},
		{newProject{Kind: "folder", Name: "a", URL: "https://example.org/a/b"}, "only a clone"},
		{newProject{Kind: "other", Name: "a"}, "kind is"},
		{clone("https://codeberg.org/me/shop.git", "feature/x"), ""},
		{clone("https://codeberg.org/me/.github/", ""), ""},
		{clone("", ""), address},
		{clone("http://codeberg.org/me/shop", ""), address},
		{clone("git@codeberg.org:me/shop.git", ""), address},
		{clone("ssh://git@codeberg.org/me/shop.git", ""), address},
		{clone("file:///etc/passwd", ""), address},
		{clone("https://token@codeberg.org/me/shop", ""), address},
		{clone("https://me:token@codeberg.org/me/shop", ""), address},
		{clone("https://codeberg.org/me/shop?token=x", ""), address},
		{clone("https://codeberg.org/me/shop#x", ""), address},
		{clone("https://codeberg.org/", ""), address},
		{clone("https://codeberg.org/me/..", ""), address},
		{clone("https://codeberg.org/me/...git", ""), address},
		{clone(`https://codeberg.org/me/..\x`, ""), address},
		{clone("https://codeberg.org/me/%2e%2e%2fx", ""), address},
		{clone("https://codeberg.org/me/a b", ""), address},
		{clone("https://codeberg.org/me/shop", "--upload-pack=x"), "branch name"},
		{clone("https://codeberg.org/me/shop", "a b"), "branch name"},
	} {
		err := checkProject(&tc.p)
		if tc.want == "" != (err == nil) || err != nil && !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v", tc.p, err)
		}
	}
}

func TestPlace(t *testing.T) {
	held := []v1alpha1.Project{{Name: "My App", Folder: "my-app"}, {Name: "shop", Folder: "shop"}}
	for _, tc := range []struct {
		p            newProject
		name, folder string // or the error's text
	}{
		{newProject{Kind: "folder", Name: "Other"}, "Other", "other"},
		{newProject{Kind: "folder", Name: "my app"}, "my app", "my-app-2"},
		{newProject{Kind: "folder", Name: "123"}, "123", "project"},
		{newProject{Kind: "folder", Name: "Größe 1 of a name that is much too long"}, "Größe 1 of a name that is much too long", "gr-e-1-of-a-name-that-is"},
		{newProject{Kind: "folder", Name: "repo"}, "repo", "repo-2"},
		{newProject{Kind: "folder", Name: "My App"}, "", "box already has a project named My App. Choose another name or another sandbox."},
		{newProject{Kind: "clone", URL: "https://x.org/me/tool.git/"}, "tool", "tool"},
		{newProject{Kind: "clone", URL: "https://x.org/me/tool", Name: "Work"}, "Work", "tool"},
		{newProject{Kind: "clone", URL: "https://x.org/me/shop"}, "", "box already has a project named shop. Choose another sandbox."},
		{newProject{Kind: "clone", URL: "https://x.org/me/shop", Name: "Second"}, "", "box already has a project named shop. Choose another sandbox."},
		{newProject{Kind: "clone", URL: "https://x.org/me/repo"}, "", "box already has a project named repo. Choose another sandbox."},
		{newProject{Kind: "existing", Name: "repo"}, "repo", "repo"},
	} {
		got, err := place("box", tc.p, held, "repo")
		if err != nil && err.Error() == tc.folder && tc.name == "" {
			continue
		}
		if err != nil || got.Name != tc.name || got.Folder != tc.folder || got.Attempt != 1 || len(got.ID) != 13 {
			t.Errorf("%+v: %+v %v", tc.p, got, err)
		}
	}
}

func TestProjectOfARunningSandbox(t *testing.T) {
	box, with := newHelper(t)
	e := newEnv(t, with, homeUser("alice", true), runningWith("box", "alice", nil), workspace("bobs", "bob"))
	const path = "workspaces/box/projects"
	get := func() projectList { return read[projectList](t, e.do("GET", "/.kaw/api/v1/"+path, ""), 200) }
	if list := get(); len(list.Projects) != 0 || box.asked != 0 {
		t.Error("a sandbox without any was asked", list)
	}
	first := read[Project](t, e.change("POST", path, `{"kind":"clone","url":"https://codeberg.org/me/shop","powerState":"On"}`), 201)
	spec := e.wants(t, "box")
	if first.State != "waiting" || len(spec.Projects) != 1 || !spec.Projects[0].AccessChanged || !slices.Equal(spec.GitServers, []string{"codeberg.org"}) {
		t.Fatal(first, spec)
	}

	// What a sandbox says is bounded, and only about what was asked for.
	box.answer = said(first, 1, `"state":"failed","code":"nonsense","text":"no\u001b[31m\n<b>\u202e`+strings.Repeat("x", 500)+`","name":"evil","path":"/etc"`)
	p := get().Projects[0]
	if f := p.Failure; p.Name != "shop" || p.Path != "/workspace/shop" || f.Code != "other" || f.Message != "The project couldn't be created." ||
		!strings.HasPrefix(f.Text, "no[31m <b>x") || len(f.Text) != 300 {
		t.Errorf("%+v %+v", p, p.Failure)
	}
	// Its server is open: the refusal is the server's own.
	box.answer = said(first, 1, `"state":"failed","code":"blocked"`)
	if f := get().Projects[0].Failure; f.Code != "signin" || !strings.Contains(f.Message, "box needs an account on codeberg.org") {
		t.Errorf("%+v", f)
	}
	for _, nothing := range []string{said(first, 2, `"state":"done"`), said(first, 1, `"state":"<b>"`), `{"projects":[{"id":"p000000000000","attempt":1,"state":"done"}]}`} {
		box.answer = nothing
		if list := get(); !list.Answered || len(list.Projects) != 1 || list.Projects[0].State != "waiting" {
			t.Error(nothing, list)
		}
	}
	for _, broken := range []string{"", "[]", strings.Repeat(" ", 70<<10) + `{"projects":[]}`} {
		box.answer = broken
		if get().Answered {
			t.Errorf("%.20q counts as an answer", broken)
		}
	}

	retry := path + "/" + first.ID + "/retry"
	box.answer = said(first, 1, `"state":"working"`)
	expect(t, e.change("POST", retry, `{}`), 409, "hasn't failed")
	box.answer = said(first, 1, `"state":"failed","code":"exists"`)
	expect(t, e.change("POST", retry, `{"kind":"folder"}`), 400)
	again := read[Project](t, e.change("POST", retry, `{"kind":"existing"}`), 200)
	if s := e.wants(t, "box").Projects[0]; again.Kind != "existing" || again.State != "waiting" || s.Attempt != 2 || s.Kind != "existing" || s.URL == "" {
		t.Error(again, s)
	}
	// The report of the attempt before says nothing about this one.
	if s := get().Projects[0].State; s != "waiting" {
		t.Error(s)
	}

	// What is done makes room for the next, also for its name.
	expect(t, e.change("POST", path, `{"kind":"folder","name":"shop"}`), 409, "already has a project named shop", `"field":"name"`)
	box.answer = said(first, 2, `"state":"done","noBranch":true`)
	if p := get().Projects[0]; p.State != "done" || !p.NoBranch {
		t.Error(p)
	}
	second := read[Project](t, e.change("POST", path, `{"kind":"folder","name":"shop"}`), 201)
	if spec = e.wants(t, "box"); len(spec.Projects) != 1 || spec.Projects[0].ID != second.ID || spec.Projects[0].AccessChanged {
		t.Error(spec.Projects)
	}

	expect(t, e.change("DELETE", path+"/"+second.ID, ""), 200)
	expect(t, e.change("DELETE", path+"/"+second.ID, ""), 404)
	expect(t, e.change("POST", retry, `{}`), 404)
	if spec = e.wants(t, "box"); len(spec.Projects) != 0 || len(spec.GitServers) != 1 {
		t.Error(spec)
	}
}

func TestProjectsAreTheOwners(t *testing.T) {
	bobs := runningWith("bobs", "bob", func(ws *v1alpha1.Workspace) {
		ws.Spec.Projects = []v1alpha1.Project{{ID: "p0123456789ab", Kind: "folder", Name: "x", Folder: "x", Attempt: 1}}
	})
	box, with := newHelper(t)
	e := newEnv(t, with, homeUser("alice", true), bobs, runningWith("box", "alice", nil))
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/bobs/projects", ""), 404)
	expect(t, e.change("POST", "workspaces/bobs/projects", `{"kind":"folder","name":"y"}`), 404)
	expect(t, e.change("POST", "workspaces/bobs/projects/p0123456789ab/retry", `{}`), 404)
	expect(t, e.change("DELETE", "workspaces/bobs/projects/p0123456789ab", ""), 404)
	expect(t, e.do("POST", "/.kaw/api/v1/workspaces/box/projects", `{"kind":"folder","name":"y"}`), 403, "verified")
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/box/projects/x/y", ""), 404)
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/box/projects/", ""), 404)
	expect(t, e.change("PUT", "workspaces/box/projects", `{}`), 405)
	// An address may hold a token: errors don't quote it.
	rec := e.change("POST", "workspaces/box/projects", `{"kind":"clone","url":"https://sk-secret@x.org/a","sk-secret":1}`)
	if expect(t, rec, 400); strings.Contains(rec.Body.String(), "sk-secret") {
		t.Error(rec.Body)
	}
	if box.asked != 0 || len(e.wants(t, "bobs").Projects) != 1 || len(e.wants(t, "box").Projects) != 0 {
		t.Error("something changed")
	}
}

func TestProjectsLimitAndProblem(t *testing.T) {
	full := runningWith("full", "alice", func(ws *v1alpha1.Workspace) {
		for i := range maxProjects {
			ws.Spec.Projects = append(ws.Spec.Projects, v1alpha1.Project{ID: fmt.Sprintf("p%012d", i), Kind: "folder", Name: fmt.Sprint(i), Folder: fmt.Sprint("f", i), Attempt: 1})
		}
		meta.SetStatusCondition(&ws.Status.Conditions, metav1.Condition{Type: v1alpha1.ConditionProjectsFollowed, Status: metav1.ConditionFalse, Reason: v1alpha1.ReasonRestartNeeded})
	})
	box, with := newHelper(t)
	e := newEnv(t, with, homeUser("alice", true), full)
	expect(t, e.change("POST", "workspaces/full/projects", `{"kind":"folder","name":"y"}`), 409, "20 projects waiting")
	if list := read[projectList](t, e.do("GET", "/.kaw/api/v1/workspaces/full/projects", ""), 200); list.Problem != "restart" || list.Answered || box.asked != 0 {
		t.Error(list, box.asked)
	}
}
