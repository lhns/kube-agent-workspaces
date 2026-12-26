// SPDX-License-Identifier: Apache-2.0

package controller

// Searching the repositories of all of a user's GitHub and Forgejo accounts (ADR 0035). One that
// fails doesn't hide the others, and no server's own words are passed on.

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/accounts"
)

const (
	maxFound = 30
	maxQuery = 256
)

func (in *Intake) searchGit(r *http.Request) (int, any, error) {
	var req accounts.GitSearchRequest
	if err := read(r, &req); err != nil {
		return 0, nil, err
	}
	if len(req.Query) > maxQuery {
		return 0, nil, badRequest("a search is at most 256 characters")
	}
	ctx := r.Context()
	user, err := in.user(ctx, req.User)
	if err != nil {
		return 0, nil, err
	}
	var list v1alpha1.AccountList
	if err := in.APIReader.List(ctx, &list, client.InNamespace(in.Namespace)); err != nil {
		return 0, nil, err
	}
	var mine []v1alpha1.Account
	for _, a := range list.Items {
		if usersAccount(&a, user) && a.DeletionTimestamp.IsZero() && (a.Spec.Provider == accounts.GitHub || a.Spec.Provider == accounts.Forgejo) &&
			checkGitAccount(in.Config, &a) == nil {
			mine = append(mine, a)
		}
	}
	// The older account wins where two find the same repository alike.
	slices.SortFunc(mine, func(x, y v1alpha1.Account) int {
		return cmp.Or(x.CreationTimestamp.Compare(y.CreationTimestamp.Time), cmp.Compare(x.Name, y.Name))
	})
	found := make([][]accounts.Repository, len(mine))
	problems := make([]*accounts.SearchProblem, len(mine))
	var wg sync.WaitGroup
	for i := range mine {
		wg.Go(func() {
			found[i], problems[i] = in.searchAccount(ctx, &mine[i], strings.TrimSpace(req.Query))
		})
	}
	wg.Wait()

	out := accounts.GitSearchResponse{Repositories: []accounts.Repository{}, Problems: []accounts.SearchProblem{}}
	at := map[string]int{}
	for i := range mine {
		if p := problems[i]; p != nil {
			out.Problems = append(out.Problems, *p)
		}
		for _, repo := range found[i] {
			key := strings.ToLower(repo.CloneURL)
			j, twice := at[key]
			if !twice {
				at[key] = len(out.Repositories)
				out.Repositories = append(out.Repositories, repo)
			} else if repo.CanPush && !out.Repositories[j].CanPush {
				out.Repositories[j] = repo
			}
		}
	}
	slices.SortStableFunc(out.Repositories, func(a, b accounts.Repository) int {
		public := func(r accounts.Repository) int {
			if r.Visibility == "public" {
				return 1
			}
			return 0
		}
		return cmp.Or(cmp.Compare(public(a), public(b)), cmp.Compare(b.UpdatedAt, a.UpdatedAt))
	})
	out.Repositories = out.Repositories[:min(len(out.Repositories), maxFound)]
	return http.StatusOK, out, nil
}

// gitRepo is what GitHub and Forgejo say of a repository, as far as they say it alike.
type gitRepo struct {
	ID          int64  `json:"id"`
	FullName    string `json:"full_name"`
	Description string `json:"description"`
	Private     bool   `json:"private"`
	Internal    bool   `json:"internal"`
	Visibility  string `json:"visibility"`
	UpdatedAt   string `json:"updated_at"`
	CloneURL    string `json:"clone_url"`
	Permissions *struct {
		Push bool `json:"push"`
	} `json:"permissions"`
}

