// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/names"
	"github.com/lhns/kube-agent-workspaces/internal/setup"
)

const setupAPI = "/.kaw/api/v1/setup"

func (e *env) stored(t *testing.T, user string) v1alpha1.SetupSpec {
	t.Helper()
	s := &v1alpha1.Setup{}
	must(t, e.c.Get(t.Context(), client.ObjectKey{Namespace: testNS, Name: names.User(user)}, s))
	return s.Spec
}

func (e *env) putFile(body string, headers ...string) *httptest.ResponseRecorder {
	return e.change("PUT", "setup/file", body, headers...)
}

func (e *env) del(path, version string) *httptest.ResponseRecorder {
	return e.change("DELETE", "setup/file?path="+url.QueryEscape(path)+"&version="+version, "")
}

func TestSetupIsSavedEntryByEntry(t *testing.T) {
	e := newEnv(t, nil)
	empty := read[setupView](t, e.do("GET", setupAPI, ""), 200)
	if len(empty.Files) != 0 || empty.Script != nil || empty.Limit != 900000 || !strings.Contains(empty.Example, "all agents") {
		t.Fatalf("%+v", empty)
	}
	a := read[setupSaved](t, e.putFile(`{"path":"~/.claude/CLAUDE.md","content":"<b> & c"}`), 200)
	if a.File.Path != ".claude/CLAUDE.md" || a.File.Version == "" || a.File.ChangedAt == nil || a.Version == empty.Version || a.File.Content != nil {
		t.Fatalf("%+v", a)
	}
	// The owner's object, which goes with them.
	s := &v1alpha1.Setup{}
	must(t, e.c.Get(t.Context(), client.ObjectKey{Namespace: testNS, Name: names.User("alice")}, s))
	if ref := metav1.GetControllerOf(s); ref == nil || ref.Kind != "User" || ref.Name != names.User("alice") {
		t.Error("the setup stays when its user goes", s.OwnerReferences)
	}
	link := read[setupSaved](t, e.putFile(`{"path":".codex/AGENTS.md","link":"~/.claude/CLAUDE.md"}`), 200)
	read[setupSaved](t, e.putFile(`{"path":"tool","content":"","executable":true}`), 200)

	// Two windows: different files don't touch each other, the same one does.
	const changed = "This file was changed in another window. Copy your text, then reload the page."
	b := read[setupSaved](t, e.putFile(`{"path":".claude/CLAUDE.md","version":"`+a.File.Version+`","content":"window one"}`), 200)
	expect(t, e.putFile(`{"path":".claude/CLAUDE.md","version":"`+a.File.Version+`","content":"window two"}`), 409, changed)
	expect(t, e.del(".claude/CLAUDE.md", a.File.Version), 409, changed)
	expect(t, e.putFile(`{"path":".codex/AGENTS.md","version":"`+link.File.Version+`","link":".claude/skills"}`), 200)
	expect(t, e.putFile(`{"path":".claude/CLAUDE.md","content":"new"}`), 409, "Your setup already has ~/.claude/CLAUDE.md.", `"field":"path"`)
	expect(t, e.putFile(`{"path":"gone","version":"`+a.File.Version+`","content":""}`), 409, changed)

	// Moved, and not onto another.
	expect(t, e.putFile(`{"path":"tool","from":".claude/CLAUDE.md","version":"`+b.File.Version+`","content":"x"}`), 409, "already has ~/tool")
	expect(t, e.putFile(`{"path":"notes/a","from":"~/.claude/CLAUDE.md","version":"`+b.File.Version+`","content":"moved"}`), 200)
	spec := e.stored(t, "alice")
	if _, there := spec.Files[".claude/CLAUDE.md"]; there || string(spec.Files["notes/a"].Content) != "moved" || len(spec.Files) != 3 {
		t.Fatal(spec.Files)
	}

	// The version of an answer holds for the next change, also of an empty file.
	empty2 := read[setupSaved](t, e.putFile(`{"path":"e","content":""}`), 200)
	again := read[setupSaved](t, e.putFile(`{"path":"e","version":"`+empty2.File.Version+`","content":""}`), 200)
	expect(t, e.del("e", again.File.Version), 200)

	// A file becomes a link and back without keeping anything of before.
	v := read[setupSaved](t, e.putFile(`{"path":"tool","version":"`+setup.FileVersion(spec.Files["tool"])+`","link":"notes/a"}`), 200)
	if f := e.stored(t, "alice").Files["tool"]; f.Executable || f.Link != "notes/a" {
		t.Error(f)
	}
	expect(t, e.putFile(`{"path":"tool","version":"`+v.File.Version+`","content":"again"}`), 200)
	if f := e.stored(t, "alice").Files["tool"]; f.Link != "" || string(f.Content) != "again" {
		t.Error(f)
	}

	expect(t, e.del("notes/a", setup.FileVersion(e.stored(t, "alice").Files["notes/a"])), 200)
	expect(t, e.del("notes/a", "gone-already"), 200)

	// The script.
	const other = "The script was changed in another window."
	s1 := read[setupSaved](t, e.change("PUT", "setup/script", `{"content":"mise install\n"}`), 200)
	expect(t, e.change("PUT", "setup/script", `{"content":"two"}`), 409, other)
	all := read[setupView](t, e.do("GET", setupAPI, ""), 200)
	if all.Script.Version != s1.Script.Version || *all.Script.Content != "mise install\n" || all.Version != s1.Version || len(all.Files) != 2 ||
		all.Files[0].Path != ".codex/AGENTS.md" || all.Files[0].Link != ".claude/skills" || *all.Files[1].Content != "again" {
		t.Errorf("%+v", all)
	}
	expect(t, e.change("PUT", "setup/script", `{"content":"","version":"`+s1.Script.Version+`"}`), 200)
	if e.stored(t, "alice").Script != nil {
		t.Error("the script stayed")
	}
}

