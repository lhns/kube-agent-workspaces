// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

const (
	mine, theirs = "a00000000000a", "a00000000000b"
	secretKey    = "sk-made-up-never-to-be-seen"
)

// fakeIntake records what the gateway sends the controller.
type fakeIntake struct {
	mu     sync.Mutex
	paths  []string
	bodies []string
	auth   string
	status int
	answer string
}

func (f *fakeIntake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths, f.bodies, f.auth = append(f.paths, r.URL.Path), append(f.bodies, string(b)), r.Header.Get("Authorization")
	w.WriteHeader(f.status)
	_, _ = io.WriteString(w, f.answer)
}

func (f *fakeIntake) sent() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.paths)
}

func accountOf(id, user string) *v1alpha1.Account {
	u := homeUser(user, true)
	return &v1alpha1.Account{
		ObjectMeta: metav1.ObjectMeta{Name: id, Namespace: testNS, OwnerReferences: []metav1.OwnerReference{
			{APIVersion: v1alpha1.GroupVersion.String(), Kind: "User", Name: u.Name, UID: u.UID, Controller: new(true)},
		}},
		Spec:   v1alpha1.AccountSpec{User: u.Name, Provider: "deepseek", Label: "of " + user, Models: []string{"deepseek-v4-pro"}, Harnesses: []string{"opencode"}},
		Status: v1alpha1.AccountStatus{Phase: v1alpha1.AccountReady, Spend: "1.5"},
	}
}

func accountsEnv(t *testing.T) (*env, *fakeIntake) {
	t.Helper()
	f := &fakeIntake{status: 200, answer: "{}"}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	alice, bob := homeUser("alice", true), homeUser("bob", true)
	alice.UID, bob.UID = "uid-alice", "uid-bob"
	a, b := accountOf(mine, "alice"), accountOf(theirs, "bob")
	a.OwnerReferences[0].UID, b.OwnerReferences[0].UID = alice.UID, bob.UID
	stale := workspace(names.Object("old", "alice"), "alice")
	stale.Status.Conditions = []metav1.Condition{{Type: v1alpha1.ConditionAccountsApplied, Status: metav1.ConditionFalse, Reason: "RestartNeeded"}}
	return newEnv(t, func(o *Options) {
		cfg := *o.Config
		cfg.Accounts = &config.Accounts{Intake: server.URL}
		o.Config, o.AccountsToken = &cfg, "the-token"
	}, alice, bob, a, b, stale), f
}

func (e *env) spec(t *testing.T, id string) v1alpha1.AccountSpec {
	t.Helper()
	a := &v1alpha1.Account{}
	must(t, e.c.Get(t.Context(), client.ObjectKey{Namespace: testNS, Name: id}, a))
	return a.Spec
}

func TestAccountsOff(t *testing.T) {
	e := newEnv(t, nil, homeUser("alice", true))
	expect(t, e.do("GET", "/.kaw/api/v1/accounts", ""), 200, `"enabled":false`, `"accounts":[]`)
	expect(t, e.change("POST", "accounts", `{"provider":"deepseek","key":"`+secretKey+`"}`), 404, codeNotFound)
	expect(t, e.change("DELETE", "accounts/"+mine, ""), 404)
}

func TestAccountsList(t *testing.T) {
	e, _ := accountsEnv(t)
	rec := e.do("GET", "/.kaw/api/v1/accounts", "")
	expect(t, rec, 200, `"enabled":true`, `"id":"`+mine+`"`, `"billing":"vendor"`, `"cost":{"spend":"1.5"}`, `"restartNeeded":["old"]`,
		`"id":"claude"`, `"billing":"plan"`)
	if strings.Contains(rec.Body.String(), theirs) || strings.Contains(rec.Body.String(), "of bob") {
		t.Error("another user's account is listed", rec.Body)
	}
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/old", ""), 200, `"restartNeeded":true`)
}

// Another user's account is a missing one, whatever is asked of it.
func TestOthersAccountsLookMissing(t *testing.T) {
	e, f := accountsEnv(t)
	before := e.spec(t, theirs)
	for _, r := range []struct{ method, path, body string }{
		{"PATCH", "accounts/" + theirs, `{"label":"x"}`},
		{"PATCH", "accounts/" + theirs, `{"nonsense":1}`},
		{"DELETE", "accounts/" + theirs, ""},
		{"PUT", "accounts/" + theirs + "/key", `{"key":"` + secretKey + `"}`},
		{"POST", "accounts/test", `{"id":"` + theirs + `"}`},
		{"DELETE", "accounts/a0000000000ff", ""},
		{"DELETE", "accounts/..", ""},
	} {
		rec := e.change(r.method, r.path, r.body)
		if rec.Code != 404 && !strings.HasSuffix(r.path, "..") {
			t.Error(r.method, r.path, rec.Code, rec.Body)
		}
	}
	if after := e.spec(t, theirs); after.Label != before.Label || f.sent() != 0 {
		t.Error("another user's account was reached", after, f.paths)
	}
}

