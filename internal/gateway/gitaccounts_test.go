// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

const (
	gitHubID, forgejoID, secondID = "a00000000001a", "a00000000001b", "a00000000001c"
	theirGitID                    = "a00000000001d"
)

func gitAccount(id, user, provider, server, login string) *v1alpha1.Account {
	a := accountOf(id, user)
	a.Spec = v1alpha1.AccountSpec{User: a.Spec.User, Provider: provider, Label: login, Server: server}
	a.Status = v1alpha1.AccountStatus{Phase: v1alpha1.AccountReady}
	return a
}

func gitAccountsEnv(t *testing.T) (*env, *fakeIntake) {
	t.Helper()
	objs := []client.Object{homeUser("alice", true), homeUser("bob", true),
		gitAccount(gitHubID, "alice", "github", "https://github.com", "octo"),
		gitAccount(forgejoID, "alice", "forgejo", "https://git.example.org", "ann"),
		gitAccount(secondID, "alice", "forgejo", "https://git.example.org", "carl"),
		gitAccount(theirGitID, "bob", "github", "https://github.com", "bob"),
		workspace(names.Object("box", "alice"), "alice"),
	}
	for _, o := range objs {
		if a, ok := o.(*v1alpha1.Account); ok {
			a.OwnerReferences[0].UID = "uid-" + "alice"
			if a.Name == theirGitID {
				a.OwnerReferences[0].UID = "uid-bob"
			}
		}
		if u, ok := o.(*v1alpha1.User); ok {
			u.UID = "uid-" + "alice"
			if u.Spec.Name == "bob" {
				u.UID = "uid-bob"
			}
		}
	}
	f := &fakeIntake{status: 200, answer: "{}"}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	return newEnv(t, func(o *Options) {
		cfg := *o.Config
		cfg.Accounts = &config.Accounts{Intake: server.URL, SignIn: server.URL}
		cfg.Grants = append(cfg.Grants, config.Grant{Name: "gh", Hosts: []string{"api.github.com"}, Env: "GH_TOKEN", Header: "Authorization",
			Secret: &config.SecretRef{Name: "s", Key: "k"}})
		o.Config, o.AccountsToken = &cfg, "the-token"
	}, objs...), f
}

func TestGitAccountsListed(t *testing.T) {
	e, _ := gitAccountsEnv(t)
	rec := e.do("GET", "/.kaw/api/v1/accounts", "")
	// Apart from the model accounts, so that no model picker sees them.
	expect(t, rec, 200, `"accounts":[]`, `"git":{"signIn":true,"accounts":[{"id":"`+gitHubID+`","kind":"github","server":"https://github.com","login":"octo","pasted":true,"signInNeeded":false,`,
		`"signIn":["claude"]`)
	if strings.Contains(rec.Body.String(), theirGitID) {
		t.Error("another user's", rec.Body)
	}
}

func TestGitAccountAdded(t *testing.T) {
	e, f := gitAccountsEnv(t)
	f.status, f.answer = 201, `{"id":"`+forgejoID+`"}`
	// What the page shows right after adding.
	expect(t, e.change("POST", "accounts", `{"provider":"git","server":"git.example.org","key":"token-made-up"}`), 201,
		`"id":"`+forgejoID+`","kind":"forgejo","server":"https://git.example.org","login":"ann"`)
	if want := `{"user":"` + names.User("alice") + `","provider":"git","label":"","key":"token-made-up","models":null,"harnesses":null,"server":"git.example.org"}`; f.bodies[0] != want+"\n" && f.bodies[0] != want {
		t.Error(f.bodies[0])
	}
	// The field that is missing is named, so that the dialog can show it.
	f.status, f.answer = 400, `{"code":"invalid","message":"this server also needs your user name","field":"username"}`
	expect(t, e.change("POST", "accounts", `{"provider":"git","server":"plain.example.org","key":"token-made-up"}`), 400, `"field":"username"`, "needs your user name")
	expect(t, e.change("POST", "accounts", `{"provider":"git","key":"token-made-up"}`), 400, `"field":"server"`)
	expect(t, e.change("POST", "accounts", `{"provider":"github","key":"gho_x","label":"mine"}`), 400)
	expect(t, e.change("PATCH", "accounts/"+gitHubID, `{"label":"x"}`), 400, "nothing to change")
}

