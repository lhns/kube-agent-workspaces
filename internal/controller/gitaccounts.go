// SPDX-License-Identifier: Apache-2.0

package controller

// Git accounts (ADR 0035): the intake checks a token with its server before storing it, and the
// controller says which accounts a sandbox uses. Every request to a server goes through
// guard.Client, like the look at a typed address, and never follows a redirect elsewhere.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/guard"
)

const gitHubAPI = "https://api.github.com"

// gitServerOf is the server of a Git account, with the administrator's entry if it has one.
func gitServerOf(c *config.Config, a *v1alpha1.Account) (name string, server config.GitServer, err error) {
	host, ok := strings.CutPrefix(a.Spec.Server, "https://")
	if !ok {
		return "", server, errors.New("its server is not an https address")
	}
	if name, err = c.GitServerName(host); err != nil {
		return "", server, err
	}
	if name != host || (a.Spec.Provider == accounts.GitHub) != (name == "github.com") {
		return "", server, errors.New("its server is not the one of its kind")
	}
	if g, listed := c.Listed(name); listed {
		return name, g, nil
	}
	return name, config.GitServer{URL: a.Spec.Server}, nil
}

// checkGitAccount validates a Git account as stored: what the intake checked is checked again.
func checkGitAccount(c *config.Config, a *v1alpha1.Account) error {
	_, _, err := gitServerOf(c, a)
	if i := a.Spec.Commit; i != nil && strings.ContainsFunc(i.Name+i.Email, unicode.IsControl) {
		return errors.Join(err, errors.New("its name for commits has control characters"))
	}
	return errors.Join(err, accounts.CheckLabel(a.Spec.Label))
}

// gitAccounts are those chosen for a workspace that can be used, at most one per server. What
// doesn't hold (any more) is left out silently: it must not stop a sandbox.
func (r *Reconciler) gitAccounts(ctx context.Context, ws *v1alpha1.Workspace) ([]v1alpha1.Account, error) {
	if r.Config.Accounts == nil || len(ws.Spec.GitAccounts) == 0 {
		return nil, nil
	}
	user, err := r.owner(ctx, ws)
	if user == nil || err != nil {
		return nil, err
	}
	var out []v1alpha1.Account
	seen := map[string]bool{}
	for _, id := range ws.Spec.GitAccounts {
		acc := v1alpha1.Account{}
		err := r.Get(ctx, client.ObjectKey{Namespace: ws.Namespace, Name: id}, &acc)
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !accounts.IsGit(acc.Spec.Provider) || !usersAccount(&acc, user) || !acc.DeletionTimestamp.IsZero() || seen[acc.Spec.Server] {
			continue
		}
		if checkGitAccount(r.Config, &acc) != nil {
			continue
		}
		secret, err := r.accountSecret(ctx, &acc)
		var b blocked
		if errors.As(err, &b) || err == nil && (secret == nil || acc.Spec.Provider == accounts.PlainGit && len(secret.Data[accountUsernameKey]) == 0) {
			continue
		}
		if err != nil {
			return nil, err
		}
		seen[acc.Spec.Server] = true
		out = append(out, acc)
	}
	return out, nil
}

// identity is what a server says of a token.
type identity struct {
	kind, login string
	commit      *v1alpha1.CommitIdentity
}

func wrongKey(message string) refusal {
	return refusal{status: http.StatusBadRequest, code: "invalid", message: message, field: "key"}
}

func unreachable(host string) refusal {
	return refusal{status: http.StatusServiceUnavailable, code: "unavailable", message: host + " can't be reached"}
}

const privateAddress = " leads to a private address here, and sandboxes may not connect to those. " +
	"If this is your own server, the administrator can allow it: accounts.gitServers in the chart."

// gitHTTP is the one client for a server a user typed: a listed server's addresses are allowed
// for its own name only.
func (in *Intake) gitHTTP(g config.GitServer) *http.Client {
	if in.gitClient != nil {
		return in.gitClient(g)
	}
	return guard.Client(trust(g.CA), g.AddrPorts()...)
}

// gitGet asks a server and decodes a 200's JSON into out. token is left out if empty.
func gitGet(ctx context.Context, c *http.Client, address, scheme, token string, out any) (int, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", "kube-agent-workspaces")
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", scheme+" "+token)
	}
	res, err := c.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusOK && out != nil {
		if err := json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(out); err != nil {
			return 0, res.Header, err
		}
	}
	return res.StatusCode, res.Header, nil
}

// failed is what a request that got no answer says, without the error's own words.
func failedAt(host string, err error) refusal {
	if errors.Is(err, guard.ErrPrivate) {
		return wrongKey(host + privateAddress)
	}
	return unreachable(host)
}

