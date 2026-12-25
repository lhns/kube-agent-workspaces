// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/guard"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

// fakeServers stands in for GitHub, a Forgejo server (git.example.org) and another one
// (plain.example.org). Tokens are made up.
type fakeServers struct {
	mu sync.Mutex
	// refused answers 401 for this token from now on.
	refused string
	// private asks for a login before it says its version.
	private bool
	asked   []string
}

func (g *fakeServers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.asked = append(g.asked, r.Host+r.URL.RequestURI())
	_, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	answer := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	if token != "" && token == g.refused {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	repo := func(id int, name, updated string, private, push bool) map[string]any {
		host := r.Host
		if host == "api.github.com" {
			host = "github.com"
		}
		return map[string]any{"id": id, "full_name": name, "private": private, "updated_at": updated,
			"description": "d", "clone_url": "https://" + host + "/" + name + ".git", "permissions": map[string]any{"push": push}}
	}
	switch r.Host {
	case "api.github.com":
		switch {
		case token != "gho_alice1234" && token != "ghp_norepo1234" && token != "gho_other1234":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/user":
			w.Header().Set("X-OAuth-Scopes", "gist, read:org, repo")
			if token == "ghp_norepo1234" {
				w.Header().Set("X-OAuth-Scopes", "gist")
			}
			login := "octo"
			if token == "gho_other1234" {
				login = "other"
			}
			answer(map[string]any{"id": 7, "login": login, "name": "The \"Octo\"\n"})
		case r.URL.Path == "/user/repos":
			answer([]any{repo(1, "octo/one", "2026-01-02T00:00:00Z", false, true), repo(2, "octo/two", "2026-01-01T00:00:00Z", true, true)})
		case r.URL.Path == "/search/repositories" && r.URL.Query().Get("q") == "slow":
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/search/repositories" && r.URL.Query().Get("q") == "odd":
			w.WriteHeader(http.StatusUnprocessableEntity)
			answer(map[string]any{"message": "GitHub's own words with gho_alice1234"})
		case r.URL.Path == "/search/repositories":
			answer(map[string]any{"items": []any{repo(3, "x/found", "2026-01-03T00:00:00Z", false, false),
				map[string]any{"id": 9, "full_name": "evil", "clone_url": "https://evil.example.org/a.git"}}})
		}
	case "git.example.org":
		switch {
		case r.URL.Path == "/api/v1/version":
			if g.private && token == "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			answer(map[string]any{"version": "13.0.0"})
		case r.URL.Path == "/api/v1/users/ann":
			if token != "" {
				answer(map[string]any{"email": "real@example.org"})
				return
			}
			answer(map[string]any{"email": "ann@noreply.example.org"})
		case token != "token-ann-made-up" && token != "token-nouser-made-up" && token != "token-norepo-made-up" && token != "token-bob-made-up":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/api/v1/user":
			if token == "token-nouser-made-up" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			login := "ann"
			if token == "token-bob-made-up" {
				login = "bob"
			}
			answer(map[string]any{"login": login, "email": "real@example.org"})
		case token == "token-norepo-made-up":
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/api/v1/repos/search":
			answer(map[string]any{"data": []any{repo(4, "ann/priv", "2026-02-01T00:00:00Z", true, true), repo(5, "bob/pub", "2026-03-01T00:00:00Z", false, false)}})
		case r.URL.Path == "/api/v1/user/repos":
			answer([]any{repo(6, "ann/old", "2025-01-01T00:00:00Z", false, true), repo(4, "ann/priv", "2026-02-01T00:00:00Z", true, true)})
		}
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

type gitEnv struct {
	t       *testing.T
	in      *Intake
	client  client.Client
	servers *fakeServers
	logs    *bytes.Buffer
}

func newGitEnv(t *testing.T) *gitEnv {
	t.Helper()
	servers := &fakeServers{}
	backend := httptest.NewTLSServer(servers)
	t.Cleanup(backend.Close)
	scheme, err := v1alpha1.Scheme()
	noErr(t, err)
	user := &v1alpha1.User{ObjectMeta: metav1.ObjectMeta{Name: names.User("alice"), Namespace: "ns", UID: "uid-alice"}, Spec: v1alpha1.UserSpec{Name: "alice"}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(user).WithStatusSubresource(&v1alpha1.Account{}).Build()
	in := &Intake{applier: applier{Client: c, APIReader: c}, Namespace: "ns", Token: "t", Config: &config.Config{Home: config.Home{PublicHost: "kaw.example.org"}}}
	in.gitClient = func(config.GitServer) *http.Client {
		return &http.Client{Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				if strings.HasPrefix(address, "inside.") {
					return nil, guard.ErrPrivate
				}
				return new(net.Dialer).DialContext(ctx, network, backend.Listener.Addr().String())
			},
		}}
	}
	logs := &bytes.Buffer{}
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &gitEnv{t: t, in: in, client: c, servers: servers, logs: logs}
}

// post asks the intake. No answer may hold a token.
func (e *gitEnv) post(path string, body any) (int, string) {
	e.t.Helper()
	b, err := json.Marshal(body)
	noErr(e.t, err)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer t")
	rec := httptest.NewRecorder()
	e.in.ServeHTTP(rec, req)
	answer := rec.Body.String()
	for _, token := range []string{"gho_alice1234", "gho_other1234", "gho_wrong1234", "ghp_norepo1234", "-made-up"} {
		if strings.Contains(answer, token) || strings.Contains(e.logs.String(), token) {
			e.t.Error("a token was answered or logged:", answer, e.logs.String())
		}
	}
	return rec.Code, answer
}

func (e *gitEnv) add(provider, server, key, username string) (int, string) {
	return e.post(accounts.PathCreate, accounts.CreateRequest{User: names.User("alice"), Provider: provider, Server: server, Key: key, Username: username})
}

func (e *gitEnv) added(provider, server, key, username string) *v1alpha1.Account {
	e.t.Helper()
	code, answer := e.add(provider, server, key, username)
	var made accounts.CreateResponse
	if code != 201 || json.Unmarshal([]byte(answer), &made) != nil {
		e.t.Fatal(code, answer)
	}
	return e.account(made.ID)
}

func (e *gitEnv) account(id string) *v1alpha1.Account {
	e.t.Helper()
	a := &v1alpha1.Account{}
	noErr(e.t, e.client.Get(context.Background(), client.ObjectKey{Namespace: "ns", Name: id}, a))
	return a
}

func (e *gitEnv) secret(a *v1alpha1.Account) map[string][]byte {
	e.t.Helper()
	s := &corev1.Secret{}
	noErr(e.t, e.client.Get(context.Background(), client.ObjectKey{Namespace: "ns", Name: names.AccountSecret(a.Name)}, s))
	return s.Data
}

func TestGitAccountAdded(t *testing.T) {
	e := newGitEnv(t)
	gh := e.added("github", "", "gho_alice1234", "")
	if gh.Spec.Provider != "github" || gh.Spec.Label != "octo" || gh.Spec.Server != "https://github.com" ||
		gh.Spec.Commit.Email != "7+octo@users.noreply.github.com" || gh.Spec.Commit.Name != `The "Octo"` || gh.Spec.Models != nil ||
		string(e.secret(gh)["key"]) != "gho_alice1234" || gh.Annotations[v1alpha1.AnnotationSignedIn] != "" {
		t.Errorf("%+v %+v", gh.Spec, gh.Spec.Commit)
	}
	// Recognised by its version, also where it says it only to who is signed in. The address
	// for commits is the one the server shows anybody: never the hidden one.
	e.servers.private = true
	fj := e.added("git", "https://git.example.org/", "token-ann-made-up", "")
	if fj.Spec.Provider != "forgejo" || fj.Spec.Label != "ann" || fj.Spec.Server != "https://git.example.org" ||
		*fj.Spec.Commit != (v1alpha1.CommitIdentity{Name: "ann", Email: "ann@noreply.example.org"}) {
		t.Errorf("%+v %+v", fj.Spec, fj.Spec.Commit)
	}
	other := e.added("git", "plain.example.org", "token-plain-made-up", "carl")
	if other.Spec.Provider != "git" || other.Spec.Label != "carl" || other.Spec.Commit != nil || string(e.secret(other)["username"]) != "carl" {
		t.Errorf("%+v", other.Spec)
	}
}

func TestGitAccountRefused(t *testing.T) {
	e := newGitEnv(t)
	e.added("git", "git.example.org", "token-ann-made-up", "")
	for _, c := range []struct {
		provider, server, key, username string
		status                          int
		want                            []string
	}{
		{"github", "", "gho_wrong1234", "", 400, []string{"github.com refused this token", `"field":"key"`}},
		{"github", "", "sk-made-up-key", "", 400, []string{"not a GitHub token"}},
		{"github", "", "ghp_norepo1234", "", 400, []string{`scope \"repo\"`}},
		{"github", "https://example.org", "gho_alice1234", "", 400, []string{"github.com"}},
		{"git", "git.example.org", "token-wrong-made-up", "", 400, []string{"git.example.org refused this token"}},
		{"git", "git.example.org", "token-nouser-made-up", "", 400, []string{"user: Read"}},
		{"git", "git.example.org", "token-norepo-made-up", "", 400, []string{"repository: Read and write"}},
		{"git", "git.example.org", "token-ann-made-up", "", 409, []string{"you have this account already"}},
		{"git", "plain.example.org", "token-plain-made-up", "", 400, []string{"also needs your user name", `"field":"username"`}},
		{"git", "plain.example.org", "token-plain-made-up", "a:b", 400, []string{"not a user name"}},
		{"git", "inside.example.org", "token-plain-made-up", "carl", 400, []string{"leads to a private address", "accounts.gitServers"}},
		{"git", "http://git.example.org", "token-ann-made-up", "", 400, []string{"https://", `"field":"server"`}},
		{"git", "git.example.org/ann/repo", "token-ann-made-up", "", 400, []string{"without a path"}},
		{"git", "10.0.0.1", "token-ann-made-up", "", 400, []string{"not its IP address"}},
		{"git", "git.example.org:3000", "token-ann-made-up", "", 400, []string{"only port 443"}},
		{"git", "kaw.example.org", "token-ann-made-up", "", 400, []string{"this platform itself"}},
		{"git", "forgejo.default.svc", "token-ann-made-up", "", 400, []string{"private network"}},
		{"git", "git.example.org", "short", "", 400, []string{"not an access token"}},
	} {
		code, answer := e.add(c.provider, c.server, c.key, c.username)
		for _, want := range c.want {
			if code != c.status || !strings.Contains(answer, want) {
				t.Errorf("%s %s %s: %d %s, want %d %q", c.provider, c.server, c.key, code, answer, c.status, want)
			}
		}
	}
	var list v1alpha1.AccountList
	noErr(t, e.client.List(context.Background(), &list))
	if len(list.Items) != 1 {
		t.Error("accounts:", len(list.Items))
	}
}

func TestGitTokenReplacedAndRefused(t *testing.T) {
	e := newGitEnv(t)
	gh := e.added("github", "", "gho_alice1234", "")
	replace := func(key string, signedIn bool) (int, string) {
		return e.post(accounts.PathKey, accounts.KeyRequest{User: names.User("alice"), Account: gh.Name, Key: key, SignedIn: signedIn})
	}
	// The account in the sandboxes must not change unseen.
	if code, answer := replace("gho_other1234", true); code != 409 || !strings.Contains(answer, "this is other, not octo") {
		t.Error(code, answer)
	}
	search := func() accounts.GitSearchResponse {
		t.Helper()
		code, answer := e.post(accounts.PathGitSearch, accounts.GitSearchRequest{User: names.User("alice")})
		var out accounts.GitSearchResponse
		if code != 200 || json.Unmarshal([]byte(answer), &out) != nil {
			t.Fatal(code, answer)
		}
		return out
	}
	e.servers.refused = "gho_alice1234"
	got := search()
	if len(got.Problems) != 1 || got.Problems[0] != (accounts.SearchProblem{Account: gh.Name, Code: "conflict", Text: "github.com no longer accepts the token of octo"}) {
		t.Errorf("%+v", got.Problems)
	}
	refused := func() bool {
		return meta.IsStatusConditionTrue(e.account(gh.Name).Status.Conditions, v1alpha1.ConditionTokenRefused)
	}
	if !refused() {
		t.Error("not marked")
	}
	e.servers.refused = ""
	if code, answer := replace("gho_alice1234", true); code != 200 {
		t.Fatal(code, answer)
	}
	if refused() || e.account(gh.Name).Annotations[v1alpha1.AnnotationSignedIn] != "true" {
		t.Error("still marked, or not signed in")
	}
}

func TestGitSearch(t *testing.T) {
	e := newGitEnv(t)
	gh := e.added("github", "", "gho_alice1234", "")
	fj := e.added("git", "git.example.org", "token-ann-made-up", "")
	e.added("git", "plain.example.org", "token-plain-made-up", "carl")
	search := func(query string) (names []string, got accounts.GitSearchResponse) {
		t.Helper()
		code, answer := e.post(accounts.PathGitSearch, accounts.GitSearchRequest{User: "user-nobody", Query: query})
		if code != 404 {
			t.Error("for nobody:", code, answer)
		}
		code, answer = e.post(accounts.PathGitSearch, accounts.GitSearchRequest{User: e.account(gh.Name).Spec.User, Query: query})
		if code != 200 || json.Unmarshal([]byte(answer), &got) != nil {
			t.Fatal(code, answer)
		}
		for _, r := range got.Repositories {
			names = append(names, r.NameWithOwner)
		}
		return names, got
	}
	// Private ones first, then by date.
	if list, got := search(""); !slices.Equal(list, []string{"ann/priv", "octo/two", "octo/one", "ann/old"}) || len(got.Problems) != 0 {
		t.Error(list, got.Problems)
	}
	list, got := search("p")
	if !slices.Equal(list, []string{"ann/priv", "bob/pub", "x/found"}) {
		t.Error(list)
	}
	first := got.Repositories[0]
	if first.Account != fj.Name || first.CloneURL != "https://git.example.org/ann/priv.git" || first.Visibility != "private" || !first.CanPush {
		t.Errorf("%+v", first)
	}
	// One that fails doesn't hide the other, and no server's words are passed on.
	for query, want := range map[string]accounts.SearchProblem{
		"slow": {Account: gh.Name, Code: "limited", Text: "GitHub asks to wait a moment"},
		"odd":  {Account: gh.Name, Code: "invalid", Text: "GitHub doesn't understand this search"},
	} {
		list, got := search(query)
		if !slices.Equal(list, []string{"ann/priv", "bob/pub"}) || len(got.Problems) != 1 || got.Problems[0] != want {
			t.Error(query, list, got.Problems)
		}
	}
}

// Git accounts are ready at once, also with LiteLLM down, which they never reach.
func TestGitAccountReconciled(t *testing.T) {
	e := newGitEnv(t)
	acc := e.added("github", "", "gho_alice1234", "")
	r := &AccountReconciler{applier: e.in.applier, Namespace: "ns"} // no LiteLLM at all
	_, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "ns", Name: acc.Name}})
	noErr(t, err)
	if got := e.account(acc.Name).Status.Phase; got != v1alpha1.AccountReady {
		t.Error(got)
	}
}

