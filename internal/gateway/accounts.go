// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/accounts"
)

// +kubebuilder:rbac:groups=workspaces.lhns.github.io,resources=accounts,verbs=get;list;patch;delete

const (
	// A test costs a call and tells whether a key works: a few per minute are plenty.
	testsPerWindow = 5
	testWindow     = time.Minute
)

// Account is the wire format of docs/user-api.md. It never holds a secret.
type Account struct {
	ID        string    `json:"id"`
	Provider  string    `json:"provider"`
	Label     string    `json:"label"`
	Models    []string  `json:"models"`
	Harnesses []string  `json:"harnesses"`
	Billing   string    `json:"billing"`
	Phase     string    `json:"phase"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"createdAt"`
	// Cost since the account was added, as LiteLLM counts it at list prices.
	Cost *AccountCost `json:"cost,omitempty"`
}

// AccountCost is what an account's calls cost, in dollars.
type AccountCost struct {
	Spend string `json:"spend"`
}

type providerView struct {
	ID               string   `json:"id"`
	Label            string   `json:"label"`
	Billing          string   `json:"billing"`
	Models           []string `json:"models"`
	Harnesses        []string `json:"harnesses"`
	DefaultHarnesses []string `json:"defaultHarnesses"`
}

type accountsView struct {
	Enabled   bool           `json:"enabled"`
	Providers []providerView `json:"providers"`
	Accounts  []Account      `json:"accounts"`
	// RestartNeeded names the running sandboxes that get the accounts at their next start.
	RestartNeeded []string `json:"restartNeeded"`
	// SignIn names the providers one can sign in to instead of pasting a key.
	SignIn []string `json:"signIn,omitempty"`
	// Git are the accounts on Git servers, apart from those of models.
	Git *gitAccountsView `json:"git,omitempty"`
}

type newAccountRequest struct {
	Provider  string    `json:"provider"`
	Label     string    `json:"label"`
	Key       string    `json:"key"`
	Models    *[]string `json:"models"`
	Harnesses *[]string `json:"harnesses"`
	// Of a Git account.
	Server   string `json:"server"`
	Username string `json:"username"`
}

type accountPatchRequest struct {
	Label     *string   `json:"label"`
	Models    *[]string `json:"models"`
	Harnesses *[]string `json:"harnesses"`
}

type testRequest struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Key      string `json:"key"`
	Model    string `json:"model"`
}

var testMessages = map[string]string{
	accounts.TestOK:           "The key works.",
	accounts.TestRefused:      "The provider refused this key.",
	accounts.TestUnreachable:  "This server can't be reached.",
	accounts.TestUnknownModel: "This server doesn't know the model.",
	accounts.TestFailed:       "The provider did not answer the test as expected.",
}

var (
	accountID    = regexp.MustCompile(`^a[0-9a-f]{12}$`)
	errNoAccount = apiError{http.StatusNotFound, codeNotFound, "there is no such account"}
)

func accountMethods(rest string) []string {
	id, sub, hasSub := strings.Cut(rest, "/")
	switch {
	case rest == "":
		return []string{http.MethodGet, http.MethodPost}
	case rest == "git/repositories":
		return []string{http.MethodGet}
	case rest == "test", rest == "sign-in", rest == "sign-in/state", rest == "sign-in/code", rest == "sign-in/cancel":
		return []string{http.MethodPost}
	case !hasSub && id != "":
		return []string{http.MethodPatch, http.MethodDelete}
	case sub == "key" && id != "":
		return []string{http.MethodPut}
	}
	return nil
}

