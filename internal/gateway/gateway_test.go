// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

const testNS = "ns"

const testConfig = `
profiles:
  default: {image: img:1, storage: 2Gi, allowedHosts: [github.com]}
grants:
  - {name: deepseek, hosts: [api.deepseek.com], secret: {name: open-model, key: key}, env: DEEPSEEK_API_KEY}
`

// backend is the home server: it records what reaches it.
type backend struct {
	*httptest.Server
	mu   sync.Mutex
	hits []*http.Request
}

func (b *backend) last(t *testing.T) *http.Request {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.hits) == 0 {
		t.Fatal("nothing reached the home server")
	}
	return b.hits[len(b.hits)-1]
}

func (b *backend) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.hits)
}

type env struct {
	h    *Handler
	c    client.Client
	home *backend
}

func homeUser(user string, ready bool) *v1alpha1.User {
	u := &v1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Name: names.User(user), Namespace: testNS},
		Spec:       v1alpha1.UserSpec{Name: user},
	}
	if ready {
		u.Status.Conditions = []metav1.Condition{{Type: v1alpha1.ConditionReady, Status: metav1.ConditionTrue, Reason: "Running"}}
	}
	return u
}

func workspace(name, owner string) *v1alpha1.Workspace {
	return &v1alpha1.Workspace{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNS},
		Spec:       v1alpha1.WorkspaceSpec{Owner: owner, Profile: "default", PowerState: v1alpha1.PowerOn},
	}
}

func newEnv(t *testing.T, mod func(*Options), objs ...client.Object) *env {
	t.Helper()
	b := &backend{}
	b.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b.mu.Lock()
		b.hits = append(b.hits, r.Clone(context.Background()))
		b.mu.Unlock()
		if r.Header.Get("Upgrade") != "" {
			conn, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			defer func() { _ = conn.Close() }()
			_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSet-Cookie: kaw_csrf=ws\r\n\r\n")
			_ = rw.Flush()
			line, _ := rw.ReadString('\n')
			_, _ = rw.WriteString("echo " + line)
			_ = rw.Flush()
			return
		}
		for _, c := range []string{"kaw_csrf=fixed; Path=/", "KAW_CSRF=fixed", "__Host-kaw_csrf=fixed; Secure", " kaw_x =1", "theme=dark"} {
			w.Header().Add("Set-Cookie", c)
		}
		_, _ = io.WriteString(w, "home of "+r.Host)
	}))
	t.Cleanup(b.Close)
	cfg, err := config.Parse([]byte(testConfig))
	if err != nil {
		t.Fatal(err)
	}
	scheme, err := v1alpha1.Scheme()
	if err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).Build()
	target, err := url.Parse(b.URL)
	if err != nil {
		t.Fatal(err)
	}
	o := Options{
		Namespace: testNS, Config: cfg, TrustedCIDRs: []string{"192.0.2.0/24", "127.0.0.1/32"},
		Client: c, Users: c, Home: func(string) *url.URL { return target },
	}
	if mod != nil {
		mod(&o)
	}
	h, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	return &env{h: h, c: c, home: b}
}

