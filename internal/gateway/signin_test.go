// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

const claudeAccount = "a00000000000c"

// signInEnv has a stand-in for the sign-in service, alice's Claude account and others.
func signInEnv(t *testing.T, more ...client.Object) (*env, *fakeIntake) {
	t.Helper()
	f := &fakeIntake{status: 200, answer: `{"id":"s1","state":"starting","token":"not a field"}`}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	alice := homeUser("alice", true)
	alice.UID = "uid-alice"
	claude, other := accountOf(claudeAccount, "alice"), accountOf(mine, "alice")
	claude.Spec.Provider = "claude"
	claude.OwnerReferences[0].UID, other.OwnerReferences[0].UID = alice.UID, alice.UID
	bobs := accountOf(theirs, "bob")
	bobs.Spec.Provider = "claude"
	return newEnv(t, func(o *Options) {
		cfg := *o.Config
		cfg.Accounts = &config.Accounts{Intake: "http://intake.invalid", SignIn: server.URL}
		o.Config, o.AccountsToken = &cfg, "the-token"
	}, append(more, alice, claude, other, bobs)...), f
}

func TestSignIn(t *testing.T) {
	e, f := signInEnv(t)
	expect(t, e.do("GET", "/.kaw/api/v1/accounts", ""), 200, `"signIn":["claude"]`)
	user := names.User("alice")
	for _, c := range []struct{ path, body, to, sent string }{
		{"sign-in", `{"provider":"claude"}`, accounts.PathSignIn, `{"user":"` + user + `","provider":"claude","label":"Claude subscription"}`},
		{"sign-in", `{"provider":"claude","account":"` + claudeAccount + `"}`, accounts.PathSignIn, `{"user":"` + user + `","provider":"claude","account":"` + claudeAccount + `"}`},
		{"sign-in/state", `{"id":"s1"}`, accounts.PathSignInState, `{"user":"` + user + `","id":"s1"}`},
		{"sign-in/code", `{"id":"s1","code":"abc#def"}`, accounts.PathSignInCode, `{"user":"` + user + `","id":"s1","code":"abc#def"}`},
		{"sign-in/cancel", `{"id":"s1"}`, accounts.PathSignInCancel, `{"user":"` + user + `","id":"s1"}`},
	} {
		rec := e.change("POST", "accounts/"+c.path, c.body)
		// Only the state's own fields pass.
		expect(t, rec, 200, `{"id":"s1","state":"starting"}`)
		n := f.sent() - 1
		if f.paths[n] != c.to || f.bodies[n] != c.sent || f.auth != "Bearer the-token" {
			t.Error(c.path, f.paths[n], f.bodies[n])
		}
	}
	f.status, f.answer = 404, `{"code":"not_found","message":"there is no such sign-in"}`
	expect(t, e.change("POST", "accounts/sign-in/state", `{"id":"s2"}`), 404, "no such sign-in")
}

func TestSignInRefused(t *testing.T) {
	e, f := signInEnv(t)
	for _, c := range []struct {
		path, body string
		status     int
	}{
		// The user is the session's, never the body's.
		{"sign-in", `{"provider":"claude","user":"bob"}`, 400},
		{"sign-in/state", `{"id":"s1","user":"bob"}`, 400},
		{"sign-in/cancel", `{"id":"s1","code":"x"}`, 400},
		{"sign-in", `{"provider":"deepseek"}`, 400},
		{"sign-in", `{"provider":"nonsense"}`, 400},
		{"sign-in", `{"provider":"claude","label":" x"}`, 400},
		{"sign-in", `{"provider":"claude","label":"x","account":"` + claudeAccount + `"}`, 400},
		{"sign-in", `{"provider":"claude","account":"` + mine + `"}`, 400},
		{"sign-in", `{"provider":"claude","account":"` + theirs + `"}`, 404},
		{"sign-in", `{"provider":"claude","account":"a0000000000ff"}`, 404},
		{"sign-in/nonsense", `{}`, 404},
	} {
		if rec := e.change("POST", "accounts/"+c.path, c.body); rec.Code != c.status {
			t.Error(c.path, c.body, rec.Code, rec.Body)
		}
	}
	// Like the other changes, it needs the CSRF token.
	expect(t, e.do("POST", "/.kaw/api/v1/accounts/sign-in", `{"provider":"claude"}`), 403)
	if f.sent() != 0 {
		t.Error("the service was asked", f.paths, f.bodies)
	}
}

func TestSignInTooManyAccounts(t *testing.T) {
	var more []client.Object
	for i := range accounts.MaxPerUser - 2 {
		more = append(more, accountOf("a1000000000"+string(rune('0'+i))+"0", "alice"))
	}
	e, f := signInEnv(t, more...)
	expect(t, e.change("POST", "accounts/sign-in", `{"provider":"claude"}`), 403, "as many accounts")
	// A new token for one is no new account.
	expect(t, e.change("POST", "accounts/sign-in", `{"provider":"claude","account":"`+claudeAccount+`"}`), 200)
	if f.sent() != 1 {
		t.Error(f.sent())
	}
}

func TestSignInNotConfigured(t *testing.T) {
	e, f := accountsEnv(t)
	if rec := e.do("GET", "/.kaw/api/v1/accounts", ""); rec.Code != 200 || strings.Contains(rec.Body.String(), `"signIn":[`) {
		t.Error(rec.Body)
	}
	expect(t, e.change("POST", "accounts/sign-in", `{"provider":"claude"}`), 404, "not set up")
	expect(t, e.change("POST", "accounts/sign-in/state", `{"id":"s1"}`), 404, "not set up")
	if f.sent() != 0 {
		t.Error(f.paths)
	}
}
