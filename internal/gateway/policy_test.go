// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
)

func hashOf(script string) string {
	sum := sha256.Sum256([]byte(script))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

// served is a gateway whose home server answers every request with handle.
func served(t *testing.T, handle http.HandlerFunc) *env {
	t.Helper()
	s := httptest.NewServer(handle)
	t.Cleanup(s.Close)
	target, err := url.Parse(s.URL)
	must(t, err)
	return newEnv(t, func(o *Options) {
		o.Home = func(string) *url.URL { return target }
		o.Config.Home.PublicHost = "kaw.example.com"
	}, homeUser("alice", true))
}

func page(body string, headers ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		for i := 0; i < len(headers); i += 2 {
			w.Header().Add(headers[i], headers[i+1])
		}
		_, _ = io.WriteString(w, body)
	}
}

// directive is the sources of one directive of the only policy of a response.
func directive(t *testing.T, rec *httptest.ResponseRecorder, name string) []string {
	t.Helper()
	p := rec.Header().Values("Content-Security-Policy")
	if len(p) != 1 {
		t.Fatalf("%d policies: %q", len(p), p)
	}
	for d := range strings.SplitSeq(p[0], ";") {
		if f := strings.Fields(d); len(f) > 0 && f[0] == name {
			return f[1:]
		}
	}
	return nil
}

func scripts(t *testing.T, rec *httptest.ResponseRecorder, inline ...string) {
	t.Helper()
	want := []string{"'self'", "'unsafe-eval'"}
	for _, s := range inline {
		want = append(want, hashOf(s))
	}
	want = append(want, mermaidFrameScript)
	if got := directive(t, rec, "script-src"); !slices.Equal(got, want) {
		t.Errorf("script-src %v, want %v", got, want)
	}
}

func TestPolicyHashesThePagesScripts(t *testing.T) {
	const body = `<!doctype html><head><script src="/a.js"></script><!-- <script>comment()</script> -->
<script>window.a="<\/x> &amp;"</script></head><body><SCRIPT type="module">b()` + "\r\n" + `c()</SCRIPT></body>`
	e := served(t, page(body, "ETag", `W/"1"`, "Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT", "Referrer-Policy", "unsafe-url", "X-Content-Type-Options", "nosniff"))
	rec := e.do("GET", "/", "")
	expect(t, rec, 200)
	if rec.Body.String() != body {
		t.Error("the body changed:", rec.Body)
	}
	// As the browser sees them: line ends become newlines, entities stay.
	scripts(t, rec, `window.a="<\/x> &amp;"`, "b()\nc()")
	for name, want := range map[string]string{
		"default-src": "'self'", "img-src": "'self' data: blob:", "object-src": "'none'", "base-uri": "'none'",
		"frame-src": "data: blob:", "frame-ancestors": "'none'", "form-action": "'self'",
		"connect-src": "'self' data: blob: wss://kaw.example.com", "style-src": "'self' 'unsafe-inline'",
		"font-src": "'self' data:", "media-src": "'self' data: blob:", "worker-src": "'self' blob:",
	} {
		if got := strings.Join(directive(t, rec, name), " "); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	for name, want := range map[string]string{"Referrer-Policy": "same-origin", "X-Content-Type-Options": "nosniff", "Cache-Control": "no-store", "ETag": "", "Last-Modified": ""} {
		if got := rec.Header().Values(name); strings.Join(got, ",") != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

func TestPolicyWithoutScripts(t *testing.T) {
	rec := served(t, page("<!doctype html><p>hi")).do("GET", "/", "")
	expect(t, rec, 200)
	scripts(t, rec)
}

func TestPolicyOfCompressedPages(t *testing.T) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	_, _ = io.WriteString(z, "<script>a()</script>")
	must(t, z.Close())
	e := served(t, page(b.String(), "Content-Encoding", "gzip"))
	rec := e.do("GET", "/", "", "Accept-Encoding", "gzip")
	expect(t, rec, 200)
	scripts(t, rec, "a()")
	if rec.Body.String() != b.String() || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Error("the body changed")
	}
	// An encoding the gateway can't read has no policy that fits.
	rec = served(t, page("xx", "Content-Encoding", "br")).do("GET", "/", "")
	expect(t, rec, 502)
}

func TestPolicyFailsClosed(t *testing.T) {
	big := "<script>a()</script>" + strings.Repeat(" ", maxPage)
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	_, _ = io.WriteString(z, big)
	must(t, z.Close())
	for name, h := range map[string]http.HandlerFunc{
		"too large":        page(big),
		"large unpacked":   page(b.String(), "Content-Encoding", "gzip"),
		"not UTF-8":        page("<script>\xff</script>"),
		"truncated gzip":   page(b.String()[:20], "Content-Encoding", "gzip"),
		"cut off upstream": page("<script>", "Content-Length", "100"),
	} {
		e := served(t, h)
		rec := e.do("GET", "/", "", "Accept", "text/html", "Accept-Encoding", "gzip")
		if rec.Code != 502 || strings.Contains(rec.Body.String(), "a()") {
			t.Errorf("%s: %d %.80s", name, rec.Code, rec.Body)
		}
		scripts(t, rec)
		// Not the waiting page, which would reload forever.
		if strings.Contains(rec.Body.String(), "refresh") {
			t.Errorf("%s: reloads", name)
		}
	}
}

func TestPolicyOfPagesAskedForAnew(t *testing.T) {
	var got http.Header
	e := served(t, func(w http.ResponseWriter, r *http.Request) {
		got = r.Header
		page("<p>")(w, r)
	})
	conditional := []string{"If-None-Match", `"1"`, "If-Modified-Since", "Mon, 02 Jan 2006 15:04:05 GMT", "Range", "bytes=0-1", "If-Range", `"1"`, "Accept-Encoding", "br, gzip"}
	for _, kind := range [][]string{{"Sec-Fetch-Mode", "navigate"}, {"Accept", "text/html,*/*"}} {
		e.do("GET", "/", "", append(conditional, kind...)...)
		if got.Get("If-None-Match")+got.Get("If-Modified-Since")+got.Get("Range")+got.Get("If-Range") != "" || got.Get("Accept-Encoding") != "identity" {
			t.Error(kind, got)
		}
	}
	// Scripts and pictures stay cacheable and compressed.
	e.do("GET", "/a.js", "", append(conditional, "Accept", "*/*")...)
	if got.Get("If-None-Match") == "" || got.Get("Accept-Encoding") != "br, gzip" {
		t.Error(got)
	}
}

// A 304 or a HEAD has no body to hash. A new policy on a 304 would replace the stored one,
// which belongs to the stored body.
func TestPolicyWithoutABody(t *testing.T) {
	e := served(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("ETag", `"1"`)
		w.WriteHeader(http.StatusNotModified)
	})
	rec := e.do("GET", "/", "")
	expect(t, rec, 304)
	if v := rec.Header().Values("Content-Security-Policy"); len(v) != 0 {
		t.Error("policy on a 304:", v)
	}

	e = served(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Length", strconv.Itoa(2*maxPage))
	})
	rec = e.do("HEAD", "/", "")
	expect(t, rec, 200)
	scripts(t, rec)
}

