// SPDX-License-Identifier: Apache-2.0

package gateway

// Git servers that users open by typing their address (ADR 0035). Only this API writes them, on
// the user's own request. The gateway calls no typed address itself.

import (
	"net/http"
	"slices"
	"time"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/config"
)

const (
	maxGitServers = 20 // as in the CRD
	// checksPerWindow is what typing a few addresses takes, not what looking around would.
	checksPerWindow = 30
)

// openServers is the list a sandbox gets for the one asked for. What it holds already stays
// without being looked at again, so that an administrator's change locks nobody in. What profile
// and grants reach anyway is left out: nothing is to be opened for it.
func (h *Handler) openServers(p config.Profile, grants []config.Grant, held, wanted []string) ([]string, error) {
	var out []string
	for _, server := range wanted {
		if !slices.Contains(held, server) {
			name, err := h.o.Config.GitServerName(server)
			if err != nil {
				return nil, invalid(err.Error())
			}
			if _, listed := h.o.Config.Listed(name); !listed && config.AllowsRepository(p, grants, name) {
				continue
			}
			server = name
		}
		out = append(out, server)
	}
	slices.Sort(out)
	out = slices.Compact(out)
	if len(out) > maxGitServers {
		return nil, invalid("a sandbox can have at most 20 Git servers: close one first")
	}
	return out, nil
}

// checkGit has the controller look at a typed repository, for what the page says about it. The
// guards are the proxy's and the controller's own, whatever this says.
func (h *Handler) checkGit(r *http.Request, u *v1alpha1.User) (int, any, error) {
	var req accounts.GitCheckRequest
	// An address may hold a token by mistake: errors must not quote it.
	if err := decodeSecret(r, &req); err != nil {
		return 0, nil, err
	}
	if _, _, err := h.o.Config.GitRepository(req.URL); err != nil {
		return 0, nil, invalid(err.Error())
	}
	// Looking takes the controller's intake, which is there with accounts.
	if h.o.Config.Accounts == nil {
		return 0, nil, apiError{http.StatusNotFound, codeNotFound, "addresses can't be checked here"}
	}
	if !h.may("check", u.Name, checksPerWindow, time.Now()) {
		return 0, nil, apiError{http.StatusTooManyRequests, codeForbidden, "too many checks: wait a minute"}
	}
	var out accounts.GitCheckResponse
	if err := h.intake(r.Context(), accounts.PathGitCheck, req, &out); err != nil {
		return 0, nil, err
	}
	return http.StatusOK, out, nil
}