func TestSetupRefusals(t *testing.T) {
	e := newEnv(t, nil)
	expect(t, e.putFile(`{"path":".agents/skills","link":".claude/skills"}`), 200)
	expect(t, e.putFile(`{"path":"d/f","content":""}`), 200)
	platform := "belongs to the platform, so it can't be part of your setup."
	home := "Files can only be in the home folder. Start the path with ~/."
	name := "This isn't a file name."
	for body, want := range map[string][]string{
		`{"path":"~/.paseo/config.json","content":""}`:                         {"~/.paseo " + platform, `"field":"path"`},
		`{"path":".t3","content":""}`:                                          {"~/.t3 " + platform},
		`{"path":"x","link":"~/.kaw/setup"}`:                                   {"~/.kaw " + platform, `"field":"link"`},
		`{"path":"x","link":".Paseo"}`:                                         {platform},
		`{"path":"．ＰＡＳＥＯ/x","content":""}`:                                     {platform},
		`{"path":"/etc/x","content":""}`:                                       {home},
		`{"path":"a/../.paseo","content":""}`:                                  {home},
		`{"path":"x","link":"../x"}`:                                           {home},
		`{"path":"a//b","content":""}`:                                         {name},
		`{"path":"a/","content":""}`:                                           {name},
		`{"path":"a\nb","content":""}`:                                         {name},
		`{"path":"x","link":""}`:                                               {name},
		`{"path":"x","link":"."}`:                                              {name},
		`{"path":"x","link":"x"}`:                                              {"A link can't lead to itself."},
		`{"path":".agents/skills/a","content":""}`:                             {"~/.agents/skills is a link here, so nothing can be put below it."},
		`{"path":"d/f/g","content":""}`:                                        {"~/d/f is a file here"},
		`{"path":"d","content":""}`:                                            {"Your setup has files below ~/d, so it can't be a file or a link."},
		`{"path":"bin","content":"a\u0000b"}`:                                  {"This file isn't text. Let the script download it instead.", `"field":"content"`},
		"{\"path\":\"bin\",\"content\":\"\xff\"}":                              {"This file isn't text."},
		`{"path":"x"}`:                                                         {"give content or link"},
		`{"path":"x","content":"","link":"y"}`:                                 {"give content or link"},
		`{"path":"x","link":"y","executable":true}`:                            {"a link has no executable"},
		`{"path":"x","from":"d/f","content":""}`:                               {"from needs the version"},
		`{"path":"x","content":"secret","mode":1}`:                             {"bad request body"},
		`{"path":"big","content":"` + strings.Repeat("a", 1_100_000) + `"}`:    {"Your setup is too large: 1.2 MB, and 900 KB fit. Let the script download what is large."},
		`{"path":"big","content":"` + strings.Repeat(`\u0001`, 340_000) + `"}`: {"too large", "900 KB fit"},
	} {
		rec := e.putFile(body)
		if rec.Code != 400 && rec.Code != 413 {
			t.Errorf("%.60s: %d %.200s", body, rec.Code, rec.Body)
			continue
		}
		expect(t, rec, rec.Code, want...)
		if strings.Contains(rec.Body.String(), "secret") {
			t.Error("the content is quoted", rec.Body)
		}
	}
	expect(t, e.change("PUT", "setup/script", "{\"content\":\"\xff\"}"), 400, "isn't text")
	expect(t, e.change("PUT", "setup/script", `{}`), 400)
	if len(e.stored(t, "alice").Files) != 2 {
		t.Error("something was stored", e.stored(t, "alice").Files)
	}

	// 2 MB for these two, 16 KB for every other request.
	long := `{"path":"x","content":"` + strings.Repeat("a", 30_000) + `"}`
	expect(t, e.putFile(long), 200)
	expect(t, e.change("POST", "workspaces", `{"name":"`+strings.Repeat("a", 30_000)+`"}`), 413)
	expect(t, e.putFile(`{"path":"y","content":"`+strings.Repeat("a", 2_100_000)+`"}`), 413, "Your setup is too large: 900 KB fit.")

	// The number of files.
	files := map[string]v1alpha1.SetupFile{}
	for i := range setup.MaxFiles {
		files[strings.Repeat("f", 1+i%150)+"-"+string(rune('a'+i/150))] = v1alpha1.SetupFile{}
	}
	s := &v1alpha1.Setup{}
	must(t, e.c.Get(t.Context(), client.ObjectKey{Namespace: testNS, Name: names.User("alice")}, s))
	s.Spec.Files = files
	must(t, e.c.Update(t.Context(), s))
	expect(t, e.putFile(`{"path":"one-more","content":""}`), 400, "too many files")
}