func TestPolicyOfOtherContent(t *testing.T) {
	big := strings.Repeat("x", 2*maxPage)
	for name, headers := range map[string][]string{
		"script":   {"Content-Type", "application/javascript"},
		"download": {"Content-Type", "text/html", "Content-Disposition", `attachment; filename="a.html"`},
	} {
		e := served(t, func(w http.ResponseWriter, _ *http.Request) {
			for i := 0; i < len(headers); i += 2 {
				w.Header().Set(headers[i], headers[i+1])
			}
			w.Header().Set("ETag", `"1"`)
			_, _ = io.WriteString(w, big)
		})
		rec := e.do("GET", "/", "")
		expect(t, rec, 200)
		scripts(t, rec)
		if rec.Body.Len() != len(big) || rec.Header().Get("ETag") != `"1"` {
			t.Error(name, rec.Body.Len(), rec.Header())
		}
	}
}

// The home server's own, stricter policy stays. form-action is left out beside it: a sign-in
// page without it redirects its form to the client, which the directive would block.
func TestPolicyBesideTheHomeServersOwn(t *testing.T) {
	const own = "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'"
	rec := served(t, page("<form method=post>", "Content-Security-Policy", own)).do("GET", "/oauth/authorize", "")
	p := rec.Header().Values("Content-Security-Policy")
	if len(p) != 2 || p[0] != own {
		t.Fatalf("policies: %q", p)
	}
	if strings.Contains(p[1], "form-action") || !strings.Contains(p[1], "default-src 'self'") {
		t.Error(p[1])
	}
}

func TestPolicyOfTheGatewaysOwnPages(t *testing.T) {
	e := newEnv(t, nil, homeUser("alice", false))
	rec := e.do("GET", "/", "", "Accept", "text/html")
	expect(t, rec, 200, "Starting your home server")
	scripts(t, rec)
	if rec.Header().Get("Referrer-Policy") != "same-origin" {
		t.Error(rec.Header())
	}
	// Without a public host there is no origin to add.
	if got := strings.Join(directive(t, rec, "connect-src"), " "); got != "'self' data: blob:" {
		t.Error(got)
	}
	rec = e.do("GET", "/", "", "Remote-User", "")
	if rec.Header().Get("Referrer-Policy") != "same-origin" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error(rec.Header())
	}
}

// A home server the cluster has no room for says so, as text.
func TestWaitingPageSaysWhatThereIsNoRoomFor(t *testing.T) {
	u := homeUser("alice", false)
	u.Status.Phase, u.Status.Message = v1alpha1.PhaseStarting, "There is no room <for> it."
	rec := newEnv(t, nil, u).do("GET", "/", "", "Accept", "text/html")
	expect(t, rec, 200, "Your home server is waiting for room")
	if body := rec.Body.String(); !strings.Contains(body, "There is no room &lt;for&gt; it.") || strings.Contains(body, "takes a minute") {
		t.Error(body)
	}
}
