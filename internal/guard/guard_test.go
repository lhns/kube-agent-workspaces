// SPDX-License-Identifier: Apache-2.0

package guard

import (
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestDenied(t *testing.T) {
	for _, h := range []string{"127.0.0.1", "0.0.0.0", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.1.1", "192.0.0.192", "168.63.129.16",
		"[::1]", "[::]", "[::ffff:10.1.2.3]", "[::ffff:127.0.0.1]", "[64:ff9b::a00:1]", "[64:ff9b:1::1]", "[fd00::1]", "[fe80::1]", "localhost"} {
		if _, err := Client(nil).Get("https://" + h + "/"); !errors.Is(err, ErrPrivate) {
			t.Errorf("%s: %v", h, err)
		}
	}
	if _, err := Client(nil).Get("https://1.1.1.1:8443/"); !errors.Is(err, ErrPrivate) {
		t.Errorf("port: %v", err)
	}
}

// A proxy from the environment would make the request in our place, to any address.
func TestNoProxyFromEnvironment(t *testing.T) {
	if Client(nil).Transport.(*http.Transport).Proxy != nil {
		t.Error("the client takes a proxy")
	}
}

func TestListedAndRedirects(t *testing.T) {
	inside := false
	inner := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { inside = true }))
	defer inner.Close()
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/away":
			http.Redirect(w, r, inner.URL, http.StatusFound)
		case "/plain":
			http.Redirect(w, r, "http://"+r.Host+"/here", http.StatusFound)
		case "/around":
			http.Redirect(w, r, "/around", http.StatusFound)
		case "/near":
			http.Redirect(w, r, "/here", http.StatusMovedPermanently)
		}
	}))
	defer s.Close()
	roots := x509.NewCertPool()
	roots.AddCert(s.Certificate())
	c := Client(roots, netip.MustParseAddrPort(s.Listener.Addr().String()))
	for path, want := range map[string]int{"/near": 200, "/away": 302, "/plain": 302, "/around": 302} {
		r, err := c.Get(s.URL + path)
		if err != nil || r.StatusCode != want {
			t.Errorf("%s: %v %v", path, r, err)
		}
	}
	if inside {
		t.Error("a redirect to another server was followed")
	}
	// The listed address, not the host: another port of it stays refused.
	_, port, _ := net.SplitHostPort(inner.Listener.Addr().String())
	if _, err := c.Get("https://127.0.0.1:" + port); !errors.Is(err, ErrPrivate) {
		t.Errorf("same address, other port: %v", err)
	}
}
