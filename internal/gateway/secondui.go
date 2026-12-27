// SPDX-License-Identifier: Apache-2.0

// The second interface (ADR 0040): a host for its web app and one for the sandboxes behind it.
// Whatever answers in a sandbox is taken as hostile, as agents run as the same user as the
// server there: only listed paths and headers pass, both ways, under a policy of our own.

package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/render"
)

// noSecondUI is why a sandbox has no second interface.
const noSecondUI = "its profile has no image for this interface"

const (
	// boxCredential signs the gateway in at a sandbox. It is no secret: only the gateway
	// reaches the port, by the network.
	boxCredential = "kaw-gateway"
	// boxScopes leave out what would give the browser the server's own sign-in and sharing pages.
	boxScopes = "orchestration:read orchestration:operate settings:write preview:operate diagnostics:read " +
		"terminal:read terminal:operate source-control:write filesystem:read filesystem:write"

	boxAskTimeout = 5 * time.Second
	boxMaxAnswer  = 64 << 10
	boxMaxHeader  = 32 << 10
	boxAtOnce     = 64

	boxPolicy = "default-src 'none'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; " +
		"media-src data: blob:; form-action 'none'; base-uri 'none'; sandbox; frame-ancestors "
)

var (
	// boxToken is what a session token may look like: it goes into a header.
	boxToken = regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)
	// boxPaths are all a browser may ask of a sandbox.
	boxPaths = regexp.MustCompile(`^/(\.well-known/t3/environment|ws|api/auth/session|api/auth/websocket-ticket(/[a-z]+)?|` +
		`api/assets/.+|api/attachments/.+|api/projects(/mutate)?|api/orchestration/.+|api/pull-requests/diff)$`)

	// What of a request goes on, and what of an answer comes back.
	boxAsks = []string{"Accept", "Accept-Language", "Content-Type", "Range", "If-None-Match", "If-Modified-Since",
		"User-Agent", "X-T3-Orchestration-Protocol", "Sec-Websocket-Key", "Sec-Websocket-Version",
		"Sec-Websocket-Extensions", "Sec-Websocket-Protocol"}
	boxAnswers = []string{"Content-Type", "Content-Length", "Content-Encoding", "Etag", "Last-Modified",
		"Accept-Ranges", "Content-Range", "Content-Disposition"}
	boxUpgrade = []string{"Connection", "Upgrade", "Sec-Websocket-Accept", "Sec-Websocket-Extensions", "Sec-Websocket-Protocol"}
)

type secondUI struct {
	h          *Handler
	config     config.SecondUI
	web        *url.URL
	box        func(*v1alpha1.Workspace) *url.URL
	app, boxes *httputil.ReverseProxy
	client     *http.Client

	mu sync.Mutex
	// sandboxes are by UID: a name may come to another sandbox.
	sandboxes map[types.UID]*sandbox
}

// sandbox is what the gateway holds of one: its session, and how much is running there.
type sandbox struct {
	mu      sync.Mutex // one renewal at a time
	token   string
	until   time.Time
	running chan struct{}
}

type boxKey struct{}

// boxTarget is where a request to a sandbox goes.
type boxTarget struct {
	url     *url.URL
	token   string
	path    string // below the sandbox's prefix
	opened  bool   // as a page of its own
	sandbox *sandbox
}