func TestGitHubSignInStarts(t *testing.T) {
	e, f := gitAccountsEnv(t)
	f.answer = `{"id":"s1","state":"waiting","link":"https://github.com/login/device","userCode":"ABCD-1234"}`
	// The code gets to the page as it is.
	expect(t, e.change("POST", "accounts/sign-in", `{"provider":"github"}`), 200, `"userCode":"ABCD-1234"`, `"link":"https://github.com/login/device"`)
	expect(t, e.change("POST", "accounts/sign-in", `{"provider":"github","account":"`+gitHubID+`"}`), 200)
	expect(t, e.change("POST", "accounts/sign-in", `{"provider":"github","account":"`+forgejoID+`"}`), 400, "another provider")
	expect(t, e.change("POST", "accounts/sign-in", `{"provider":"github","account":"`+theirGitID+`"}`), 404)
	expect(t, e.change("POST", "accounts/sign-in", `{"provider":"github","label":"x"}`), 400)
	expect(t, e.change("POST", "accounts/sign-in", `{"provider":"forgejo"}`), 400)
	if len(f.bodies) != 2 || !strings.Contains(f.bodies[0], `"provider":"github"`) || strings.Contains(f.bodies[0], "label") {
		t.Error(f.bodies)
	}
}

func TestGitSearchForwarded(t *testing.T) {
	e, f := gitAccountsEnv(t)
	f.answer = `{"repositories":[{"id":"x","account":"` + gitHubID + `","nameWithOwner":"o/r","cloneUrl":"https://github.com/o/r.git"}],"problems":[]}`
	expect(t, e.do("GET", "/.kaw/api/v1/accounts/git/repositories?query=a%20b", ""), 200, `"nameWithOwner":"o/r"`, `"account":"`+gitHubID+`"`, `"problems":[]`)
	if f.paths[0] != accounts.PathGitSearch || !strings.Contains(f.bodies[0], `"query":"a b"`) {
		t.Error(f.paths, f.bodies)
	}
	expect(t, e.do("GET", "/.kaw/api/v1/accounts/git/repositories?query="+strings.Repeat("a", 257), ""), 400)
	for range searchesPerWindow - 1 {
		expect(t, e.do("GET", "/.kaw/api/v1/accounts/git/repositories", ""), 200)
	}
	expect(t, e.do("GET", "/.kaw/api/v1/accounts/git/repositories", ""), 429, "wait a moment")
}

func TestGitAccountsChosen(t *testing.T) {
	e, _ := gitAccountsEnv(t)
	both := `["` + forgejoID + `","` + gitHubID + `"]`
	sorted := `"gitAccounts":["` + gitHubID + `","` + forgejoID + `"]`
	// In the answer to the change and to a creation, as the page reads it there.
	expect(t, e.change("PATCH", "workspaces/box", `{"gitAccounts":`+both+`}`), 200, sorted)
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces", ""), 200, sorted)
	expect(t, e.change("POST", "workspaces", `{"name":"new","gitAccounts":`+both+`}`), 201, sorted)
	expect(t, e.change("PATCH", "workspaces/box", `{"gitAccounts":["`+theirGitID+`"]}`), 404)
	expect(t, e.change("PATCH", "workspaces/box", `{"gitAccounts":["a0000000000ff"]}`), 404)
	expect(t, e.change("PATCH", "workspaces/box", `{"gitAccounts":["`+forgejoID+`","`+secondID+`"]}`), 409, "one account per server", "git.example.org")
	expect(t, e.change("PATCH", "workspaces/box", `{"grants":["gh"]}`), 400, `the access \"gh\" already brings a GitHub token`)
	expect(t, e.change("POST", "workspaces", `{"name":"other","grants":["gh"],"gitAccounts":["`+gitHubID+`"]}`), 400, "already brings")
	expect(t, e.change("POST", "workspaces", `{"name":"other","grants":["gh"],"gitAccounts":["`+forgejoID+`"]}`), 201)
	// None chosen is a list too, and clears.
	expect(t, e.change("PATCH", "workspaces/box", `{"gitAccounts":[]}`), 200, `"gitAccounts":[]`)
	// An account that is gone isn't shown.
	expect(t, e.change("PATCH", "workspaces/box", `{"gitAccounts":`+both+`}`), 200)
	must(t, e.c.Delete(t.Context(), gitAccount(forgejoID, "alice", "forgejo", "", "")))
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/box", ""), 200, `"gitAccounts":["`+gitHubID+`"]`)
}