// identify checks a token with its server and returns who it is. name is the server as
// Workspaces name it; kind is github or git, which may turn out to be forgejo.
func (in *Intake) identify(ctx context.Context, kind, name string, server config.GitServer, token, username string) (identity, error) {
	c := in.gitHTTP(server)
	host, _ := config.HostPort(name)
	if kind == accounts.GitHub {
		return in.identifyGitHub(ctx, c, token)
	}
	base := "https://" + name
	if !in.isForgejo(ctx, c, base, token) {
		if kind == accounts.Forgejo {
			return identity{}, unreachable(host)
		}
		// It has to answer, though.
		if _, _, err := gitGet(ctx, c, base+"/", "", "", nil); err != nil {
			return identity{}, failedAt(host, err)
		}
		if username == "" {
			return identity{}, refusal{status: http.StatusBadRequest, code: "invalid", field: "username",
				message: "this server also needs your user name"}
		}
		if err := accounts.CheckGitUsername(username); err != nil {
			return identity{}, refusal{status: http.StatusBadRequest, code: "invalid", field: "username", message: err.Error()}
		}
		return identity{kind: accounts.PlainGit, login: username}, nil
	}

	missing := wrongKey(`this token needs the permissions "user: Read" and "repository: Read and write"`)
	var me struct {
		Login    string `json:"login"`
		FullName string `json:"full_name"`
	}
	status, _, err := gitGet(ctx, c, base+"/api/v1/user", "token", token, &me)
	switch {
	case err != nil:
		return identity{}, failedAt(host, err)
	case status == http.StatusUnauthorized:
		return identity{}, wrongKey(host + " refused this token")
	case status == http.StatusForbidden:
		return identity{}, missing
	case status != http.StatusOK || me.Login == "":
		return identity{}, unreachable(host)
	}
	status, _, err = gitGet(ctx, c, base+"/api/v1/repos/search?limit=1", "token", token, nil)
	switch {
	case err != nil:
		return identity{}, failedAt(host, err)
	case status == http.StatusForbidden:
		return identity{}, missing
	case status != http.StatusOK:
		return identity{}, unreachable(host)
	}
	// Without the token: with it the server gives the address even of one who hides it.
	var public struct {
		Email string `json:"email"`
	}
	if status, _, err = gitGet(ctx, c, base+"/api/v1/users/"+url.PathEscape(me.Login), "", "", &public); err != nil || status != http.StatusOK {
		public.Email = ""
	}
	if public.Email == "" {
		public.Email = me.Login + "@noreply." + host
	}
	return identity{kind: accounts.Forgejo, login: me.Login, commit: commitAs(me.FullName, me.Login, public.Email)}, nil
}

// isForgejo asks for the version, which Forgejo and Gitea give; one that lets nobody look
// without signing in is asked again with the token.
func (in *Intake) isForgejo(ctx context.Context, c *http.Client, base, token string) bool {
	for _, t := range []string{"", token} {
		var v struct {
			Version string `json:"version"`
		}
		status, _, err := gitGet(ctx, c, base+"/api/v1/version", "token", t, &v)
		if err != nil {
			return false
		}
		if status == http.StatusOK {
			return v.Version != ""
		}
		if status != http.StatusUnauthorized && status != http.StatusForbidden {
			return false
		}
	}
	return false
}

func (in *Intake) identifyGitHub(ctx context.Context, c *http.Client, token string) (identity, error) {
	var me struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Name  string `json:"name"`
	}
	status, header, err := gitGet(ctx, c, gitHubAPI+"/user", "Bearer", token, &me)
	switch {
	case err != nil:
		return identity{}, unreachable("github.com")
	case status == http.StatusUnauthorized:
		return identity{}, wrongKey("github.com refused this token")
	case status != http.StatusOK || me.Login == "":
		return identity{}, unreachable("github.com")
	}
	// Classic tokens say their scopes; fine-grained ones don't.
	if scopes := header.Values("X-OAuth-Scopes"); len(scopes) > 0 && !hasScope(scopes[0], "repo") {
		return identity{}, wrongKey(`this token can't reach private repositories: it needs the scope "repo"`)
	}
	email := strconv.FormatInt(me.ID, 10) + "+" + me.Login + "@users.noreply.github.com"
	return identity{kind: accounts.GitHub, login: me.Login, commit: commitAs(me.Name, me.Login, email)}, nil
}

func hasScope(list, scope string) bool {
	for _, s := range strings.Split(list, ",") {
		if strings.TrimSpace(s) == scope {
			return true
		}
	}
	return false
}

// commitAs is the name for commits: the server's, else the login, within what an Account holds.
func commitAs(name, login, email string) *v1alpha1.CommitIdentity {
	clean := func(s string, most int) string {
		r := []rune(strings.TrimSpace(strings.Map(func(c rune) rune {
			if unicode.IsControl(c) {
				return -1
			}
			return c
		}, s)))
		return string(r[:min(len(r), most)])
	}
	if name = clean(name, 100); name == "" {
		name = login
	}
	return &v1alpha1.CommitIdentity{Name: name, Email: clean(email, 254)}
}