func newSecondUI(h *Handler) (*secondUI, error) {
	c := *h.o.Config.SecondUI
	web, err := url.Parse(c.Web)
	if err != nil {
		return nil, fmt.Errorf("gateway: second UI: %w", err)
	}
	box := h.o.Box
	if box == nil {
		box = func(ws *v1alpha1.Workspace) *url.URL {
			return &url.URL{Scheme: "http", Host: fmt.Sprintf("%s.%s.svc:%d", ws.Name, ws.Namespace, render.SecondUIPort)}
		}
	}
	// In-cluster targets: never through a proxy from the environment, and nothing unpacked.
	transport := &http.Transport{
		DialContext:            (&net.Dialer{Timeout: boxAskTimeout, KeepAlive: 30 * time.Second}).DialContext,
		ResponseHeaderTimeout:  30 * time.Second,
		MaxResponseHeaderBytes: boxMaxHeader,
		DisableCompression:     true,
		IdleConnTimeout:        90 * time.Second,
	}
	s := &secondUI{h: h, config: c, web: web, box: box, sandboxes: map[types.UID]*sandbox{}}
	s.client = &http.Client{
		Transport: transport, Timeout: boxAskTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	s.boxes = &httputil.ReverseProxy{
		Rewrite:        s.rewriteBox,
		ModifyResponse: s.boxResponse,
		Transport:      transport,
		FlushInterval:  -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			slog.Debug("sandbox", "path", r.URL.Path, "error", err)
			s.boxError(w, http.StatusBadGateway, "the sandbox doesn't answer")
		},
	}
	s.app = &httputil.ReverseProxy{
		Rewrite:        s.rewriteApp,
		ModifyResponse: s.appResponse,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			slog.Error("second UI web app", "error", err)
			writeError(w, http.StatusBadGateway, codeUnavailable, "try again in a moment")
		},
	}
	return s, nil
}

// host is a request's Host as configured names are written.
func host(h string) string {
	return strings.TrimSuffix(strings.TrimSuffix(strings.ToLower(h), ":443"), ".")
}

func (s *secondUI) isApp(r *http.Request) bool   { return host(r.Host) == s.config.Host }
func (s *secondUI) isBoxes(r *http.Request) bool { return host(r.Host) == s.config.BoxesHost }

func (s *secondUI) origin() string { return "https://" + s.config.Host }

// boxesURL is what the user API tells the web app.
func (s *secondUI) boxesURL() string { return "https://" + s.config.BoxesHost + "/" }

// serveApp serves the files of the web app. The user API on this host is the gateway's own.
func (s *secondUI) serveApp(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead || r.Header.Get("Upgrade") != "" {
		writeError(w, http.StatusNotFound, codeNotFound, "there is nothing here")
		return
	}
	s.app.ServeHTTP(w, r)
}

func (s *secondUI) rewriteApp(pr *httputil.ProxyRequest) {
	pr.SetURL(s.web)
	// Static files for everybody: they learn nothing about the user.
	out := http.Header{}
	for _, name := range []string{"Accept", "Accept-Encoding", "If-None-Match", "If-Modified-Since", "Sec-Fetch-Mode", "Range", "User-Agent"} {
		if v := pr.In.Header.Values(name); v != nil {
			out[name] = v
		}
	}
	// A page is read for the hashes of its scripts.
	askWhole(out)
	pr.Out.Header = out
}

func (s *secondUI) appResponse(res *http.Response) error {
	res.Header.Del("X-Content-Type-Options")
	res.Header.Del("Referrer-Policy")
	res.Header.Del("Set-Cookie")
	if res.StatusCode == http.StatusNotModified {
		return nil
	}
	var hashes []string
	if isPage(res) {
		var err error
		if hashes, err = readHashes(res); err != nil {
			return fmt.Errorf("%w: %w", errPage, err)
		}
		res.Header.Del("ETag")
		res.Header.Del("Last-Modified")
		res.Header.Set("Cache-Control", "no-store")
	}
	res.Header.Set(cspHeader, s.appPolicy(hashes))
	return nil
}

// appPolicy lets our bytes run, and reach this host and the sandboxes'.
func (s *secondUI) appPolicy(hashes []string) string {
	boxes := "https://" + s.config.BoxesHost
	return "default-src 'self'; script-src " + strings.Join(append([]string{"'self'", "'wasm-unsafe-eval'"}, hashes...), " ") +
		"; worker-src 'self' blob:; style-src 'self' 'unsafe-inline'; img-src 'self' " + boxes + " data: blob:; " +
		"font-src 'self' data:; media-src 'self' " + boxes + " data: blob:; connect-src 'self' wss://" + s.config.Host + " " +
		boxes + " wss://" + s.config.BoxesHost + " data: blob:; frame-src " + boxes + " blob:; object-src 'none'; base-uri 'none'; " +
		"frame-ancestors 'none'; form-action 'self'"
}