// What doesn't hold is left out, and doesn't stop the sandbox.
func TestGitAccountsOfASandbox(t *testing.T) {
	e := newGitEnv(t)
	gh := e.added("github", "", "gho_alice1234", "")
	fj := e.added("git", "git.example.org", "token-ann-made-up", "")
	second := e.added("git", "git.example.org", "token-bob-made-up", "")
	lost := e.added("git", "plain.example.org", "token-plain-made-up", "carl")
	noErr(t, e.client.Delete(context.Background(), &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: names.AccountSecret(lost.Name)}}))
	cfg := *e.in.Config
	cfg.Accounts = &config.Accounts{}
	r := &Reconciler{applier: e.in.applier, Config: &cfg}
	of := func(owner string, ids ...string) (got []string) {
		ws := &v1alpha1.Workspace{ObjectMeta: metav1.ObjectMeta{Namespace: "ns"}, Spec: v1alpha1.WorkspaceSpec{Owner: owner, GitAccounts: ids}}
		accs, err := r.gitAccounts(context.Background(), ws)
		noErr(t, err)
		for _, a := range accs {
			got = append(got, a.Name)
		}
		return got
	}
	if got := of("alice", "a000000000000", gh.Name, fj.Name, second.Name, lost.Name); !slices.Equal(got, []string{gh.Name, fj.Name}) {
		t.Error(got)
	}
	if got := of("mallory", gh.Name, fj.Name); got != nil {
		t.Error("another user's", got)
	}
}