// Every path of the setup is the signed-in user's own, and nothing else reaches it.
func TestSetupIsTheOwners(t *testing.T) {
	e := newEnv(t, nil, runningWith("box", "bob", func(w *v1alpha1.Workspace) { w.Spec.UseSetup = true }))
	bob := []string{"Remote-User", "bob"}
	made := read[setupSaved](t, e.putFile(`{"path":"a","content":"of bob"}`, bob...), 200)

	alice := e.do("GET", setupAPI, "")
	expect(t, alice, 200, `"files":[]`)
	expect(t, e.putFile(`{"path":"a","version":"`+made.File.Version+`","content":"of alice"}`), 409)
	expect(t, e.del("a", made.File.Version), 200)
	if string(e.stored(t, "bob").Files["a"].Content) != "of bob" {
		t.Error("another user's was changed")
	}
	for _, r := range [][2]string{{"GET", "workspaces/box/setup"}, {"POST", "workspaces/box/setup/run"}, {"POST", "workspaces/box/setup/replace"}} {
		expect(t, e.change(r[0], r[1], `{"version":"x","path":"a","seen":""}`), 404, "no such sandbox")
	}
	// No owner can be named.
	expect(t, e.do("GET", setupAPI+"/"+names.User("bob"), ""), 404)
	expect(t, e.do("GET", "/.kaw/api/v1/setups", ""), 404)

	// A key for a tool or a sandbox's token is no sign-in.
	for _, h := range [][]string{{"Remote-User", "", "Authorization", "Bearer sk-made-up"}, {"Remote-User", "", "Cookie", "kaw_csrf=x"}} {
		expect(t, e.do("GET", setupAPI, "", h...), 401)
		expect(t, e.change("PUT", "setup/script", `{"content":"x"}`, h...), 401)
	}
	// And a change needs the page's token.
	expect(t, e.do("PUT", setupAPI+"/script", `{"content":"x"}`), 403)
	expect(t, e.do("DELETE", setupAPI+"/file?path=a&version=1", ""), 403)
}