func (in *Intake) searchAccount(ctx context.Context, acc *v1alpha1.Account, query string) ([]accounts.Repository, *accounts.SearchProblem) {
	name, server, err := gitServerOf(in.Config, acc)
	problem := func(code, text string) *accounts.SearchProblem {
		return &accounts.SearchProblem{Account: acc.Name, Code: code, Text: text}
	}
	unavailable := problem("unavailable", name+" can't be reached")
	if err != nil {
		return nil, unavailable
	}
	secret, err := in.accountSecret(ctx, acc)
	if err != nil || secret == nil {
		return nil, problem("conflict", "the account "+acc.Spec.Label+" on "+name+" lost its token")
	}
	token, c := string(secret.Data[accountSecretKey]), in.gitHTTP(server)

	github := acc.Spec.Provider == accounts.GitHub
	base, scheme := "https://"+name+"/api/v1", "token"
	var addresses []string
	q := url.Values{"q": {query}}.Encode()
	switch {
	case github:
		base, scheme = gitHubAPI, "Bearer"
		if query == "" {
			addresses = []string{base + "/user/repos?sort=updated&per_page=30"}
		} else {
			// As Paseo asks: the user's private ones would else be lost among everyone's.
			private := url.Values{"q": {query + " is:private"}}.Encode()
			addresses = []string{base + "/search/repositories?per_page=30&" + q, base + "/search/repositories?per_page=30&" + private}
		}
	case query == "":
		addresses = []string{base + "/user/repos?limit=50"}
	default:
		addresses = []string{base + "/repos/search?limit=30&sort=updated&order=desc&" + q}
	}

	var out []accounts.Repository
	for _, address := range addresses {
		var repos []gitRepo
		var wrapped struct {
			Items []gitRepo `json:"items"`
			Data  []gitRepo `json:"data"`
		}
		var into any = &wrapped
		if query == "" {
			into = &repos
		}
		status, header, err := gitGet(ctx, c, address, scheme, token, into)
		switch {
		case err != nil:
			return nil, unavailable
		case status == http.StatusUnauthorized:
			if err := in.tokenRefused(ctx, acc, true); err != nil {
				return nil, unavailable
			}
			return nil, problem("conflict", name+" no longer accepts the token of "+acc.Spec.Label)
		case github && (status == http.StatusForbidden || status == http.StatusTooManyRequests) &&
			(header.Get("X-RateLimit-Remaining") == "0" || header.Get("Retry-After") != ""):
			return nil, problem("limited", "GitHub asks to wait a moment")
		case github && status == http.StatusUnprocessableEntity:
			return nil, problem("invalid", "GitHub doesn't understand this search")
		case !github && status == http.StatusForbidden:
			return nil, problem("forbidden", "the token of "+acc.Spec.Label+" may not read repositories")
		case status != http.StatusOK:
			return nil, unavailable
		}
		repos = append(append(repos, wrapped.Items...), wrapped.Data...)
		if query == "" && !github {
			slices.SortFunc(repos, func(a, b gitRepo) int { return cmp.Compare(b.UpdatedAt, a.UpdatedAt) })
			repos = repos[:min(len(repos), maxFound)]
		}
		for _, repo := range repos {
			// The address goes into a sandbox: only one on this server is taken.
			if !strings.HasPrefix(strings.ToLower(repo.CloneURL), "https://"+name+"/") {
				continue
			}
			visibility := repo.Visibility
			switch {
			case visibility != "":
			case repo.Private:
				visibility = "private"
			case repo.Internal:
				visibility = "internal"
			default:
				visibility = "public"
			}
			canPush := repo.Permissions != nil && repo.Permissions.Push
			if repo.Permissions == nil {
				owner, _, _ := strings.Cut(repo.FullName, "/")
				canPush = strings.EqualFold(owner, acc.Spec.Label)
			}
			out = append(out, accounts.Repository{
				ID: acc.Name + "-" + strconv.FormatInt(repo.ID, 10), Account: acc.Name, NameWithOwner: repo.FullName,
				Description: repo.Description, Visibility: visibility, UpdatedAt: repo.UpdatedAt, CloneURL: repo.CloneURL, CanPush: canPush,
			})
		}
	}
	if err := in.tokenRefused(ctx, acc, false); err != nil {
		return nil, unavailable
	}
	return out, nil
}
