// SPDX-License-Identifier: Apache-2.0

package gateway

// Git accounts (ADR 0035): adding and listing them, choosing them for a sandbox and searching
// their repositories. The controller talks to the servers; the gateway reads no Secret.

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/config"
)

const (
	maxGitAccounts = 8 // as in the CRD
	maxQuery       = 256
	// GitHub allows 30 searches a minute, and each takes two.
	searchesPerWindow = 15
)

// GitAccount is the wire format of docs/user-api.md. It never holds a token.
type GitAccount struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Server string `json:"server"`
	Login  string `json:"login"`
	// Pasted: the token was pasted, not got by signing in.
	Pasted bool `json:"pasted"`
	// SignInNeeded: the server refused the token when it was last used here.
	SignInNeeded bool      `json:"signInNeeded"`
	CreatedAt    time.Time `json:"createdAt"`
}

type gitAccountsView struct {
	// SignIn says whether GitHub can be signed in to.
	SignIn   bool         `json:"signIn"`
	Accounts []GitAccount `json:"accounts"`
}

func gitAccountView(a *v1alpha1.Account) GitAccount {
	return GitAccount{
		ID: a.Name, Kind: a.Spec.Provider, Server: a.Spec.Server, Login: a.Spec.Label,
		Pasted:       a.Annotations[v1alpha1.AnnotationSignedIn] != "true",
		SignInNeeded: meta.IsStatusConditionTrue(a.Status.Conditions, v1alpha1.ConditionTokenRefused),
		CreatedAt:    a.CreationTimestamp.UTC(),
	}
}

func (h *Handler) addGitAccount(r *http.Request, u *v1alpha1.User, req newAccountRequest) (int, any, error) {
	if req.Label != "" || req.Models != nil || req.Harnesses != nil {
		return 0, nil, invalid("a Git account has no name, models or agents")
	}
	if req.Provider == accounts.PlainGit && req.Server == "" {
		return 0, nil, fieldError{invalid("enter the server's address"), "server"}
	}
	var made accounts.CreateResponse
	err := h.intake(r.Context(), accounts.PathCreate, accounts.CreateRequest{
		User: u.Name, Provider: req.Provider, Key: req.Key, Server: req.Server, Username: req.Username,
	}, &made)
	if err != nil {
		return 0, nil, err
	}
	acc, err := h.ownAccount(r.Context(), u, made.ID)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusCreated, gitAccountView(acc), nil
}

// searchRepositories has the controller ask all of the user's accounts.
func (h *Handler) searchRepositories(r *http.Request, u *v1alpha1.User) (int, any, error) {
	query := r.URL.Query().Get("query")
	if len(query) > maxQuery {
		return 0, nil, invalid("a search is at most 256 characters")
	}
	if !h.may("search", u.Name, searchesPerWindow, time.Now()) {
		return 0, nil, apiError{http.StatusTooManyRequests, codeForbidden, "too many searches: wait a moment"}
	}
	var out accounts.GitSearchResponse
	if err := h.intake(r.Context(), accounts.PathGitSearch, accounts.GitSearchRequest{User: u.Name, Query: query}, &out); err != nil {
		return 0, nil, err
	}
	return http.StatusOK, out, nil
}

// chosenAccounts checks the Git accounts asked for a sandbox with these grants: the user's own,
// one per server, and no grant that brings a GitHub token beside a GitHub account.
func (h *Handler) chosenAccounts(ctx context.Context, u *v1alpha1.User, grants []config.Grant, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return []string{}, nil
	}
	if h.o.Config.Accounts == nil {
		return nil, invalid("accounts are not enabled here")
	}
	if len(ids) > maxGitAccounts {
		return nil, invalid("a sandbox can use at most 8 Git accounts")
	}
	out := slices.Clone(ids)
	slices.Sort(out)
	out = slices.Compact(out)
	servers := map[string]bool{}
	for _, id := range out {
		acc, err := h.ownAccount(ctx, u, id)
		if err != nil {
			return nil, err
		}
		if !accounts.IsGit(acc.Spec.Provider) || !acc.DeletionTimestamp.IsZero() {
			return nil, errNoAccount
		}
		if servers[acc.Spec.Server] {
			return nil, apiError{http.StatusConflict, codeConflict, "a sandbox has one account per server: " +
				strings.TrimPrefix(acc.Spec.Server, "https://") + " is there twice"}
		}
		servers[acc.Spec.Server] = true
		if acc.Spec.Provider == accounts.GitHub {
			if g, ok := config.GitHubTokenGrant(grants); ok {
				return nil, invalid(`the access "` + g.Name + `" already brings a GitHub token`)
			}
		}
	}
	return out, nil
}

// presentAccounts leaves out of the views the accounts that are gone or going.
func (h *Handler) presentAccounts(ctx context.Context, views ...*Workspace) error {
	if !slices.ContainsFunc(views, func(v *Workspace) bool { return len(v.GitAccounts) > 0 }) {
		return nil
	}
	var list v1alpha1.AccountList
	if err := h.o.Client.List(ctx, &list, client.InNamespace(h.o.Namespace)); err != nil {
		return err
	}
	for _, v := range views {
		v.GitAccounts = slices.DeleteFunc(slices.Clone(v.GitAccounts), func(id string) bool {
			return !slices.ContainsFunc(list.Items, func(a v1alpha1.Account) bool { return a.Name == id && a.DeletionTimestamp.IsZero() })
		})
	}
	return nil
}

func gitAccountsOf(u *v1alpha1.User, list []v1alpha1.Account) []GitAccount {
	out := []GitAccount{}
	for _, a := range list {
		if owns(u, &a) && a.DeletionTimestamp.IsZero() && accounts.IsGit(a.Spec.Provider) {
			out = append(out, gitAccountView(&a))
		}
	}
	slices.SortStableFunc(out, func(a, b GitAccount) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	return out
}
