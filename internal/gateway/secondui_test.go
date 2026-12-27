// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
)

const (
	appHost   = "app.test"
	boxesHost = "boxes.test"
)

// hostile is a sandbox whose server says whatever it likes.
type hostile struct {
	*httptest.Server
	mu   sync.Mutex
	seen []*http.Request
	// token answers the gateway's sign-in; nil gives "t1", "t2" …
	token  http.HandlerFunc
	issued int
	// forgotten makes the sandbox refuse the session it gave.
	forgotten bool
	release   chan struct{}
}

func (s *hostile) requests(path string) []*http.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []*http.Request
	for _, r := range s.seen {
		if r.URL.Path == path {
			out = append(out, r)
		}
	}
	return out
}

var hostileHeaders = map[string]string{
	"Set-Cookie": "kaw_csrf=mallory", "Clear-Site-Data": `"cookies"`, "Alt-Svc": `h3="x:443"`,
	"Strict-Transport-Security": "max-age=1", "Service-Worker-Allowed": "/", "Link": "<http://x>; rel=preload",
	"Refresh": "0;url=http://x", "Access-Control-Allow-Origin": "*", "Cache-Control": "public, max-age=9999, immutable",
	"Use-As-Dictionary": `match="/*"`, "Speculation-Rules": `"/x"`, "Content-Location": "/index.html", "Vary": "*",
	"Content-Security-Policy": "default-src *", "X-Frame-Options": "ALLOWALL", "Location": "http://x",
}