// accounts serves what is below "accounts"; rest is the path after it.
func (h *Handler) accounts(r *http.Request, u *v1alpha1.User, rest string) (int, any, error) {
	if h.o.Config.Accounts == nil {
		if rest == "" && r.Method == http.MethodGet {
			return http.StatusOK, accountsView{Providers: []providerView{}, Accounts: []Account{}, RestartNeeded: []string{}}, nil
		}
		return 0, nil, apiError{http.StatusNotFound, codeNotFound, "accounts are not enabled here"}
	}
	switch {
	case rest == "" && r.Method == http.MethodGet:
		return h.listAccounts(r, u)
	case rest == "":
		return h.addAccount(r, u)
	case rest == "test":
		return h.testAccount(r, u)
	case rest == "git/repositories":
		return h.searchRepositories(r, u)
	case rest == "sign-in":
		return h.startSignIn(r, u)
	case strings.HasPrefix(rest, "sign-in/"):
		return h.signInStep(r, u, strings.TrimPrefix(rest, "sign-in/"))
	}
	id, sub, _ := strings.Cut(rest, "/")
	// Ownership before the body: another user's account is a missing one, whatever is asked.
	acc, err := h.ownAccount(r.Context(), u, id)
	if err != nil {
		return 0, nil, err
	}
	switch {
	case sub == "key":
		return h.replaceKey(r, u, acc)
	case r.Method == http.MethodDelete:
		uid := acc.UID
		err := h.o.Client.Delete(r.Context(), acc, client.Preconditions{UID: &uid})
		if apierrors.IsNotFound(err) || apierrors.IsConflict(err) {
			return 0, nil, errNoAccount
		}
		return http.StatusAccepted, map[string]string{}, err
	}
	return h.patchAccount(r, acc)
}

// owns reports whether the account is this user's: by name and by owner reference.
func owns(u *v1alpha1.User, a *v1alpha1.Account) bool {
	ref := metav1.GetControllerOf(a)
	return a.Spec.User == u.Name && ref != nil && ref.Kind == "User" && ref.UID == u.UID
}

func (h *Handler) ownAccount(ctx context.Context, u *v1alpha1.User, id string) (*v1alpha1.Account, error) {
	if !accountID.MatchString(id) {
		return nil, errNoAccount
	}
	acc := &v1alpha1.Account{}
	err := h.o.Client.Get(ctx, client.ObjectKey{Namespace: h.o.Namespace, Name: id}, acc)
	if apierrors.IsNotFound(err) || err == nil && !owns(u, acc) {
		return nil, errNoAccount
	}
	return acc, err
}

func accountView(a *v1alpha1.Account) Account {
	p, _ := accounts.ProviderByID(a.Spec.Provider)
	v := Account{
		ID: a.Name, Provider: a.Spec.Provider, Label: a.Spec.Label, Models: a.Spec.Models, Harnesses: a.Spec.Harnesses,
		Billing: p.Billing, Phase: cmp.Or(a.Status.Phase, v1alpha1.AccountPending), Message: a.Status.Message,
		CreatedAt: a.CreationTimestamp.UTC(),
	}
	if v.Harnesses == nil {
		v.Harnesses = []string{}
	}
	if a.Status.Spend != "" {
		v.Cost = &AccountCost{Spend: a.Status.Spend}
	}
	return v
}

func (h *Handler) listAccounts(r *http.Request, u *v1alpha1.User) (int, any, error) {
	var list v1alpha1.AccountList
	if err := h.o.Client.List(r.Context(), &list, client.InNamespace(h.o.Namespace)); err != nil {
		return 0, nil, err
	}
	out := accountsView{Enabled: true, Providers: []providerView{}, Accounts: []Account{}, RestartNeeded: []string{},
		Git: &gitAccountsView{SignIn: h.o.Config.Accounts.SignIn != "", Accounts: gitAccountsOf(u, list.Items)}}
	if h.o.Config.Accounts.SignIn != "" {
		out.SignIn = slices.DeleteFunc(slices.Clone(accounts.SignInProviders), accounts.IsGit)
	}
	for _, p := range accounts.Providers {
		out.Providers = append(out.Providers, providerView{p.ID, p.Label, p.Billing, p.ModelNames(), p.Harnesses, p.Defaults})
	}
	for _, a := range list.Items {
		if owns(u, &a) && a.DeletionTimestamp.IsZero() && !accounts.IsGit(a.Spec.Provider) {
			out.Accounts = append(out.Accounts, accountView(&a))
		}
	}
	slices.SortStableFunc(out.Accounts, func(a, b Account) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.ID, b.ID))
	})
	mine, err := h.owned(r.Context(), u.Spec.Name)
	if err != nil {
		return 0, nil, err
	}
	for _, ws := range mine {
		if meta.IsStatusConditionFalse(ws.Status.Conditions, v1alpha1.ConditionAccountsApplied) {
			out.RestartNeeded = append(out.RestartNeeded, h.view(&ws).Name)
		}
	}
	slices.Sort(out.RestartNeeded)
	return http.StatusOK, out, nil
}

