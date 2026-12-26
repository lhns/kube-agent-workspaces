// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

func gitEnv(t *testing.T, mod func(*config.Config), objs ...client.Object) *env {
	t.Helper()
	return newEnv(t, func(o *Options) {
		cfg := *o.Config
		cfg.Home.PublicHost = "agents.example.com"
		cfg.GitServers = []config.GitServer{{URL: "https://git.lan:3443", Addresses: []string{"192.168.1.2"}}}
		if mod != nil {
			mod(&cfg)
		}
		o.Config = &cfg
	}, append([]client.Object{homeUser("alice", true)}, objs...)...)
}

// opened are the servers of alice's sandbox of this name.
func opened(t *testing.T, e *env, name string) []string {
	t.Helper()
	ws := &v1alpha1.Workspace{}
	must(t, e.c.Get(t.Context(), client.ObjectKey{Namespace: testNS, Name: names.Object(name, "alice")}, ws))
	return ws.Spec.GitServers
}

func TestOpenGitServers(t *testing.T) {
	e := gitEnv(t, nil)
	expect(t, e.change("POST", "workspaces", `{"name":"demo","gitServers":["Codeberg.org","git.lan:3443","github.com","codeberg.org:443"]}`), 201,
		`"gitServers":["codeberg.org","git.lan:3443"]`)
	// github.com is reached anyway: nothing is opened for it.
	if got := opened(t, e, "demo"); !slices.Equal(got, []string{"codeberg.org", "git.lan:3443"}) {
		t.Error(got)
	}
	expect(t, e.change("PATCH", "workspaces/demo", `{"gitServers":["codeberg.org","gitlab.com"]}`), 200, `"gitServers":["codeberg.org","gitlab.com"]`)
	// A change of something else leaves them.
	expect(t, e.change("PATCH", "workspaces/demo", `{"powerState":"Off"}`), 200, `"gitServers":["codeberg.org","gitlab.com"]`)
	expect(t, e.change("PATCH", "workspaces/demo", `{"gitServers":[]}`), 200, `"gitServers":[]`)
	if got := opened(t, e, "demo"); len(got) != 0 {
		t.Error("not closed", got)
	}
}

func TestRefusedGitServers(t *testing.T) {
	e := gitEnv(t, nil)
	expect(t, e.change("POST", "workspaces", `{"name":"demo"}`), 201, `"gitServers":[]`)
	for _, server := range []string{
		"", "localhost", "intranet", "10.0.0.1", "127.0.0.1", "169.254.169.254", "0x7f.0.0.0x1", "[::1]", "metadata.internal",
		"printer.local", "api.ns.svc", "api.ns.svc.cluster.local", "kubernetes.default.svc", "*", "*.example.org", "example.org.",
		"agents.example.com", "Agents.Example.Com", "agents.example.com:443", "git@codeberg.org", "ssh://codeberg.org",
		"https://codeberg.org", "codeberg.org/a", "codeberg.org:8443", "git.lan:22",
	} {
		b, _ := json.Marshal([]string{"codeberg.org", server})
		rec := e.change("PATCH", "workspaces/demo", `{"gitServers":`+string(b)+`}`)
		if rec.Code != 400 {
			t.Errorf("patch %q: %d %s", server, rec.Code, rec.Body)
		}
		if rec := e.change("POST", "workspaces", `{"name":"other","gitServers":`+string(b)+`}`); rec.Code != 400 {
			t.Errorf("create %q: %d %s", server, rec.Code, rec.Body)
		}
	}
	if got := opened(t, e, "demo"); len(got) != 0 {
		t.Error("opened", got)
	}
	var many []string
	for i := range maxGitServers + 1 {
		many = append(many, "s"+strconv.Itoa(i)+".example.org")
	}
	b, _ := json.Marshal(many)
	expect(t, e.change("PATCH", "workspaces/demo", `{"gitServers":`+string(b)+`}`), 400, "at most 20")
}