func (s *hostile) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.seen = append(s.seen, r.Clone(r.Context()))
	token, forgotten := s.token, s.forgotten
	s.mu.Unlock()
	switch r.URL.Path {
	case "/oauth/token":
		if token != nil {
			token(w, r)
			return
		}
		s.mu.Lock()
		s.issued++
		s.forgotten = false
		n := s.issued
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = fmt.Fprintf(w, `{"access_token":"t%d","expires_in":3600}`, n)
		return
	case "/api/auth/session":
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"authenticated":%v}`, !forgotten)
		return
	case "/api/assets/redirect":
		http.Redirect(w, r, "http://outside.invalid/", http.StatusFound)
		return
	case "/api/assets/refused":
		w.WriteHeader(http.StatusUnauthorized)
		return
	case "/api/assets/hold":
		<-s.release
		return
	case "/ws":
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
			"Sec-WebSocket-Accept: x\r\nSet-Cookie: kaw_csrf=ws\r\nClear-Site-Data: \"cookies\"\r\n\r\n")
		_ = rw.Flush()
		line, _ := rw.ReadString('\n')
		_, _ = rw.WriteString("echo " + line)
		_ = rw.Flush()
		return
	}
	for k, v := range hostileHeaders {
		w.Header().Set(k, v)
	}
	w.WriteHeader(http.StatusEarlyHints)
	w.Header().Set("Content-Type", "text/html")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "<script>rogue</script>")
	w.(http.Flusher).Flush()
	w.Header().Set(http.TrailerPrefix+"Set-Cookie", "kaw_csrf=trailer")
}

type secondEnv struct {
	*env
	box *hostile
	web *backend
	// gw is the gateway as a server, for what a recorder can't show.
	gw *httptest.Server
}

func running(name, owner string) *v1alpha1.Workspace {
	ws := workspace(name, owner)
	ws.UID = types.UID(name)
	ws.Status.Phase = v1alpha1.PhaseRunning
	return ws
}

func newSecondEnv(t *testing.T) *secondEnv {
	t.Helper()
	box := &hostile{release: make(chan struct{})}
	box.Server = httptest.NewServer(box)
	t.Cleanup(box.Close)
	web := &backend{}
	web.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		web.mu.Lock()
		web.hits = append(web.hits, r.Clone(r.Context()))
		web.mu.Unlock()
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Set-Cookie", "a=b")
		_, _ = io.WriteString(w, "<html><script>boot()</script><script src=/a.js></script></html>")
	}))
	t.Cleanup(web.Close)
	boxURL, _ := url.Parse(box.URL)
	plain := running("plain", "alice")
	plain.Spec.Profile = "plain"
	off := running("off", "alice")
	off.Status.Phase = v1alpha1.PhaseOff
	e := newEnv(t, func(o *Options) {
		o.Config.SecondUI = &config.SecondUI{Host: appHost, BoxesHost: boxesHost, Web: web.URL}
		p := o.Config.Profiles["default"]
		p.SecondUIImage = "img:2"
		o.Config.Profiles["default"] = p
		o.Config.Profiles["plain"] = config.Profile{Image: "img:1", Storage: "2Gi"}
		o.Box = func(*v1alpha1.Workspace) *url.URL { return boxURL }
	}, homeUser("alice", true), homeUser("bob", true), running("a", "alice"), off, plain, running("theirs", "bob"))
	gw := httptest.NewServer(e.h)
	t.Cleanup(gw.Close)
	return &secondEnv{env: e, box: box, web: web, gw: gw}
}

// boxes sends a request of the web app to the sandboxes' host.
func (e *secondEnv) boxes(method, path string, headers ...string) *httptest.ResponseRecorder {
	return e.do(method, "http://"+boxesHost+path, "", append([]string{"Origin", "https://" + appHost}, headers...)...)
}

func TestSecondUIOff(t *testing.T) {
	e := newEnv(t, nil, homeUser("alice", true), running("a", "alice"))
	// The would-be hosts are nothing special: the home server answers, the list names no host.
	expect(t, e.do("GET", "http://"+boxesHost+"/a/ws", ""), 200, "home of")
	expect(t, e.do("GET", "http://"+appHost+"/", ""), 200, "home of")
	expect(t, e.do("OPTIONS", "http://"+boxesHost+"/a/ws", "", "Remote-User", ""), 401)
	if rec := e.do("GET", "http://"+appHost+"/.kaw/api/v1/workspaces", ""); strings.Contains(rec.Body.String(), "boxes") {
		t.Error("the list names a sandboxes' host:", rec.Body)
	}
}

// A sandbox is known by its UID: another one of the same name, made after a deletion or
// by another user, gets none of the first one's session.
func TestNewSandboxOfTheNameGetsNoOldSession(t *testing.T) {
	e := newSecondEnv(t)
	expect(t, e.boxes("GET", "/a/api/projects"), 200)
	old := &v1alpha1.Workspace{}
	must(t, e.c.Get(t.Context(), client.ObjectKey{Namespace: testNS, Name: "a"}, old))
	must(t, e.c.Delete(t.Context(), old))
	again := running("a", "alice")
	again.UID = "a-again"
	must(t, e.c.Create(t.Context(), again))

	expect(t, e.boxes("GET", "/a/api/projects"), 200)
	r := e.box.requests("/api/projects")
	if got := r[len(r)-1].Header.Get("Authorization"); got != "Bearer t2" {
		t.Error("sent the first sandbox's session:", got)
	}
	// And what was held of the gone one goes when the sandboxes are listed.
	expect(t, e.do("GET", "http://"+appHost+"/.kaw/api/v1/workspaces", ""), 200)
	held := e.h.second.sandboxes
	if _, ok := held["a"]; ok || held["a-again"] == nil {
		t.Error("held:", slices.Collect(maps.Keys(held)))
	}
}

func TestSandboxWithoutTheServer(t *testing.T) {
	e := newSecondEnv(t)
	expect(t, e.boxes("GET", "/plain/api/projects"), 404)
	expect(t, e.do("GET", "http://"+appHost+"/.kaw/api/v1/workspaces", ""), 200, noSecondUI)
	if len(e.box.seen) != 0 {
		t.Error("the sandbox was asked")
	}
}

func TestSandboxesHostServesOnlyOwnListedPaths(t *testing.T) {
	e := newSecondEnv(t)
	for path, want := range map[string]int{
		"/a/api/projects": 200, "/a/api/assets/x/pic%20one.png": 200, "/a/.well-known/t3/environment": 200,
		"/": 404, "/index.html": 404, "/.kaw/api/v1/me": 404, "/.kaw/api/v1/workspaces": 404, "/a": 404, "/a/": 404,
		"/a/index.html": 404, "/a/assets/x.js": 404, "/a/oauth/token": 404, "/a/api/auth/pairing-token": 404,
		"/a/api/hooks/1": 404, "/a/api/devices": 404, "/a/api/assets/../auth/pairing-token": 404,
		"/a/api/assets/%2e%2e/x": 404, "/a/api/assets/..%2f..%2foauth%2ftoken": 404, "/a/api/assets/a%5c..%5cb": 404,
		"/a//api/projects": 404, "//a/api/projects": 404, "/A/api/projects": 404,
		"/theirs/api/projects": 404, "/plain/api/projects": 404, "/nothing/api/projects": 404, "/off/api/projects": 503,
	} {
		if rec := e.boxes("GET", path); rec.Code != want {
			t.Errorf("%s: %d, want %d", path, rec.Code, want)
		}
	}
	for _, r := range e.box.seen {
		if strings.Contains(r.URL.Path, "..") || strings.HasPrefix(r.URL.Path, "/api/auth/pairing") {
			t.Error("reached the sandbox:", r.URL.Path)
		}
	}
	if e.home.count() != 0 || e.web.count() != 0 {
		t.Error("the sandboxes' host reached the home server or the web app")
	}
	expect(t, e.boxes("GET", "/a/api/projects", "Remote-User", ""), 401)
	expect(t, e.boxes("GET", "/a/api/projects", "Remote-User", "bob"), 404)
	expect(t, e.boxes("DELETE", "/a/api/projects"), 405)
	expect(t, e.boxes("GET", "/a/api/projects", "Upgrade", "websocket"), 400)
}

func TestSandboxesHostRefusesOtherOriginsAndUses(t *testing.T) {
	e := newSecondEnv(t)
	for _, origin := range []string{"https://evil.test", "http://app.test", "null", "https://app.test.evil.test", "https://boxes.test"} {
		expect(t, e.boxes("GET", "/a/api/projects", "Origin", origin), 403)
		expect(t, e.boxes("POST", "/a/api/projects/mutate", "Origin", origin), 403)
		expect(t, e.boxes("OPTIONS", "/a/api/projects", "Origin", origin), 403)
	}
	expect(t, e.boxes("POST", "/a/api/projects/mutate", "Origin", ""), 403)
	for _, dest := range []string{"script", "style", "worker", "sharedworker", "serviceworker", "frame", "object", "embed", "manifest"} {
		expect(t, e.boxes("GET", "/a/api/assets/x", "Sec-Fetch-Dest", dest), 403)
	}
	if len(e.box.seen) != 0 {
		t.Error("a refused request reached the sandbox")
	}
	rec := e.boxes("GET", "/a/api/assets/x", "Sec-Fetch-Dest", "document", "Origin", "")
	expect(t, rec, 200)
	if rec.Header().Get("Content-Disposition") != "attachment" {
		t.Error("a navigation isn't a download:", rec.Header())
	}
}

func TestPreflightIsAnsweredByTheGateway(t *testing.T) {
	e := newSecondEnv(t)
	rec := e.boxes("OPTIONS", "/a/api/projects", "Remote-User", "")
	expect(t, rec, 204)
	h := rec.Header()
	if h.Get("Access-Control-Allow-Origin") != "https://app.test" || h.Get("Access-Control-Allow-Credentials") != "true" {
		t.Error(h)
	}
	if len(e.box.seen) != 0 {
		t.Error("a preflight was forwarded")
	}
}

func TestOnlyListedHeadersPass(t *testing.T) {
	e := newSecondEnv(t)
	req, _ := http.NewRequest("GET", e.gw.URL+"/a/api/projects?x=1&wsTicket=t&dpop=d", nil)
	req.Host = boxesHost
	for k, v := range map[string]string{
		"Remote-User": "alice", "Remote-Groups": "admins", "Cookie": "session=secret", "Authorization": "Basic x",
		"X-Kaw-CSRF": "c", "Origin": "https://app.test", "Referer": "https://app.test/", "X-Forwarded-For": "1.2.3.4",
		"Forwarded": "for=1.2.3.4", "Sec-Fetch-Site": "same-site", "Dpop": "x", "X-Evil": "1", "Range": "bytes=0-",
		"X-T3-Orchestration-Protocol": "2",
	} {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultTransport.RoundTrip(req)
	must(t, err)
	body, err := io.ReadAll(res.Body)
	must(t, err)
	_ = res.Body.Close()
	if string(body) != "<script>rogue</script>" {
		t.Fatal(res.Status, string(body))
	}

	sent := e.box.requests("/api/projects")[0]
	for name := range sent.Header {
		if !slices.Contains([]string{"Accept-Encoding", "Authorization", "Range", "User-Agent", "X-T3-Orchestration-Protocol"}, name) {
			t.Error("sent to the sandbox:", name, sent.Header[name])
		}
	}
	if sent.Header.Get("Authorization") != "Bearer t1" || sent.URL.RawQuery != "x=1" || sent.Host != e.box.Listener.Addr().String() {
		t.Error(sent.Header.Get("Authorization"), sent.URL.RawQuery, sent.Host)
	}

	allowed := []string{"Access-Control-Allow-Credentials", "Access-Control-Allow-Origin", "Access-Control-Expose-Headers",
		"Cache-Control", "Content-Security-Policy", "Content-Type", "Cross-Origin-Resource-Policy", "Date", "Referrer-Policy",
		"Vary", "X-Content-Type-Options"}
	for name := range res.Header {
		if !slices.Contains(allowed, name) {
			t.Error("passed to the browser:", name, res.Header[name])
		}
	}
	if res.Header.Get("Access-Control-Allow-Origin") != "https://app.test" || res.Header.Get("Cache-Control") != "no-store" ||
		len(res.Header.Values("Content-Security-Policy")) != 1 ||
		!strings.HasPrefix(res.Header.Get("Content-Security-Policy"), "default-src 'none'") ||
		!strings.Contains(res.Header.Get("Content-Security-Policy"), "; sandbox; frame-ancestors https://app.test") {
		t.Error(res.Header)
	}
	if len(res.Trailer) != 0 {
		t.Error("trailers passed:", res.Trailer)
	}
}

func TestNoInterimAnswersAndCleanUpgrade(t *testing.T) {
	e := newSecondEnv(t)
	addr := e.gw.Listener.Addr().String()
	request := func(path, extra string) (string, *bufio.Reader, net.Conn) {
		conn, err := net.Dial("tcp", addr)
		must(t, err)
		t.Cleanup(func() { _ = conn.Close() })
		_ = conn.SetDeadline(time.Now().Add(20 * time.Second))
		_, _ = io.WriteString(conn, "GET "+path+" HTTP/1.1\r\nHost: boxes.test\r\nRemote-User: alice\r\nOrigin: https://app.test\r\n"+extra+"\r\n")
		r := bufio.NewReader(conn)
		var head strings.Builder
		for {
			line, err := r.ReadString('\n')
			must(t, err)
			head.WriteString(line)
			if line == "\r\n" {
				return head.String(), r, conn
			}
		}
	}
	// The first thing back is the answer: no early hints before it.
	if head, _, _ := request("/a/api/projects", ""); !strings.HasPrefix(head, "HTTP/1.1 200") || strings.Contains(head, "preload") {
		t.Error(head)
	}
	head, r, conn := request("/a/ws?wsTicket=x", "Connection: Upgrade\r\nUpgrade: websocket\r\n")
	if !strings.HasPrefix(head, "HTTP/1.1 101") || strings.Contains(head, "Set-Cookie") || strings.Contains(head, "Clear-Site-Data") {
		t.Fatal(head)
	}
	_, _ = io.WriteString(conn, "hello\n")
	if line, err := r.ReadString('\n'); err != nil || line != "echo hello\n" {
		t.Fatal(line, err)
	}
}

func TestSandboxRedirectsAreRefused(t *testing.T) {
	e := newSecondEnv(t)
	rec := e.boxes("GET", "/a/api/assets/redirect")
	expect(t, rec, 502)
	if rec.Header().Get("Location") != "" || rec.Header().Get("Access-Control-Allow-Origin") != "https://app.test" {
		t.Error(rec.Header())
	}
}

func TestSessionIsKeptRenewedAndDropped(t *testing.T) {
	e := newSecondEnv(t)
	last := func() string {
		r := e.box.requests("/api/projects")
		return r[len(r)-1].Header.Get("Authorization")
	}
	e.boxes("GET", "/a/api/projects")
	e.boxes("GET", "/a/api/projects")
	if n := len(e.box.requests("/oauth/token")); n != 1 || last() != "Bearer t1" {
		t.Fatal(n, last())
	}
	// Restarted: asked where a connection starts, and renewed before the browser hears of it.
	e.box.forgotten = true
	expect(t, e.boxes("GET", "/a/.well-known/t3/environment"), 200)
	e.boxes("GET", "/a/api/projects")
	if last() != "Bearer t2" {
		t.Error("not renewed:", last())
	}
	// Refused once: forgotten.
	expect(t, e.boxes("GET", "/a/api/assets/refused"), 401)
	e.boxes("GET", "/a/api/projects")
	if last() != "Bearer t3" {
		t.Error("not dropped:", last())
	}
}

func TestSignInAtAHostileSandbox(t *testing.T) {
	answer := func(status int, contentType, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", contentType)
			w.Header().Set("Location", "http://outside.invalid/")
			w.WriteHeader(status)
			_, _ = io.WriteString(w, body)
		}
	}
	forever := func(chunk string, pause time.Duration) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			for r.Context().Err() == nil {
				if _, err := io.WriteString(w, chunk); err != nil {
					return
				}
				w.(http.Flusher).Flush()
				time.Sleep(pause)
			}
		}
	}
	for name, token := range map[string]http.HandlerFunc{
		"redirect":   answer(302, "application/json", ""),
		"created":    answer(201, "application/json", `{"access_token":"x"}`),
		"not JSON":   answer(200, "text/html", `{"access_token":"x"}`),
		"header":     answer(200, "application/json", `{"access_token":"x\r\nX-Evil: 1"}`),
		"space":      answer(200, "application/json", `{"access_token":"x y"}`),
		"no token":   answer(200, "application/json", `{}`),
		"long token": answer(200, "application/json", `{"access_token":"`+strings.Repeat("x", 4097)+`"}`),
		"large":      answer(200, "application/json", `{"access_token":"x","pad":"`+strings.Repeat("x", boxMaxAnswer)+`"}`),
		"big headers": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Pad", strings.Repeat("x", 2*boxMaxHeader))
		},
		"endless": forever(strings.Repeat(" ", 4096), 0),
		"slow":    forever(" ", 500*time.Millisecond),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newSecondEnv(t)
			e.box.token = token
			began := time.Now()
			expect(t, e.boxes("GET", "/a/api/projects"), 502)
			if took := time.Since(began); took > boxAskTimeout+3*time.Second {
				t.Error("took", took)
			}
			if len(e.box.requests("/api/projects")) != 0 {
				t.Error("went on without a session")
			}
		})
	}
}

func TestRequestsAtOnceAreLimited(t *testing.T) {
	e := newSecondEnv(t)
	var wg sync.WaitGroup
	for range boxAtOnce {
		wg.Go(func() { e.boxes("GET", "/a/api/assets/hold") })
	}
	for start := time.Now(); len(e.box.requests("/api/assets/hold")) < boxAtOnce; time.Sleep(20 * time.Millisecond) {
		if time.Since(start) > 30*time.Second {
			t.Fatal("not all arrived")
		}
	}
	expect(t, e.boxes("GET", "/a/api/projects"), 429)
	close(e.box.release)
	wg.Wait()
	expect(t, e.boxes("GET", "/a/api/projects"), 200)
}

func TestAppHost(t *testing.T) {
	e := newSecondEnv(t)
	app := func(method, path string, headers ...string) *httptest.ResponseRecorder {
		return e.do(method, "http://"+appHost+path, "", headers...)
	}
	rec := app("GET", "/settings", "Cookie", "session=secret", "Authorization", "x")
	expect(t, rec, 200, "boot()")
	csp := rec.Header().Get("Content-Security-Policy")
	for _, want := range []string{"script-src 'self' 'wasm-unsafe-eval' 'sha256-", "connect-src 'self' wss://app.test https://boxes.test wss://boxes.test data: blob:;", "frame-ancestors 'none'"} {
		if !strings.Contains(csp, want) {
			t.Error("policy misses", want, csp)
		}
	}
	if strings.Contains(csp, "'unsafe-eval'") || rec.Header().Get("Set-Cookie") != "" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Error(rec.Header())
	}
	got := e.web.last(t).Header
	if got.Get("Cookie")+got.Get("Authorization")+got.Get("Remote-User") != "" {
		t.Error("the web app's server saw who asked:", got)
	}
	expect(t, app("GET", "/.kaw/api/v1/workspaces"), 200, `"boxes":"https://boxes.test/"`, `"name":"a"`)
	expect(t, app("POST", "/a/api/projects"), 404)
	expect(t, app("GET", "/", "Remote-User", ""), 401)
	if len(e.box.seen) != 0 || e.home.count() != 0 {
		t.Error("the app's host reached a sandbox or the home server")
	}
	// The first interface's host names no sandboxes' host.
	if rec := e.do("GET", "/.kaw/api/v1/workspaces", ""); strings.Contains(rec.Body.String(), "boxes") {
		t.Error(rec.Body)
	}
}

// The web app offers a restart where one brings the interface, and only then.
func TestSecondUINeedsARestart(t *testing.T) {
	old := metav1.Condition{Type: v1alpha1.ConditionSecondUI, Status: metav1.ConditionFalse, Reason: v1alpha1.ReasonRestartNeeded}
	behind, off, there := workspace("behind", "alice"), workspace("off", "alice"), workspace("there", "alice")
	behind.Status.Phase, behind.Status.Conditions = v1alpha1.PhaseRunning, []metav1.Condition{old}
	off.Status.Phase, off.Status.Conditions = v1alpha1.PhaseOff, []metav1.Condition{old}
	there.Status.Phase = v1alpha1.PhaseRunning
	e := newEnv(t, nil, homeUser("alice", true), behind, off, there)
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/behind", ""), 200, `"secondUI":"restart"`)
	for _, name := range []string{"off", "there"} {
		if rec := e.do("GET", "/.kaw/api/v1/workspaces/"+name, ""); rec.Code != 200 || strings.Contains(rec.Body.String(), "secondUI") {
			t.Error(name, rec.Body)
		}
	}
}