// typedServer reads the address a user typed for a Git account: a host, with or without https://.
func (in *Intake) typedServer(address string) (string, config.GitServer, error) {
	bad := func(message string) (string, config.GitServer, error) {
		return "", config.GitServer{}, refusal{status: http.StatusBadRequest, code: "invalid", message: message, field: "server"}
	}
	host, hadScheme := strings.CutPrefix(strings.TrimSpace(address), "https://")
	if !hadScheme && strings.Contains(host, "://") {
		return bad("use the address that starts with https://")
	}
	host = strings.TrimSuffix(host, "/")
	if strings.Contains(host, "/") {
		return bad("use the server's address alone, without a path")
	}
	name, err := in.Config.GitServerName(host)
	if err != nil {
		return bad(err.Error())
	}
	if g, listed := in.Config.Listed(name); listed {
		return name, g, nil
	}
	return name, config.GitServer{URL: "https://" + name}, nil
}

// createGit adds a Git account, once its server has said who the token is.
func (in *Intake) createGit(ctx context.Context, req accounts.CreateRequest) (int, any, error) {
	if req.Label != "" || req.Models != nil || req.Harnesses != nil {
		return 0, nil, badRequest("a Git account has no name, models or agents")
	}
	kind, address := req.Provider, req.Server
	if kind == accounts.GitHub {
		if address != "" && address != accounts.GitHubServer {
			return 0, nil, badRequest("a GitHub account is on github.com")
		}
		address = accounts.GitHubServer
	}
	name, server, err := in.typedServer(address)
	if err != nil {
		return 0, nil, err
	}
	if name == "github.com" {
		kind = accounts.GitHub
	} else {
		kind = accounts.PlainGit
	}
	if err := accounts.CheckGitToken(kind, req.Key); err != nil {
		return 0, nil, wrongKey(err.Error())
	}
	// Nothing is asked of the server for a user that can't have the account.
	if _, err := in.user(ctx, req.User); err != nil {
		return 0, nil, err
	}
	who, err := in.identify(ctx, kind, name, server, req.Key, req.Username)
	if err != nil {
		return 0, nil, err
	}
	data := map[string][]byte{accountSecretKey: []byte(req.Key)}
	if who.kind == accounts.PlainGit {
		data[accountUsernameKey] = []byte(who.login)
	}
	spec := v1alpha1.AccountSpec{Provider: who.kind, Label: who.login, Server: "https://" + name, Commit: who.commit}
	return in.store(ctx, req.User, spec, req.SignedIn, data)
}

// replaceGitKey stores a new token of a Git account, for the same login only: the account in the
// sandboxes must not change unseen.
func (in *Intake) replaceGitKey(ctx context.Context, acc *v1alpha1.Account, req accounts.KeyRequest) (int, any, error) {
	if err := accounts.CheckGitToken(acc.Spec.Provider, req.Key); err != nil {
		return 0, nil, wrongKey(err.Error())
	}
	name, server, err := gitServerOf(in.Config, acc)
	if err != nil {
		return 0, nil, refusal{status: http.StatusConflict, code: "conflict", message: err.Error()}
	}
	data := map[string][]byte{accountSecretKey: []byte(req.Key)}
	kind := acc.Spec.Provider
	if kind == accounts.PlainGit {
		data[accountUsernameKey] = []byte(acc.Spec.Label)
	}
	who, err := in.identify(ctx, kind, name, server, req.Key, acc.Spec.Label)
	if err != nil {
		return 0, nil, err
	}
	if kind != accounts.PlainGit && who.login != acc.Spec.Label {
		return 0, nil, refusal{status: http.StatusConflict, code: "conflict", message: "this is " + who.login + ", not " + acc.Spec.Label}
	}
	orig := acc.DeepCopy()
	if who.commit != nil {
		acc.Spec.Commit = who.commit
	}
	setSignedIn(acc, req.SignedIn)
	if err := in.Patch(ctx, acc, client.MergeFrom(orig)); err != nil {
		return 0, nil, err
	}
	if err := in.writeSecret(ctx, acc, data); err != nil {
		return 0, nil, err
	}
	return http.StatusOK, struct{}{}, in.tokenRefused(ctx, acc, false)
}

func setSignedIn(acc *v1alpha1.Account, signedIn bool) {
	if acc.Annotations == nil {
		acc.Annotations = map[string]string{}
	}
	if signedIn {
		acc.Annotations[v1alpha1.AnnotationSignedIn] = "true"
	} else {
		delete(acc.Annotations, v1alpha1.AnnotationSignedIn)
	}
}

// tokenRefused records whether the server last refused the token, which the settings show.
func (in *Intake) tokenRefused(ctx context.Context, acc *v1alpha1.Account, refused bool) error {
	if (meta.FindStatusCondition(acc.Status.Conditions, v1alpha1.ConditionTokenRefused) != nil) == refused {
		return nil
	}
	orig := acc.DeepCopy()
	if refused {
		meta.SetStatusCondition(&acc.Status.Conditions, metav1.Condition{
			Type: v1alpha1.ConditionTokenRefused, Status: metav1.ConditionTrue, Reason: "Refused",
			Message: "the server no longer accepts the token", ObservedGeneration: acc.Generation,
		})
	} else {
		meta.RemoveStatusCondition(&acc.Status.Conditions, v1alpha1.ConditionTokenRefused)
	}
	return client.IgnoreNotFound(in.Status().Patch(ctx, acc, client.MergeFrom(orig)))
}