// The switch: on for a new sandbox, as the disk had it for a restored one, and changeable.
func TestUseSetup(t *testing.T) {
	u := homeUser("alice", true)
	u.Status.Disks = []v1alpha1.Disk{
		{Name: "had", Storage: "2Gi", UID: "u1", UseSetup: true},
		{Name: "before", Storage: "2Gi", UID: "u2"},
		{Name: "asked", Storage: "2Gi", UID: "u3", UseSetup: true},
	}
	e := newEnv(t, nil, u, workspace("old", "alice"))
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/old", ""), 200, `"useSetup":false`)
	expect(t, e.change("POST", "workspaces", `{"name":"new"}`), 201, `"useSetup":true`)
	expect(t, e.change("POST", "workspaces", `{"name":"plain","useSetup":false}`), 201, `"useSetup":false`)
	expect(t, e.change("POST", "workspaces", `{"name":"had","restore":true}`), 201, `"useSetup":true`)
	expect(t, e.change("POST", "workspaces", `{"name":"before","restore":true}`), 201, `"useSetup":false`)
	expect(t, e.change("POST", "workspaces", `{"name":"asked","restore":true,"useSetup":false}`), 201, `"useSetup":false`)
	expect(t, e.do("GET", "/.kaw/api/v1/disks", ""), 200, `"useSetup":true`)
	expect(t, e.change("PATCH", "workspaces/old", `{"useSetup":true}`), 200, `"useSetup":true`)
	if !e.wants(t, "old").UseSetup {
		t.Error("not switched on")
	}
	expect(t, e.change("PATCH", "workspaces/old", `{"useSetup":false}`), 200, `"useSetup":false`)
}

// box stands for the helper in a sandbox.
type box struct {
	mu     sync.Mutex
	report string
	// post answers a POST: the status, and the report with 200.
	post   func(path string, n int) int
	posted []string
}

func newBox(t *testing.T) (*box, func(*Options)) {
	b := &box{report: `{"version":""}`, post: func(string, int) int { return 200 }}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		defer b.mu.Unlock()
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			b.posted = append(b.posted, r.URL.Path+" "+string(body))
			if status := b.post(r.URL.Path, len(b.posted)); status != 200 {
				w.WriteHeader(status)
				return
			}
		} else if r.URL.Path != "/setup" {
			w.WriteHeader(404)
			return
		}
		_, _ = io.WriteString(w, b.report)
	}))
	t.Cleanup(s.Close)
	target, err := url.Parse(s.URL)
	must(t, err)
	return b, func(o *Options) { o.Projects = func(*v1alpha1.Workspace) *url.URL { return target } }
}

func (b *box) set(report string) { b.mu.Lock(); defer b.mu.Unlock(); b.report = report }
func (b *box) posts() []string   { b.mu.Lock(); defer b.mu.Unlock(); return b.posted }

func using(w *v1alpha1.Workspace) { w.Spec.UseSetup = true }

