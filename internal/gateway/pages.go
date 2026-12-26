// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"html"
	"io"
	"net/http"
	"strings"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
)

const waitingPage = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta http-equiv="refresh" content="3">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Starting</title>
</head>
<body style="font-family: sans-serif; margin: 20% auto; max-width: 30em; text-align: center">
<h1>Starting your home server</h1>
<p>This page reloads by itself. The first start takes a minute or two.</p>
</body>
</html>
`

const badPageBody = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Not shown</title>
</head>
<body style="font-family: sans-serif; margin: 20% auto; max-width: 30em; text-align: center">
<h1>This page cannot be shown safely</h1>
<p>Your home server sent a page for which no content security policy can be made.</p>
</body>
</html>
`

// badPage answers for a page the gateway will not pass on without a policy.
func badPage(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set(cspHeader, policy("", nil, true))
	if !isNavigation(r) {
		writeError(w, http.StatusBadGateway, codeUnavailable, "your home server sent a page that cannot be shown safely")
		return
	}
	h.Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusBadGateway)
	_, _ = io.WriteString(w, badPageBody)
}

// isNavigation reports whether a browser will show the response as a page.
func isNavigation(r *http.Request) bool {
	if r.Method != http.MethodGet || r.Header.Get("Upgrade") != "" {
		return false
	}
	if mode := r.Header.Get("Sec-Fetch-Mode"); mode != "" {
		dest := r.Header.Get("Sec-Fetch-Dest")
		return mode == "navigate" && (dest == "" || dest == "document")
	}
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

// waitsForRoom is what the home server waits for, when the cluster has no room for it: a
// sentence of the controller's (User status).
func waitsForRoom(u *v1alpha1.User) string {
	if u.Status.Phase == v1alpha1.PhaseStarting {
		return u.Status.Message
	}
	return ""
}

// notReady answers for a home server that does not answer. noRoom is why it can't start yet.
func notReady(w http.ResponseWriter, r *http.Request, noRoom string) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if !isNavigation(r) {
		h.Set("Retry-After", "5")
		writeError(w, http.StatusServiceUnavailable, codeUnavailable, "your home server is not ready")
		return
	}
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set(cspHeader, policy("", nil, true))
	page := waitingPage
	if noRoom != "" {
		page = strings.NewReplacer("Starting your home server", "Your home server is waiting for room",
			"The first start takes a minute or two.", html.EscapeString(noRoom)).Replace(page)
	}
	_, _ = io.WriteString(w, page)
}