func TestAccountChanges(t *testing.T) {
	e, f := accountsEnv(t)
	expect(t, e.change("PATCH", "accounts/"+mine, `{"label":"New","models":["a","b"],"harnesses":[]}`), 200, `"label":"New"`)
	if s := e.spec(t, mine); s.Label != "New" || len(s.Models) != 2 || len(s.Harnesses) != 0 {
		t.Error(s)
	}
	expect(t, e.change("PATCH", "accounts/"+mine, `{"harnesses":["other"]}`), 400)
	expect(t, e.change("PATCH", "accounts/"+mine, `{"provider":"openai"}`), 400)

	expect(t, e.change("PUT", "accounts/"+mine+"/key", `{"key":"`+secretKey+`"}`), 200)
	var sent accounts.KeyRequest
	must(t, json.Unmarshal([]byte(f.bodies[0]), &sent))
	if f.paths[0] != accounts.PathKey || f.auth != "Bearer the-token" || sent != (accounts.KeyRequest{User: names.User("alice"), Account: mine, Key: secretKey}) {
		t.Error(f.paths, sent.User, sent.Account)
	}

	f.answer, f.status = `{"id":"`+mine+`"}`, 201
	expect(t, e.change("POST", "accounts", `{"provider":"deepseek","key":"`+secretKey+`"}`), 201, `"id":"`+mine+`"`)
	var made accounts.CreateRequest
	must(t, json.Unmarshal([]byte(f.bodies[1]), &made))
	if made.User != names.User("alice") || made.Label != "DeepSeek" || len(made.Models) != 2 || len(made.Harnesses) != 2 {
		t.Error(made.User, made.Label, made.Models, made.Harnesses)
	}

	// The controller's message for the user reaches them; a refused token does not.
	f.answer, f.status = `{"code":"forbidden","message":"you have as many accounts as one user may have: delete one first"}`, 403
	expect(t, e.change("POST", "accounts", `{"provider":"deepseek","key":"`+secretKey+`"}`), 403, "as many accounts")
	f.answer, f.status = `{"code":"forbidden","message":"not allowed"}`, 401
	expect(t, e.change("POST", "accounts", `{"provider":"deepseek","key":"`+secretKey+`"}`), 503, codeUnavailable)

	expect(t, e.change("DELETE", "accounts/"+mine, ""), 202)
	expect(t, e.change("DELETE", "accounts/"+mine, ""), 404)
}

func TestAccountTests(t *testing.T) {
	e, f := accountsEnv(t)
	f.answer = `{"result":"refused"}`
	expect(t, e.change("POST", "accounts/test", `{"provider":"deepseek","key":"`+secretKey+`"}`), 200,
		`"result":"refused"`, "The provider refused this key.")
	for range testsPerWindow - 1 {
		expect(t, e.change("POST", "accounts/test", `{"id":"`+mine+`"}`), 200)
	}
	expect(t, e.change("POST", "accounts/test", `{"id":"`+mine+`"}`), 429, "too many tests")
	if f.sent() != testsPerWindow {
		t.Error(f.sent())
	}
	// Each user has a limit of their own.
	expect(t, e.change("POST", "accounts/test", `{"id":"`+theirs+`"}`, asBob...), 200)
}

// What LiteLLM would resolve is refused before the controller sees it, and no answer or log
// repeats what was sent.
func TestAccountsRefuseValuesAndKeepQuiet(t *testing.T) {
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	e, f := accountsEnv(t)
	var answers strings.Builder
	send := func(method, path, body string) {
		rec := e.change(method, path, body)
		answers.WriteString(rec.Body.String())
		if rec.Code != 400 {
			t.Error(method, path, body, rec.Code, rec.Body)
		}
	}
	for _, bad := range []string{"os.environ/LITELLM_MASTER_KEY", " OS.Environ/LITELLM_MASTER_KEY", "oidc/LITELLM_MASTER_KEY", "LITELLM_MASTER_KEY\\n123456", "\\tos.environ/LITELLM_MASTER_KEY"} {
		good := `"provider":"deepseek","key":"` + secretKey + `"`
		send("POST", "accounts", `{"provider":"deepseek","key":"`+bad+`"}`)
		send("POST", "accounts", `{`+good+`,"label":"`+bad+`"}`)
		send("POST", "accounts", `{`+good+`,"models":["`+bad+`"]}`)
		send("POST", "accounts/test", `{"provider":"deepseek","key":"`+bad+`"}`)
		send("POST", "accounts/test", `{`+good+`,"model":"`+bad+`"}`)
		send("PUT", "accounts/"+mine+"/key", `{"key":"`+bad+`"}`)
		send("PATCH", "accounts/"+mine, `{"label":"`+bad+`"}`)
		send("PATCH", "accounts/"+mine, `{"models":["`+bad+`"]}`)
	}
	// The parser's words would quote these.
	send("POST", "accounts", `{"`+secretKey+`":1}`)
	send("POST", "accounts", `{"provider":"deepseek","key":"`+secretKey+`"`)
	send("PUT", "accounts/"+mine+"/key", secretKey)
	if f.sent() != 0 {
		t.Error("the controller was asked", f.paths)
	}
	// Nor does an intake that fails.
	f.status, f.answer = 500, secretKey
	answers.WriteString(e.change("PUT", "accounts/"+mine+"/key", `{"key":"`+secretKey+`"}`).Body.String())
	all := answers.String() + log.String()
	if strings.Contains(all, secretKey) || strings.Contains(all, "MASTER") {
		t.Error("repeated:", all)
	}
}