// cors are the headers that let exactly the web app read an answer of the sandboxes' host.
func (s *secondUI) cors(h http.Header) {
	h.Set("Access-Control-Allow-Origin", s.origin())
	h.Set("Access-Control-Allow-Credentials", "true")
	h.Set("Access-Control-Expose-Headers", "ETag, Content-Range, Content-Encoding")
	h.Set("Vary", "Origin")
}

// boxHeaders are on every answer of the sandboxes' host, ours and a sandbox's.
func (s *secondUI) boxHeaders(h http.Header) {
	s.cors(h)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-site")
	h.Set("Cache-Control", "no-store")
	h.Set(cspHeader, boxPolicy+s.origin())
}

func (s *secondUI) boxError(w http.ResponseWriter, status int, message string) {
	s.boxHeaders(w.Header())
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, message+"\n")
}

// serveBoxes serves /<sandbox>/… of the caller's own sandboxes, and nothing else.
func (s *secondUI) serveBoxes(w http.ResponseWriter, r *http.Request) {
	// A browser sends no cookies with a preflight, so it names no user: constants answer it,
	// and it is never forwarded.
	if r.Method == http.MethodOptions {
		if r.Header.Get("Origin") != s.origin() {
			s.boxError(w, http.StatusForbidden, "request from another origin")
			return
		}
		s.cors(w.Header())
		h := w.Header()
		h.Set("Access-Control-Allow-Methods", "GET, HEAD, POST")
		h.Set("Access-Control-Allow-Headers", "authorization, content-type, range, if-none-match, if-modified-since, b3, traceparent, x-t3-orchestration-protocol")
		h.Set("Access-Control-Max-Age", "7200")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	user := s.h.identity(r)
	if user == "" {
		s.boxError(w, http.StatusUnauthorized, "no user was identified")
		return
	}
	if !s.h.member(r) {
		s.boxError(w, http.StatusForbidden, "your account may not use sandboxes")
		return
	}
	name, rest, ok := boxPath(r.URL)
	if !ok {
		s.boxError(w, http.StatusNotFound, "there is nothing here")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		s.boxError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	// Never as a script, style sheet, worker or service worker of anybody.
	switch r.Header.Get("Sec-Fetch-Dest") {
	case "", "empty", "image", "iframe", "audio", "video", "font", "document":
	default:
		s.boxError(w, http.StatusForbidden, "not for this")
		return
	}
	upgrade := r.Header.Get("Upgrade")
	if upgrade != "" && (!strings.EqualFold(upgrade, "websocket") || rest != "/ws" || r.Method != http.MethodGet) {
		s.boxError(w, http.StatusBadRequest, "not a WebSocket of the sandbox")
		return
	}
	// The sign-in proxy's cookie would authenticate another site's request.
	origins := r.Header.Values("Origin")
	if len(origins) > 1 || len(origins) == 1 && origins[0] != s.origin() ||
		len(origins) == 0 && (upgrade != "" || r.Method == http.MethodPost) {
		s.boxError(w, http.StatusForbidden, "request from another origin")
		return
	}

	u, err := s.h.signIn(r.Context(), user)
	if err == nil && u.Spec.Name != user {
		s.boxError(w, http.StatusForbidden, "your user name collides with another: ask an administrator")
		return
	}
	var ws *v1alpha1.Workspace
	if err == nil {
		ws, err = s.h.find(r.Context(), user, name)
	}
	if err != nil {
		slog.Error("sandbox", "error", err)
		s.boxError(w, http.StatusServiceUnavailable, "try again in a moment")
		return
	}
	// Anybody else's is a missing one.
	if ws == nil {
		s.boxError(w, http.StatusNotFound, "there is nothing here")
		return
	}
	if !s.has(ws) {
		s.boxError(w, http.StatusNotFound, noSecondUI)
		return
	}
	box := s.sandbox(ws.UID)
	if ws.Status.Phase != v1alpha1.PhaseRunning {
		box.drop("")
		s.boxError(w, http.StatusServiceUnavailable, "the sandbox is not running")
		return
	}
	select {
	case box.running <- struct{}{}:
		defer func() { <-box.running }()
	default:
		s.boxError(w, http.StatusTooManyRequests, "too many requests to this sandbox at once")
		return
	}
	// A restarted sandbox has forgotten the session, and the web app gives up at the first
	// refusal: ask where it starts a connection.
	check := upgrade != "" || strings.HasPrefix(rest, "/api/auth/") || strings.HasPrefix(rest, "/.well-known/")
	target := s.box(ws)
	token, err := s.session(r.Context(), box, target, check)
	if err != nil {
		slog.Debug("sandbox session", "sandbox", ws.Name, "error", err)
		s.boxError(w, http.StatusBadGateway, "the sandbox doesn't answer")
		return
	}
	s.boxes.ServeHTTP(noInterim{w}, r.WithContext(context.WithValue(r.Context(), boxKey{}, boxTarget{target, token, rest, r.Header.Get("Sec-Fetch-Dest") == "document", box})))
}

// boxPath splits /<sandbox>/<listed path>. Only the plain spelling counts: no dot segments,
// doubled slashes, backslashes or encoded separators.
func boxPath(u *url.URL) (name, rest string, ok bool) {
	escaped := strings.ToLower(u.EscapedPath())
	if !strings.HasPrefix(u.Path, "/") || path.Clean(u.Path) != u.Path || strings.ContainsAny(u.Path, "\\\x00") ||
		strings.Contains(escaped, "%2f") || strings.Contains(escaped, "%5c") || strings.Contains(escaped, "%2e") {
		return "", "", false
	}
	name, rest, _ = strings.Cut(u.Path[1:], "/")
	rest = "/" + rest
	return name, rest, len(validation.IsDNS1123Label(name)) == 0 && boxPaths.MatchString(rest)
}

func (s *secondUI) rewriteBox(pr *httputil.ProxyRequest) {
	t := pr.In.Context().Value(boxKey{}).(boxTarget)
	// The path as the browser escaped it, without the sandbox's name.
	raw := pr.In.URL.EscapedPath()
	raw = raw[strings.Index(raw[1:], "/")+1:]
	q := pr.In.URL.Query()
	// Tickets of a sign-in the browser doesn't have: ours goes in the header.
	q.Del("wsTicket")
	q.Del("dpop")
	pr.Out.URL = &url.URL{Scheme: t.url.Scheme, Host: t.url.Host, Path: t.path, RawPath: raw, RawQuery: q.Encode()}
	pr.Out.Host = ""
	out := http.Header{}
	for _, name := range boxAsks {
		if v := pr.In.Header.Values(name); v != nil {
			out[name] = v
		}
	}
	if pr.In.Header.Get("Upgrade") != "" {
		out.Set("Connection", "Upgrade")
		out.Set("Upgrade", "websocket")
	}
	out.Set("Authorization", "Bearer "+t.token)
	pr.Out.Header = out
	pr.Out.Trailer = nil
}

func (s *secondUI) boxResponse(res *http.Response) error {
	t := res.Request.Context().Value(boxKey{}).(boxTarget)
	if res.StatusCode >= 300 && res.StatusCode < 400 && res.StatusCode != http.StatusNotModified {
		return errors.New("the sandbox sent a redirect")
	}
	if res.StatusCode == http.StatusUnauthorized {
		t.sandbox.drop(t.token)
	}
	theirs, ours := res.Header, http.Header{}
	list := boxAnswers
	if res.StatusCode == http.StatusSwitchingProtocols {
		list = boxUpgrade
	}
	for _, name := range list {
		if v := theirs.Values(name); v != nil {
			ours[name] = v
		}
	}
	s.boxHeaders(ours)
	if strings.HasPrefix(t.path, "/api/assets/") {
		ours.Set("Cache-Control", "private, max-age=3600")
	}
	// Opened as a page it is a download.
	if t.opened {
		ours.Set("Content-Disposition", "attachment")
	}
	res.Header = ours
	if res.StatusCode != http.StatusSwitchingProtocols {
		res.Trailer = nil
		res.Body = &noTrailers{res.Body, res}
	}
	return nil
}

// noTrailers drops the trailers, which arrive with the end of a body.
type noTrailers struct {
	io.ReadCloser
	res *http.Response
}

func (b *noTrailers) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		b.res.Trailer = nil
	}
	return n, err
}