// decodeSecret is decode for bodies that may hold a secret: its errors are fixed, since the
// parser's quote what they read.
func decodeSecret(r *http.Request, v any) error {
	err := decode(r, v)
	var ae apiError
	if errors.As(err, &ae) && ae.status == http.StatusBadRequest {
		return invalid("bad request body")
	}
	return err
}

func check(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return invalid(err.Error())
		}
	}
	return nil
}

func providerOf(id, key string) (accounts.Provider, error) {
	p, ok := accounts.ProviderByID(id)
	if !ok {
		return p, invalid("unknown provider")
	}
	return p, check(accounts.CheckKey(p, key))
}

func (h *Handler) addAccount(r *http.Request, u *v1alpha1.User) (int, any, error) {
	var req newAccountRequest
	if err := decodeSecret(r, &req); err != nil {
		return 0, nil, err
	}
	if accounts.IsGit(req.Provider) {
		return h.addGitAccount(r, u, req)
	}
	if req.Server != "" || req.Username != "" {
		return 0, nil, invalid("bad request body")
	}
	p, err := providerOf(req.Provider, req.Key)
	if err != nil {
		return 0, nil, err
	}
	create := accounts.CreateRequest{User: u.Name, Provider: p.ID, Label: cmp.Or(req.Label, p.Label), Key: req.Key,
		Models: p.ModelNames(), Harnesses: p.Defaults}
	if req.Models != nil {
		create.Models = *req.Models
	}
	if req.Harnesses != nil {
		create.Harnesses = *req.Harnesses
	}
	if err := check(accounts.CheckLabel(create.Label), accounts.CheckModels(create.Models), accounts.CheckHarnesses(p, create.Harnesses)); err != nil {
		return 0, nil, err
	}
	var made accounts.CreateResponse
	if err := h.intake(r.Context(), accounts.PathCreate, create, &made); err != nil {
		return 0, nil, err
	}
	acc, err := h.ownAccount(r.Context(), u, made.ID)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusCreated, accountView(acc), nil
}

func (h *Handler) replaceKey(r *http.Request, u *v1alpha1.User, acc *v1alpha1.Account) (int, any, error) {
	var req struct {
		Key string `json:"key"`
	}
	if err := decodeSecret(r, &req); err != nil {
		return 0, nil, err
	}
	if !accounts.IsGit(acc.Spec.Provider) {
		if _, err := providerOf(acc.Spec.Provider, req.Key); err != nil {
			return 0, nil, err
		}
	}
	if err := h.intake(r.Context(), accounts.PathKey, accounts.KeyRequest{User: u.Name, Account: acc.Name, Key: req.Key}, &struct{}{}); err != nil {
		return 0, nil, err
	}
	if accounts.IsGit(acc.Spec.Provider) {
		// Read again: it may have been marked as refused.
		cur, err := h.ownAccount(r.Context(), u, acc.Name)
		if err != nil {
			return 0, nil, err
		}
		return http.StatusOK, gitAccountView(cur), nil
	}
	return http.StatusOK, accountView(acc), nil
}

func (h *Handler) patchAccount(r *http.Request, acc *v1alpha1.Account) (int, any, error) {
	var req accountPatchRequest
	if err := decodeSecret(r, &req); err != nil {
		return 0, nil, err
	}
	if accounts.IsGit(acc.Spec.Provider) {
		return 0, nil, invalid("a Git account has nothing to change but its token")
	}
	p, _ := accounts.ProviderByID(acc.Spec.Provider)
	spec := map[string]any{}
	if l := req.Label; l != nil {
		if err := check(accounts.CheckLabel(*l)); err != nil {
			return 0, nil, err
		}
		spec["label"] = *l
	}
	if m := req.Models; m != nil {
		if err := check(accounts.CheckModels(*m)); err != nil {
			return 0, nil, err
		}
		spec["models"] = *m
	}
	if hs := req.Harnesses; hs != nil {
		if err := check(accounts.CheckHarnesses(p, *hs)); err != nil {
			return 0, nil, err
		}
		spec["harnesses"] = *hs
	}
	if len(spec) == 0 {
		return http.StatusOK, accountView(acc), nil
	}
	patch := func() error {
		b, err := json.Marshal(map[string]any{"metadata": map[string]any{"uid": acc.UID}, "spec": spec})
		if err != nil {
			return err
		}
		return h.o.Client.Patch(r.Context(), acc, client.RawPatch(types.MergePatchType, b))
	}
	err := patch()
	if apierrors.IsInvalid(err) && req.Harnesses != nil && accounts.TakesOmp(req.Harnesses) {
		// The answer shows that it isn't offered there.
		spec["harnesses"] = *req.Harnesses
		err = patch()
	}
	if err != nil {
		if apierrors.IsNotFound(err) {
			return 0, nil, errNoAccount
		}
		return 0, nil, err
	}
	return http.StatusOK, accountView(acc), nil
}