func TestSetupInASandbox(t *testing.T) {
	b, with := newBox(t)
	since := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	oom := func(w *v1alpha1.Workspace) {
		using(w)
		w.Status.Conditions = []metav1.Condition{{Type: v1alpha1.ConditionMemoryRestart, Status: metav1.ConditionTrue, Reason: "OOMKilled",
			LastTransitionTime: metav1.NewTime(since.Add(time.Minute))}}
	}
	off := runningWith("off", "alice", using)
	off.Spec.PowerState, off.Status.Phase = v1alpha1.PowerOff, v1alpha1.PhaseOff
	old := func(reason string) func(*v1alpha1.Workspace) {
		return func(w *v1alpha1.Workspace) {
			using(w)
			w.Status.Conditions = []metav1.Condition{{Type: v1alpha1.ConditionSetupFollowed, Status: metav1.ConditionFalse, Reason: reason}}
		}
	}
	e := newEnv(t, with, runningWith("on", "alice", using), runningWith("oom", "alice", oom), off,
		runningWith("before", "alice", old(v1alpha1.ReasonRestartNeeded)), runningWith("image", "alice", old(v1alpha1.ReasonImageUnable)))
	get := func(name string) sandboxSetup {
		t.Helper()
		return read[sandboxSetup](t, e.do("GET", "/.kaw/api/v1/workspaces/"+name+"/setup", ""), 200)
	}

	// Only known words and paths that could be in a setup, and plain text.
	b.set(`{"version":"9b1c","full":true,"extra":"<script>","kept":[
		{"path":".claude/settings.json","why":"changed","seen":"3f9a"},
		{"path":".claude/settings.json","why":"there","seen":""},
		{"path":"a\u001bb","why":"changed","seen":""},
		{"path":".paseo/config.json","why":"changed","seen":""},
		{"path":"/etc/x","why":"changed","seen":""},
		{"path":"b","why":"<b>","seen":""},
		{"path":"c","why":"changed","seen":"<b>"},
		{"path":"d","why":"deleted","seen":""}],
		"script":{"state":"failed","since":"2027-01-01T13:00:00+01:00","seconds":-4,"output":"\u001b[31mred\u001b[0m\u202e\u0007\nline"}}`)
	got := get("on")
	if !got.Answered || got.Version != "9b1c" || !got.Full || len(got.Kept) != 2 || got.Kept[0].Path != ".claude/settings.json" || got.Kept[1].Path != "d" ||
		got.Script.Since != "2027-01-01T12:00:00Z" || got.Script.Seconds != 0 || got.Script.Output != "red\nline" {
		t.Errorf("%+v %+v", got, got.Script)
	}
	b.set(`{"version":"9b1c","script":{"state":"<hi>","output":"x"}}`)
	if get("on").Script != nil {
		t.Error("an unknown state")
	}
	b.set(`{"version":"9b1c","script":{"state":"done","output":"` + strings.Repeat("é", 20_000) + `end"}}`)
	if o := get("on").Script.Output; len(o) > 16<<10 || !strings.HasSuffix(o, "éend") || !strings.HasPrefix(o, "é") {
		t.Error("output not cut to its end", len(o))
	}
	b.set(`{"version":"9b1c","script":{"state":"interrupted","since":"2027-01-01T12:00:00Z"}}`)
	if get("oom").Script.State != "killed" || get("on").Script.State != "interrupted" {
		t.Error("lack of memory")
	}
	// A restart long before it began was not the end of it.
	b.set(`{"version":"9b1c","script":{"state":"interrupted","since":"2027-01-01T14:00:00Z"}}`)
	if get("oom").Script.State != "interrupted" {
		t.Error("an old restart")
	}
	for _, report := range []string{
		``, `nonsense`, `{"projects":[]}`, `{"version":"<b>"}`, `{"version":"9b1c","full":"yes"}`,
		`{"version":"9b1c","x":"` + strings.Repeat("a", 600<<10) + `"}`,
	} {
		b.set(report)
		if got := get("on"); got.Answered || got.Version != "" || len(got.Kept) != 0 {
			t.Errorf("%.40s: %+v", report, got)
		}
	}
	for name, problem := range map[string]string{"off": "", "before": "restart", "image": "image"} {
		if got := get(name); got.Answered || got.Problem != problem {
			t.Errorf("%s: %+v", name, got)
		}
	}
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/before", ""), 200, `"setup":"restart"`)
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/image", ""), 200, `"setup":"image"`)
	if strings.Contains(e.do("GET", "/.kaw/api/v1/workspaces/on", "").Body.String(), `"setup":`) {
		t.Error("nothing is wrong with it")
	}
}

