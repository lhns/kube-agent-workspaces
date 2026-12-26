// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"cmp"
	"net/http"
	"slices"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/accounts"
)

// Signing in to an account is the sign-in service's work (ADR 0032). The gateway says who asks,
// and refuses before the start what the intake would refuse once the token is made.

var errNoSignIn = apiError{http.StatusNotFound, codeNotFound, "signing in is not set up here"}

// toSignIn sends a request to the service and answers its state, as the typed fields only.
func (h *Handler) toSignIn(r *http.Request, path string, in any) (int, any, error) {
	var state accounts.SignInState
	if err := h.send(r.Context(), "the sign-in service", h.o.Config.Accounts.SignIn+path, in, &state); err != nil {
		return 0, nil, err
	}
	return http.StatusOK, state, nil
}

func (h *Handler) startSignIn(r *http.Request, u *v1alpha1.User) (int, any, error) {
	if h.o.Config.Accounts.SignIn == "" {
		return 0, nil, errNoSignIn
	}
	var req struct {
		Provider string `json:"provider"`
		Label    string `json:"label"`
		Account  string `json:"account"`
	}
	if err := decodeSecret(r, &req); err != nil {
		return 0, nil, err
	}
	if !slices.Contains(accounts.SignInProviders, req.Provider) {
		return 0, nil, invalid("signing in is not possible for this provider")
	}
	// GitHub's accounts are named after their login.
	git := accounts.IsGit(req.Provider)
	if git && req.Label != "" {
		return 0, nil, invalid("a Git account has no name")
	}
	p, _ := accounts.ProviderByID(req.Provider)
	start := accounts.SignInRequest{User: u.Name, Provider: req.Provider}
	if req.Account != "" {
		if req.Label != "" {
			return 0, nil, invalid("sign in to an account or a new one, not both")
		}
		acc, err := h.ownAccount(r.Context(), u, req.Account)
		if err != nil {
			return 0, nil, err
		}
		if acc.Spec.Provider != req.Provider {
			return 0, nil, invalid("this account is of another provider")
		}
		start.Account = acc.Name
	} else {
		if !git {
			start.Label = cmp.Or(req.Label, p.Label)
			if err := check(accounts.CheckLabel(start.Label)); err != nil {
				return 0, nil, err
			}
		}
		// As the intake counts them: also those being deleted.
		var list v1alpha1.AccountList
		if err := h.o.Client.List(r.Context(), &list, client.InNamespace(h.o.Namespace)); err != nil {
			return 0, nil, err
		}
		n := 0
		for _, a := range list.Items {
			if a.Spec.User == u.Name {
				n++
			}
		}
		if n >= accounts.MaxPerUser {
			return 0, nil, apiError{http.StatusForbidden, codeForbidden, "you have as many accounts as one user may have: delete one first"}
		}
	}
	return h.toSignIn(r, accounts.PathSignIn, start)
}

// signInStep serves "state", "code" and "cancel" of a sign-in under way.
func (h *Handler) signInStep(r *http.Request, u *v1alpha1.User, what string) (int, any, error) {
	if h.o.Config.Accounts.SignIn == "" {
		return 0, nil, errNoSignIn
	}
	var req struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	}
	if err := decodeSecret(r, &req); err != nil {
		return 0, nil, err
	}
	ref := accounts.SignInRef{User: u.Name, ID: req.ID}
	if what == "code" {
		return h.toSignIn(r, accounts.PathSignInCode, accounts.SignInCode{User: ref.User, ID: ref.ID, Code: req.Code})
	}
	if req.Code != "" {
		return 0, nil, invalid("bad request body")
	}
	if what == "cancel" {
		return h.toSignIn(r, accounts.PathSignInCancel, ref)
	}
	return h.toSignIn(r, accounts.PathSignInState, ref)
}