// An agent has no way to the gateway but through its proxy: without the sign-in proxy's address,
// a signed-in user, their cookie and their own origin, nothing is opened.
func TestOnlyTheUsersOwnRequestOpens(t *testing.T) {
	theirs := workspace("theirs", "bob")
	e := gitEnv(t, nil, workspace("mine", "alice"), theirs, homeUser("bob", true))
	const body = `{"gitServers":["evil.example.org"]}`
	for name, headers := range map[string][]string{
		"another origin": {"Origin", "http://evil.example.org"},
		"cross site":     {"Sec-Fetch-Site", "cross-site"},
		"same site only": {"Sec-Fetch-Site", "same-site"},
		"no token":       {"X-Kaw-CSRF", ""},
		"no cookie":      {"Cookie", ""},
		"no user":        {"Remote-User", ""},
	} {
		if rec := e.change("PATCH", "workspaces/mine", body, headers...); rec.Code != 403 && rec.Code != 401 {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
		if rec := e.change("POST", "git/check", `{"url":"https://codeberg.org/a/b"}`, headers...); rec.Code != 403 && rec.Code != 401 {
			t.Errorf("check, %s: %d %s", name, rec.Code, rec.Body)
		}
	}
	// Not from the sign-in proxy's address.
	const token = "0123456789012345678901234567890123456789012"
	req := httptest.NewRequest("PATCH", "/.kaw/api/v1/workspaces/mine", strings.NewReader(body))
	for k, v := range map[string]string{"Remote-User": "alice", "Cookie": "kaw_csrf=" + token, "X-Kaw-CSRF": token, "Origin": "http://example.com"} {
		req.Header.Set(k, v)
	}
	req.RemoteAddr = "10.1.2.3:5555"
	rec := httptest.NewRecorder()
	if e.h.ServeHTTP(rec, req); rec.Code != 403 {
		t.Error("untrusted address:", rec.Code)
	}
	expect(t, e.change("PATCH", "workspaces/theirs", body), 404)
	for _, ws := range []string{"mine", "theirs"} {
		got := &v1alpha1.Workspace{}
		must(t, e.c.Get(t.Context(), client.ObjectKey{Namespace: testNS, Name: ws}, got))
		if len(got.Spec.GitServers) != 0 {
			t.Error("opened", ws, got.Spec.GitServers)
		}
	}
}

// Whoever creates a sandbox with a repository has typed its address.
func TestRepositoryOpensItsServer(t *testing.T) {
	e := gitEnv(t, nil)
	expect(t, e.change("POST", "workspaces", `{"name":"a","repository":{"url":"https://codeberg.org/a/b"}}`), 201, `"gitServers":["codeberg.org"]`)
	expect(t, e.change("POST", "workspaces", `{"name":"b","repository":{"url":"https://github.com/a/b"}}`), 201, `"gitServers":[]`)
	expect(t, e.change("POST", "workspaces", `{"name":"c","repository":{"url":"https://agents.example.com/a/b"}}`), 400)
	// A grant that reaches the repository's host can go: the server stays closed then.
	expect(t, e.change("POST", "workspaces", `{"name":"d","repository":{"url":"https://api.deepseek.com/a/b"},"grants":["deepseek"]}`), 201, `"gitServers":[]`)
	expect(t, e.change("PATCH", "workspaces/d", `{"grants":[]}`), 200)
}

// What was opened stays when the administrator changes the list, and can still be closed.
func TestHeldGitServersStay(t *testing.T) {
	ws := workspace("mine", "alice")
	ws.Spec.GitServers = []string{"gone.lan:8443", "codeberg.org"}
	e := gitEnv(t, nil, ws)
	expect(t, e.change("PATCH", "workspaces/mine", `{"gitServers":["gone.lan:8443","codeberg.org","gitlab.com"]}`), 200)
	expect(t, e.change("PATCH", "workspaces/mine", `{"gitServers":["codeberg.org"]}`), 200, `"gitServers":["codeberg.org"]`)
	expect(t, e.change("PATCH", "workspaces/mine", `{"gitServers":["gone.lan:8443"]}`), 400)
}

func TestGitCheck(t *testing.T) {
	// Without accounts there is no intake to look with.
	off := gitEnv(t, nil)
	expect(t, off.change("POST", "git/check", `{"url":"https://codeberg.org/a/b"}`), 404)
	expect(t, off.change("POST", "git/check", `{"url":"https://127.0.0.1/a/b"}`), 400, "IP address")

	e, f := accountsEnv(t)
	f.answer = `{"host":"codeberg.org","state":"open"}`
	expect(t, e.change("POST", "git/check", `{"url":"https://codeberg.org/a/b"}`), 200, `"host":"codeberg.org"`, `"state":"open"`)
	var sent accounts.GitCheckRequest
	must(t, json.Unmarshal([]byte(f.bodies[0]), &sent))
	if f.paths[0] != accounts.PathGitCheck || sent.URL != "https://codeberg.org/a/b" {
		t.Error(f.paths, sent)
	}
	// Refused addresses never reach the controller, and no answer quotes a token.
	for _, bad := range []string{"https://10.0.0.1/a/b", "http://codeberg.org/a/b", "https://secret-token@codeberg.org/a/b", "https://x.svc/a/b"} {
		rec := e.change("POST", "git/check", `{"url":"`+bad+`"}`)
		if rec.Code != 400 || strings.Contains(rec.Body.String(), "secret-token") {
			t.Error(bad, rec.Code, rec.Body)
		}
	}
	if f.sent() != 1 {
		t.Error("sent", f.sent())
	}
	for range checksPerWindow - 1 {
		expect(t, e.change("POST", "git/check", `{"url":"https://codeberg.org/a/b"}`), 200)
	}
	expect(t, e.change("POST", "git/check", `{"url":"https://codeberg.org/a/b"}`), 429, "too many checks")
	expect(t, e.change("POST", "git/check", `{"url":"https://codeberg.org/a/b"}`, asBob...), 200)
}