func (b *noTrailers) Close() error {
	err := b.ReadCloser.Close()
	b.res.Trailer = nil
	return err
}

// noInterim keeps back 1xx answers other than the WebSocket's: the proxy would pass them, with
// all their headers, past boxResponse.
type noInterim struct{ http.ResponseWriter }

func (w noInterim) WriteHeader(status int) {
	if status >= 200 || status == http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(status)
	}
}

func (w noInterim) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *secondUI) sandbox(uid types.UID) *sandbox {
	s.mu.Lock()
	defer s.mu.Unlock()
	box := s.sandboxes[uid]
	if box == nil {
		box = &sandbox{running: make(chan struct{}, boxAtOnce)}
		s.sandboxes[uid] = box
	}
	return box
}

// has reports whether the sandbox's profile has an image for the second interface.
func (s *secondUI) has(ws *v1alpha1.Workspace) bool {
	return s.h.o.Config.Profiles[ws.Spec.Profile].SecondUIImage != ""
}

// forget drops what is held of the sandboxes that are gone.
func (s *secondUI) forget(all []v1alpha1.Workspace) {
	there := map[types.UID]bool{}
	for i := range all {
		there[all[i].UID] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for uid := range s.sandboxes {
		if !there[uid] {
			delete(s.sandboxes, uid)
		}
	}
}

// drop forgets the session, if it is still the one given; "" is any.
func (b *sandbox) drop(token string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if token == "" || b.token == token {
		b.token = ""
	}
}

// session is the sandbox's token, a new one if there is none or, with check, if the sandbox
// no longer knows it.
func (s *secondUI) session(ctx context.Context, box *sandbox, target *url.URL, check bool) (string, error) {
	box.mu.Lock()
	defer box.mu.Unlock()
	if box.token != "" && time.Now().Before(box.until) {
		if !check {
			return box.token, nil
		}
		var state struct {
			Authenticated bool `json:"authenticated"`
		}
		if s.ask(ctx, http.MethodGet, target, "/api/auth/session", box.token, nil, &state) == nil && state.Authenticated {
			return box.token, nil
		}
	}
	box.token = ""
	var granted struct {
		Token     string `json:"access_token"`
		ExpiresIn int64  `json:"expires_in"`
	}
	if err := s.ask(ctx, http.MethodPost, target, "/oauth/token", "", url.Values{
		"grant_type":           {"urn:ietf:params:oauth:grant-type:token-exchange"},
		"subject_token":        {boxCredential},
		"subject_token_type":   {"urn:t3:params:oauth:token-type:environment-bootstrap"},
		"requested_token_type": {"urn:ietf:params:oauth:token-type:access_token"},
		"scope":                {boxScopes},
	}, &granted); err != nil {
		return "", err
	}
	if !boxToken.MatchString(granted.Token) || len(granted.Token) > 4096 {
		return "", errors.New("no token of the expected shape")
	}
	// Renewed before it ends; a day at most, whatever it says.
	life := time.Duration(min(max(granted.ExpiresIn, 120), 86400)-60) * time.Second
	box.token, box.until = granted.Token, time.Now().Add(life)
	return box.token, nil
}

// ask is a request of the gateway's own to a sandbox: 5 s in all, 64 KiB, 200 and JSON.
func (s *secondUI) ask(ctx context.Context, method string, target *url.URL, p, token string, form url.Values, into any) error {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, target.JoinPath(p).String(), body)
	if err != nil {
		return err
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	media, _, _ := strings.Cut(res.Header.Get("Content-Type"), ";")
	if res.StatusCode != http.StatusOK || !strings.EqualFold(strings.TrimSpace(media), "application/json") {
		return fmt.Errorf("%s: status %d, %q", p, res.StatusCode, media)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, boxMaxAnswer+1))
	if err != nil {
		return err
	}
	if len(b) > boxMaxAnswer {
		return errors.New("the answer is too large")
	}
	return json.Unmarshal(b, into)
}