// may counts what a user did of one kind in the last minute, and allows at most that many. It is
// per gateway replica.
func (h *Handler) may(what, user string, most int, now time.Time) bool {
	h.recentMu.Lock()
	defer h.recentMu.Unlock()
	if h.recent == nil {
		h.recent = map[string][]time.Time{}
	}
	key := what + "/" + user
	recent := slices.DeleteFunc(h.recent[key], func(t time.Time) bool { return now.Sub(t) >= testWindow })
	if len(recent) >= most {
		h.recent[key] = recent
		return false
	}
	h.recent[key] = append(recent, now)
	return true
}

func (h *Handler) testAccount(r *http.Request, u *v1alpha1.User) (int, any, error) {
	var req testRequest
	if err := decodeSecret(r, &req); err != nil {
		return 0, nil, err
	}
	forward := accounts.TestRequest{User: u.Name, Model: req.Model}
	if req.ID != "" {
		if req.Key != "" || req.Provider != "" {
			return 0, nil, invalid("test an account or a key, not both")
		}
		acc, err := h.ownAccount(r.Context(), u, req.ID)
		if err != nil {
			return 0, nil, err
		}
		forward.Account = acc.Name
	} else {
		if _, err := providerOf(req.Provider, req.Key); err != nil {
			return 0, nil, err
		}
		forward.Provider, forward.Key = req.Provider, req.Key
	}
	if req.Model != "" {
		if err := check(accounts.CheckModel(req.Model)); err != nil {
			return 0, nil, err
		}
	}
	if !h.may("test", u.Name, testsPerWindow, time.Now()) {
		return 0, nil, apiError{http.StatusTooManyRequests, codeForbidden, "too many tests: wait a minute"}
	}
	var out accounts.TestResponse
	if err := h.intake(r.Context(), accounts.PathTest, forward, &out); err != nil {
		return 0, nil, err
	}
	return http.StatusOK, map[string]string{"result": out.Result, "message": testMessages[out.Result]}, nil
}

var intakeClient = &http.Client{
	// In the cluster: never through a proxy from the environment, and no redirect takes the
	// secret elsewhere.
	Transport:     &http.Transport{},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Timeout:       45 * time.Second,
}

// intake sends a request to the controller.
func (h *Handler) intake(ctx context.Context, path string, in, out any) error {
	return h.send(ctx, "the controller's intake", h.o.Config.Accounts.Intake+path, in, out)
}

// send posts to a service of the chart's that takes the accounts' token. Its errors never hold
// the body.
func (h *Handler) send(ctx context.Context, to, url string, in, out any) error {
	unavailable := apiError{http.StatusServiceUnavailable, codeUnavailable, "try again in a moment"}
	body, err := json.Marshal(in)
	if err != nil {
		return unavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return unavailable
	}
	req.Header.Set("Authorization", "Bearer "+h.o.AccountsToken)
	req.Header.Set("Content-Type", "application/json")
	res, err := intakeClient.Do(req)
	if err != nil {
		slog.Error(to+" is not reachable", "path", req.URL.Path)
		return unavailable
	}
	defer res.Body.Close()
	d := json.NewDecoder(io.LimitReader(res.Body, maxBody))
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated {
		var e accounts.Error
		// 401 is a wrong token: the administrator's to fix.
		if res.StatusCode == http.StatusUnauthorized || d.Decode(&e) != nil || e.Message == "" {
			slog.Error(to+" refused", "path", req.URL.Path, "status", res.StatusCode)
			return unavailable
		}
		if e.Field != "" {
			return fieldError{apiError{res.StatusCode, e.Code, e.Message}, e.Field}
		}
		return apiError{res.StatusCode, e.Code, e.Message}
	}
	if d.Decode(out) != nil {
		return unavailable
	}
	return nil
}