// do sends a request as alice from a trusted address. An empty header value removes it.
func (e *env) do(method, target, body string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Remote-User", "alice")
	for i := 0; i < len(headers); i += 2 {
		if headers[i+1] == "" {
			req.Header.Del(headers[i])
		} else {
			req.Header.Set(headers[i], headers[i+1])
		}
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

// change sends a changing API request with a valid token.
func (e *env) change(method, path, body string, headers ...string) *httptest.ResponseRecorder {
	const token = "0123456789012345678901234567890123456789012"
	return e.do(method, "/.kaw/api/v1/"+path, body, append([]string{
		"Cookie", "kaw_csrf=" + token, "X-Kaw-CSRF", token, "Origin", "http://example.com",
	}, headers...)...)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func expect(t *testing.T, rec *httptest.ResponseRecorder, status int, contains ...string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, want %d: %s", rec.Code, status, rec.Body)
	}
	for _, s := range contains {
		if !strings.Contains(rec.Body.String(), s) {
			t.Errorf("body misses %q: %s", s, rec.Body)
		}
	}
}

func TestNeedsTrustedCIDRs(t *testing.T) {
	cfg := &config.Config{}
	c := fake.NewClientBuilder().Build()
	for _, cidrs := range [][]string{nil, {}, {""}, {"10.0.0.1"}, {"10.0.0.0/8", "nonsense"}} {
		if _, err := New(Options{Namespace: testNS, Config: cfg, Client: c, Users: c, TrustedCIDRs: cidrs}); err == nil {
			t.Errorf("%v accepted", cidrs)
		}
	}
	if err := Run(t.Context(), nil, Options{Namespace: testNS, Config: cfg}, ":0", ":0"); err == nil || !strings.Contains(err.Error(), "trusted") {
		t.Error("run:", err)
	}
}

func TestIdentity(t *testing.T) {
	e := newEnv(t, func(o *Options) { o.RequiredGroups = []string{"agents", "admins"} }, homeUser("alice", true))
	group := []string{"Remote-Groups", "users, agents"}
	expect(t, e.do("GET", "/", "", group...), 200)
	expect(t, e.do("GET", "/", "", "Remote-Groups", "admins"), 200)
	for name, tc := range map[string]struct {
		status  int
		headers []string
	}{
		"no user":        {401, append([]string{"Remote-User", ""}, group...)},
		"blank user":     {401, append([]string{"Remote-User", "  "}, group...)},
		"long user":      {401, append([]string{"Remote-User", strings.Repeat("a", 254)}, group...)},
		"no group":       {403, nil},
		"blank group":    {403, []string{"Remote-Groups", " ,"}},
		"other group":    {403, []string{"Remote-Groups", "agents2,xagents"}},
		"other header":   {403, []string{"X-Groups", "agents"}},
		"underscore one": {401, append([]string{"Remote-User", "", "Remote_User", "alice"}, group...)},
	} {
		for _, path := range []string{"/", "/.kaw/api/v1/me"} {
			if rec := e.do("GET", path, "", tc.headers...); rec.Code != tc.status {
				t.Errorf("%s %s: %d, want %d", name, path, rec.Code, tc.status)
			}
		}
	}
	// Two values: the proxy appended to what the client sent.
	for _, header := range []string{"Remote-User", "Remote-Groups"} {
		req := httptest.NewRequest("GET", "/.kaw/api/v1/me", nil)
		req.Header.Set("Remote-User", "alice")
		req.Header.Set("Remote-Groups", "agents")
		req.Header.Add(header, "agents")
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code != 401 && rec.Code != 403 {
			t.Errorf("two %s: %d", header, rec.Code)
		}
	}
	// Identity headers count from trusted addresses only.
	for remote, status := range map[string]int{
		"192.0.2.200:1": 200, "[::ffff:192.0.2.1]:1": 200, "198.51.100.1:1": 403, "[2001:db8::1]:1": 403, "junk": 403,
	} {
		req := httptest.NewRequest("GET", "/", nil)
		req.RemoteAddr = remote
		req.Header.Set("Remote-User", "alice")
		req.Header.Set("Remote-Groups", "agents")
		// Forwarding headers do not move the address.
		req.Header.Set("X-Forwarded-For", "192.0.2.1")
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Errorf("%s: %d, want %d", remote, rec.Code, status)
		}
	}
}

func TestSignInCreatesUserAndWaits(t *testing.T) {
	e := newEnv(t, nil)
	rec := e.do("GET", "/", "", "Accept", "text/html")
	expect(t, rec, 200, `http-equiv="refresh"`)
	u := &v1alpha1.User{}
	if err := e.c.Get(t.Context(), client.ObjectKey{Namespace: testNS, Name: names.User("alice")}, u); err != nil || u.Spec.Name != "alice" {
		t.Fatal(u, err)
	}
	for _, h := range [][]string{
		{"Accept", "application/json"},
		{"Sec-Fetch-Mode", "cors", "Accept", "text/html"},
		{"Upgrade", "websocket", "Connection", "Upgrade", "Origin", "http://example.com"},
	} {
		rec := e.do("GET", "/x", "", h...)
		if rec.Code != 503 || rec.Header().Get("Retry-After") == "" {
			t.Errorf("%v: %d", h, rec.Code)
		}
	}
	expect(t, e.do("GET", "/", "", "Sec-Fetch-Mode", "navigate", "Sec-Fetch-Dest", "document"), 200, "Starting")
	if e.home.count() != 0 {
		t.Error("proxied before ready")
	}

	// A User of another name in this one's place gets nothing.
	other := homeUser("mallory", true)
	other.Name = names.User("bob")
	e = newEnv(t, nil, other)
	expect(t, e.do("GET", "/", "", "Remote-User", "bob"), 403, "collides")
}

func TestHomeServerNeverSeesCredentials(t *testing.T) {
	e := newEnv(t, func(o *Options) { o.UserHeader, o.GroupsHeader = "X-Auth-User", "X-Auth-Groups" }, homeUser("alice", true))
	req := httptest.NewRequest("GET", "http://kaw.example.com/h/x?y=1", nil)
	for _, name := range []string{
		"Cookie", "cookie", "Authorization", "AUTHORIZATION", "Proxy-Authorization", "Remote-User", "remote-groups",
		"Remote-Email", "REMOTE_USER", "Remote_Name", "X-Auth-User", "x-auth-groups", "X_Auth_User",
	} {
		req.Header[name] = []string{"secret"}
	}
	// The one identity that counts, in the spelling the server gives it.
	req.Header.Set("X-Auth-User", "alice")
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Keep", "yes")
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	expect(t, rec, 200, "home of kaw.example.com")

	got := e.home.last(t)
	for name, v := range got.Header {
		l := strings.ReplaceAll(strings.ToLower(name), "_", "-")
		if strings.HasPrefix(l, "remote-") || strings.HasPrefix(l, "x-auth-") || strings.Contains(l, "authorization") || l == "cookie" {
			t.Errorf("forwarded %s: %v", name, v)
		}
	}
	if got.Host != "kaw.example.com" || got.Header.Get("X-Forwarded-Proto") != "https" || got.Header.Get("X-Keep") != "yes" ||
		got.URL.Path != "/h/x" || got.URL.RawQuery != "y=1" {
		t.Error(got.Host, got.URL, got.Header)
	}
	if c := rec.Header().Values("Set-Cookie"); len(c) != 1 || c[0] != "theme=dark" {
		t.Error("cookies:", c)
	}
	if v := rec.Header().Values("X-Content-Type-Options"); len(v) != 1 || v[0] != "nosniff" {
		t.Error("nosniff:", v)
	}
}

// send writes a request line as it is: no client tidies the path.
func send(t *testing.T, addr, request string) (*http.Response, *bufio.Reader, net.Conn) {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, request); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(conn)
	res, err := http.ReadResponse(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	return res, r, conn
}

func TestOwnPathsNeverReachTheHomeServer(t *testing.T) {
	e := newEnv(t, nil, homeUser("alice", true))
	s := httptest.NewServer(e.h)
	defer s.Close()
	addr := s.Listener.Addr().String()
	for _, path := range []string{
		"/.kaw", "/.kaw/", "/.kaw/api/v1/nothing", "/.kaw/other", "//.kaw/api/v1/me", "/.kaw//api/v1/me", "/.kaw/api/v1//me",
		"/x/../.kaw/api/v1/me", "/./.kaw/api/v1/me", "/.kaw/api/v1/../../x", "/.kaw/api/v1/%2e%2e/%2e%2e/x", "/.kaw/api/v1/..%2f..%2fx",
		"/%2ekaw/api/v1/me", "/%2Ekaw/x", "/.kaw%2fapi/v1/me", "/x%2f..%2f.kaw/y", "/x/%2e%2e/.kaw", "/x\\.kaw\\y", "/x%5c.kaw",
		"/.KAW/api/v1/me", "/a/b/.kaw/c", "http://other.example.com/.kaw/x",
	} {
		res, _, _ := send(t, addr, "GET "+path+" HTTP/1.1\r\nHost: example.com\r\nRemote-User: alice\r\n\r\n")
		body, _ := io.ReadAll(res.Body)
		if res.StatusCode != 404 || !strings.Contains(string(body), codeNotFound) {
			t.Errorf("%s: %d %s", path, res.StatusCode, body)
		}
	}
	if e.home.count() != 0 {
		t.Fatal("reached the home server:", e.home.last(t).URL)
	}
	// Look-alikes are the home server's business.
	for _, path := range []string{"/kaw", "/.kawa/x", "/x.kaw", "/?p=/.kaw/"} {
		res, _, _ := send(t, addr, "GET "+path+" HTTP/1.1\r\nHost: example.com\r\nRemote-User: alice\r\n\r\n")
		if res.StatusCode != 200 {
			t.Errorf("%s: %d", path, res.StatusCode)
		}
	}
}

func TestWebSocket(t *testing.T) {
	e := newEnv(t, nil, homeUser("alice", true))
	s := httptest.NewServer(e.h)
	defer s.Close()
	upgrade := func(origin string) (*http.Response, *bufio.Reader, net.Conn) {
		if origin != "" {
			origin = "Origin: " + origin + "\r\n"
		}
		return send(t, s.Listener.Addr().String(), "GET /ws HTTP/1.1\r\nHost: kaw.example.com\r\nRemote-User: alice\r\nCookie: a=b\r\n"+
			origin+"Connection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	}
	for _, origin := range []string{"", "https://evil.example.com", "null", "https://kaw.example.com.evil.com"} {
		if res, _, _ := upgrade(origin); res.StatusCode != 403 {
			t.Errorf("origin %q: %d", origin, res.StatusCode)
		}
	}
	if e.home.count() != 0 {
		t.Fatal("upgrade from another origin reached the home server")
	}
	res, r, conn := upgrade("https://kaw.example.com")
	if res.StatusCode != 101 || res.Header.Get("Set-Cookie") != "" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal(res.Status, res.Header)
	}
	if _, err := io.WriteString(conn, "hello\n"); err != nil {
		t.Fatal(err)
	}
	if line, err := r.ReadString('\n'); err != nil || line != "echo hello\n" {
		t.Fatal(line, err)
	}
	if e.home.last(t).Header.Get("Cookie") != "" {
		t.Error("cookie forwarded on upgrade")
	}
}

func TestChangesThroughTheProxyNeedSameOrigin(t *testing.T) {
	e := newEnv(t, nil, homeUser("alice", true))
	for _, h := range [][]string{nil, {"Origin", "http://evil.example.com"}, {"Sec-Fetch-Site", "cross-site", "Origin", "http://example.com"}, {"Sec-Fetch-Site", "same-site"}} {
		if rec := e.do("POST", "/api/files", "x", h...); rec.Code != 403 {
			t.Errorf("%v: %d", h, rec.Code)
		}
	}
	if e.home.count() != 0 {
		t.Fatal("forged request reached the home server")
	}
	expect(t, e.do("POST", "/api/files", "x", "Sec-Fetch-Site", "same-origin"), 200)
	expect(t, e.do("POST", "/api/files", "x", "Origin", "http://example.com"), 200)
}

func TestCSRF(t *testing.T) {
	e := newEnv(t, nil, homeUser("alice", true), workspace("mine", "alice"))
	rec := e.do("GET", "/.kaw/api/v1/me", "")
	var me struct{ Name, CSRF string }
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil || me.Name != "alice" || len(me.CSRF) != 43 {
		t.Fatal(rec.Body, err)
	}
	c := rec.Result().Cookies()[0]
	if c.Name != "kaw_csrf" || c.Value != me.CSRF || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
		t.Error(c)
	}
	// The same token for the next tab.
	expect(t, e.do("GET", "/.kaw/api/v1/me", "", "Cookie", "kaw_csrf="+me.CSRF), 200, me.CSRF)

	good := []string{"Cookie", "kaw_csrf=" + me.CSRF, "X-Kaw-CSRF", me.CSRF, "Origin", "http://example.com"}
	for name, override := range map[string][]string{
		"no header": {"X-Kaw-CSRF", ""}, "wrong header": {"X-Kaw-CSRF", "x"}, "no cookie": {"Cookie", ""},
		"empty both": {"X-Kaw-CSRF", "", "Cookie", "kaw_csrf="}, "no origin": {"Origin", ""},
		"other origin": {"Origin", "http://evil.example.com"}, "cross-site": {"Sec-Fetch-Site", "cross-site"},
	} {
		for _, req := range [][3]string{{"POST", "workspaces", `{"name":"new"}`}, {"PATCH", "workspaces/mine", `{"powerState":"Off"}`}, {"DELETE", "workspaces/mine", ""}} {
			rec := e.do(req[0], "/.kaw/api/v1/"+req[1], req[2], append(append([]string{}, good...), override...)...)
			if rec.Code != 403 || !strings.Contains(rec.Body.String(), codeForbidden) {
				t.Errorf("%s %s: %d %s", name, req[0], rec.Code, rec.Body)
			}
		}
	}
	var all v1alpha1.WorkspaceList
	if err := e.c.List(t.Context(), &all); err != nil || len(all.Items) != 1 || all.Items[0].Spec.PowerState != v1alpha1.PowerOn {
		t.Fatal("changed anyway", all.Items, err)
	}
}

func TestAPILifecycle(t *testing.T) {
	e := newEnv(t, nil, homeUser("alice", false))
	// The API answers before the home server is ready.
	expect(t, e.do("GET", "/.kaw/api/v1/options", ""), 200, `"name":"default","storage":"2Gi"`, `"name":"deepseek","hosts":["api.deepseek.com"]`)
	if strings.Contains(e.do("GET", "/.kaw/api/v1/options", "").Body.String(), "open-model") {
		t.Error("secret name in options")
	}
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces", ""), 200, `{"workspaces":[]}`)
	expect(t, e.change("POST", "workspaces", `{"name":"demo","repository":{"url":"https://github.com/a/b","ref":"main"},"grants":["deepseek"]}`),
		201, `"name":"demo"`, `"profile":"default"`, `"storage":"2Gi"`, `"ref":"main"`)
	ws := &v1alpha1.Workspace{}
	key := client.ObjectKey{Namespace: testNS, Name: names.Object("demo", "alice")}
	if err := e.c.Get(t.Context(), key, ws); err != nil || ws.Spec.Owner != "alice" {
		t.Fatal(ws.Spec, err)
	}
	expect(t, e.change("POST", "workspaces", `{"name":"demo"}`), 409, codeConflict)
	expect(t, e.change("PATCH", "workspaces/demo", `{"powerState":"Off"}`), 200, `"powerState":"Off"`)
	expect(t, e.change("PATCH", "workspaces/demo", `{"powerState":"On","storage":"3Gi","grants":[]}`), 200, `"powerState":"On"`, `"storage":"3Gi"`, `"grants":[]`)
	expect(t, e.change("PATCH", "workspaces/demo", `{}`), 200, `"storage":"3Gi"`)
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/demo", ""), 200, `"storage":"3Gi"`)
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces", ""), 200, `"name":"demo"`)
	expect(t, e.change("DELETE", "workspaces/demo", ""), 202, `"volume":"`+names.Volume(key.Name)+`"`)
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/demo", ""), 404, codeNotFound)
	expect(t, e.do("PUT", "/.kaw/api/v1/workspaces/demo", ""), 405)
}

func TestOthersWorkspacesLookMissing(t *testing.T) {
	e := newEnv(t, nil, homeUser("alice", true), workspace("theirs", "bob"))
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces", ""), 200, `{"workspaces":[]}`)
	// Whatever is asked, also with a body that would be refused.
	for _, req := range [][2]string{
		{"GET", ""}, {"DELETE", ""}, {"PATCH", `{"powerState":"Off"}`}, {"PATCH", `{"storage":"1Ki"}`},
		{"PATCH", `{"grants":["nope"]}`}, {"PATCH", `{"owner":"alice"}`}, {"PATCH", `not json`},
	} {
		theirs := e.change(req[0], "workspaces/theirs", req[1])
		missing := e.change(req[0], "workspaces/absent", req[1])
		if theirs.Code != 404 || theirs.Code != missing.Code || theirs.Body.String() != missing.Body.String() {
			t.Errorf("%v: %d %s / %d %s", req, theirs.Code, theirs.Body, missing.Code, missing.Body)
		}
	}
	ws := &v1alpha1.Workspace{}
	if err := e.c.Get(t.Context(), client.ObjectKey{Namespace: testNS, Name: "theirs"}, ws); err != nil || ws.Spec.Owner != "bob" || ws.Spec.PowerState != v1alpha1.PowerOn {
		t.Fatal("changed", ws.Spec, err)
	}
	// Not even the name shows as taken.
	expect(t, e.change("POST", "workspaces", `{"name":"theirs"}`), 201)
}

func TestRequestBodies(t *testing.T) {
	e := newEnv(t, nil, homeUser("alice", true), workspace("mine", "alice"))
	for name, body := range map[string]string{
		"owner":         `{"name":"a","owner":"bob"}`,
		"owner, cased":  `{"name":"a","Owner":"bob"}`,
		"spec":          `{"name":"a","spec":{"owner":"bob"}}`,
		"unknown":       `{"name":"a","powerState":"Off"}`,
		"unknown below": `{"name":"a","repository":{"url":"https://github.com/a/b","token":"x"}}`,
		"trailing":      `{"name":"a"}{"name":"b"}`,
		"garbage after": `{"name":"a"} x`,
		"not json":      `name=a`,
		"empty":         ``,
		"array":         `[]`,
		"no name":       `{}`,
		"bad name":      `{"name":"A_b"}`,
		"proxy name":    `{"name":"a-proxy"}`,
		"home name":     `{"name":"home-` + names.User("bob") + `"}`,
		"profile":       `{"name":"a","profile":"big"}`,
		"grant":         `{"name":"a","grants":["nope"]}`,
		"storage":       `{"name":"a","storage":"lots"}`,
		"scheme":        `{"name":"a","repository":{"url":"file:///etc/x"}}`,
		"host":          `{"name":"a","repository":{"url":"https://git.example.org/a/b"}}`,
	} {
		if rec := e.change("POST", "workspaces", body); rec.Code != 400 || !strings.Contains(rec.Body.String(), codeInvalid) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	for name, body := range map[string]string{
		"owner": `{"owner":"bob"}`, "name": `{"name":"b"}`, "power": `{"powerState":"Maybe"}`, "grant": `{"grants":["nope"]}`, "storage": `{"storage":"-1"}`,
	} {
		if rec := e.change("PATCH", "workspaces/mine", body); rec.Code != 400 {
			t.Errorf("patch %s: %d %s", name, rec.Code, rec.Body)
		}
	}
	big := `{"name":"a","profile":"` + strings.Repeat("x", maxBody) + `"}`
	expect(t, e.change("POST", "workspaces", big), 413, codeInvalid)
	expect(t, e.change("PATCH", "workspaces/mine", `{"storage":"`+strings.Repeat("1", maxBody)+`"}`), 413, codeInvalid)
	var all v1alpha1.WorkspaceList
	if err := e.c.List(t.Context(), &all); err != nil || len(all.Items) != 1 || all.Items[0].Spec.Owner != "alice" {
		t.Fatal(all.Items, err)
	}
}

// As at create: without the repository's host the workspace would be stuck in Error.
func TestPatchKeepsRepositoryHost(t *testing.T) {
	e := newEnv(t, nil, homeUser("alice", true))
	expect(t, e.change("POST", "workspaces", `{"name":"demo","repository":{"url":"https://api.deepseek.com/a/b"},"grants":["deepseek"]}`), 201)
	expect(t, e.change("PATCH", "workspaces/demo", `{"grants":[]}`), 400, codeInvalid, "repository")
	expect(t, e.change("PATCH", "workspaces/demo", `{"grants":["deepseek"]}`), 200)
}

// Budgets are the administrator's: a user sees cost and budget and sets neither.
func TestBudgetIsShownNotTaken(t *testing.T) {
	ws := workspace("mine", "alice")
	ws.Status.Cost = &v1alpha1.Cost{Spend: "0.25", Budget: "5"}
	e := newEnv(t, nil, homeUser("alice", true), ws)
	expect(t, e.do("GET", "/.kaw/api/v1/workspaces/mine", ""), 200, `"cost":{"spend":"0.25","budget":"5"}`)
	expect(t, e.change("POST", "workspaces", `{"name":"a","budget":"100"}`), 400, codeInvalid, "budget")
	expect(t, e.change("PATCH", "workspaces/mine", `{"budget":"100"}`), 400, codeInvalid, "budget")
	expect(t, e.change("PATCH", "workspaces/mine", `{"powerState":"Off","budget":"100"}`), 400, codeInvalid)
	got := &v1alpha1.Workspace{}
	if err := e.c.Get(t.Context(), client.ObjectKey{Namespace: testNS, Name: "mine"}, got); err != nil || got.Spec.Budget != "" || got.Spec.PowerState != v1alpha1.PowerOn {
		t.Error("changed", got.Spec, err)
	}
}

func TestMeShowsTheUsersCost(t *testing.T) {
	u := homeUser("alice", true)
	u.Status.Cost = &v1alpha1.Cost{Spend: "1.5", Budget: "20"}
	expect(t, newEnv(t, nil, u).do("GET", "/.kaw/api/v1/me", ""), 200, `"cost":{"spend":"1.5","budget":"20"}`)

	// Without cost tracking there is no field.
	rec := newEnv(t, nil, homeUser("alice", true)).do("GET", "/.kaw/api/v1/me", "")
	if expect(t, rec, 200); strings.Contains(rec.Body.String(), "cost") {
		t.Error(rec.Body)
	}
}

func TestShrinkingIsRefusedInPlainWords(t *testing.T) {
	ws := workspace("demo", "alice")
	e := newEnv(t, nil, homeUser("alice", true), ws)
	// Without its own size a workspace has the profile's.
	expect(t, e.change("PATCH", "workspaces/demo", `{"storage":"1Gi"}`), 400, "storage can only grow")
	expect(t, e.change("PATCH", "workspaces/demo", `{"storage":"3Gi"}`), 200, `"storage":"3Gi"`)
}

// A list of blanks, as from a stray comma in the values, must not let everyone in.
func TestBlankRequiredGroup(t *testing.T) {
	e := newEnv(t, func(o *Options) { o.RequiredGroups = []string{"", ""} }, homeUser("alice", true))
	expect(t, e.do("GET", "/", "", "Remote-Groups", ""), 403)
	expect(t, e.do("GET", "/", "", "Remote-Groups", "agents"), 403)
}
