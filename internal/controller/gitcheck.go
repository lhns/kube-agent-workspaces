// SPDX-License-Identifier: Apache-2.0

package controller

// Looking at a typed repository address. The controller's network isn't limited by the chart, so
// guard.Client is the only guard here: nothing in the controller may call a typed address in
// another way.

import (
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/guard"
)

func (in *Intake) checkGit(r *http.Request) (int, any, error) {
	var req accounts.GitCheckRequest
	if err := read(r, &req); err != nil {
		return 0, nil, err
	}
	// Again, as the gateway did: the intake's rules are its own.
	u, server, err := in.Config.GitRepository(req.URL)
	if err != nil {
		return 0, nil, badRequest(err.Error())
	}
	// A listed server's addresses are allowed for its own name only.
	g, _ := in.Config.Listed(server)
	host, _ := config.HostPort(server)
	out := accounts.GitCheckResponse{Host: host}
	out.State, out.To = lookAt(r.Context(), guard.Client(trust(g.CA), g.AddrPorts()...), u)
	return http.StatusOK, out, nil
}

// trust is the system's CAs and a listed server's own; nil without one.
func trust(ca string) *x509.CertPool {
	if strings.TrimSpace(ca) == "" {
		return nil
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		roots = x509.NewCertPool()
	}
	roots.AppendCertsFromPEM([]byte(ca))
	return roots
}

// lookAt asks for what a clone without a login asks for first. The answer's body isn't read.
func lookAt(ctx context.Context, client *http.Client, repository *url.URL) (state, to string) {
	refs := repository.JoinPath("info", "refs")
	refs.RawQuery = "service=git-upload-pack"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, refs.String(), nil)
	if err != nil {
		return accounts.GitUnreachable, ""
	}
	req.Header.Set("User-Agent", "git/kube-agent-workspaces")
	res, err := client.Do(req)
	if errors.Is(err, guard.ErrPrivate) {
		return accounts.GitPrivate, ""
	}
	if err != nil {
		return accounts.GitUnreachable, ""
	}
	_ = res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
		if res.Header.Get("Content-Type") == "application/x-git-upload-pack-advertisement" {
			return accounts.GitOpen, ""
		}
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return accounts.GitLogin, ""
	}
	// The client followed what stayed on the server. A name is all that is passed on.
	if loc, err := res.Location(); err == nil && loc.Scheme == "https" && !strings.EqualFold(loc.Host, repository.Host) {
		if name := strings.ToLower(loc.Hostname()); config.IsServerName(name) {
			return accounts.GitMoved, name
		}
	}
	return accounts.GitUnreachable, ""
}