func TestRunAndReplace(t *testing.T) {
	b, with := newBox(t)
	off := runningWith("off", "alice", using)
	off.Spec.PowerState = v1alpha1.PowerOff
	starting := runningWith("starting", "alice", using)
	starting.Status.Phase = v1alpha1.PhaseStarting
	e := newEnv(t, with, runningWith("on", "alice", using), runningWith("no", "alice", nil), off, starting)
	e.h.runWait = 100 * time.Millisecond
	saved := read[setupSaved](t, e.change("PUT", "setup/script", `{"content":"x"}`), 200)
	expect(t, e.putFile(`{"path":"mine","content":"y"}`), 200)
	version := read[setupView](t, e.do("GET", setupAPI, ""), 200).Version
	run := func(name, version string) *httptest.ResponseRecorder {
		return e.change("POST", "workspaces/"+name+"/setup/run", `{"version":"`+version+`"}`)
	}
	replace := func(name, path string) *httptest.ResponseRecorder {
		return e.change("POST", "workspaces/"+name+"/setup/replace", `{"path":"`+path+`","seen":"3f"}`)
	}

	expect(t, run("on", saved.Version), 409, "changed in another window")
	expect(t, run("no", version), 409, "Use my setup is off in no.")
	expect(t, run("off", version), 409, "off is stopped. It gets your setup when it starts.")
	expect(t, run("starting", version), 503, "starting doesn't answer right now, so nothing was changed.")
	if len(b.posts()) != 0 {
		t.Fatal("asked", b.posts())
	}
	expect(t, run("on", version), 200, `"answered":true`)
	if p := b.posts(); len(p) != 1 || p[0] != `/setup/run {"version":"`+version+`"}` {
		t.Fatal("not once", p)
	}
	// The sandbox doesn't have the change yet, and then has.
	b.post = func(_ string, n int) int {
		if n < 3 {
			return 409
		}
		return 200
	}
	b.posted = nil
	e.h.runWait = 5 * time.Second
	expect(t, run("on", version), 200)
	if len(b.posts()) != 3 {
		t.Error(b.posts())
	}
	e.h.runWait = 100 * time.Millisecond
	b.post = func(string, int) int { return 409 }
	expect(t, run("on", version), 409, "on doesn't have your latest change yet")
	for status, want := range map[int]string{405: "The image of on is too old", 500: "on doesn't answer right now"} {
		b.post, b.posted = func(string, int) int { return status }, nil
		if rec := run("on", version); !strings.Contains(strings.ReplaceAll(rec.Body.String(), `\u0027`, "'"), want) || len(b.posts()) != 1 {
			t.Error(status, rec.Body, b.posts())
		}
	}

	// Only a path of the setup, or one the sandbox says it kept.
	b.post, b.posted = func(string, int) int { return 200 }, nil
	b.set(`{"version":"9b","kept":[{"path":"gone-from-setup","why":"changed","seen":"3f"}]}`)
	expect(t, replace("on", "~/mine"), 200)
	expect(t, replace("on", "gone-from-setup"), 200)
	expect(t, replace("on", "other"), 404, "no such file in your setup")
	expect(t, replace("on", ".paseo/config.json"), 404)
	if p := b.posts(); len(p) != 2 || p[0] != `/setup/replace {"path":"mine","seen":"3f"}` {
		t.Error(p)
	}
	b.post = func(string, int) int { return 409 }
	expect(t, replace("on", "mine"), 409, "It changed again in on, so nothing was done.")

	// Nothing of it is stored.
	spec := e.wants(t, "on")
	if b, _ := json.Marshal(spec); strings.Contains(string(b), "mine") {
		t.Error(spec)
	}

	// Nobody answers.
	gone := newEnv(t, func(o *Options) {
		o.Projects = func(*v1alpha1.Workspace) *url.URL { return &url.URL{Scheme: "http", Host: "127.0.0.1:1"} }
	}, runningWith("on", "alice", using))
	expect(t, gone.do("GET", "/.kaw/api/v1/workspaces/on/setup", ""), 200, `"answered":false`)
	expect(t, gone.change("POST", "workspaces/on/setup/replace", `{"path":"x","seen":""}`), 503, "answer right now")
}
