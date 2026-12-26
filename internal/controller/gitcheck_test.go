// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/config"
)

// privateServer serves TLS as "localhost" with a CA of its own, and returns its port and the CA.
func privateServer(t *testing.T, h http.HandlerFunc) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	noErr(t, err)
	cert := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"}, DNSNames: []string{"localhost"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	noErr(t, err)
	s := httptest.NewUnstartedServer(h)
	s.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	s.StartTLS()
	t.Cleanup(s.Close)
	_, port, err := net.SplitHostPort(s.Listener.Addr().String())
	noErr(t, err)
	return port, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func checked(t *testing.T, cfg *config.Config, address string) (int, accounts.GitCheckResponse) {
	t.Helper()
	in := &Intake{Config: cfg, Token: "t"}
	req := httptest.NewRequest(http.MethodPost, accounts.PathGitCheck, strings.NewReader(`{"url":"`+address+`"}`))
	req.Header.Set("Authorization", "Bearer t")
	rec := httptest.NewRecorder()
	in.ServeHTTP(rec, req)
	var out accounts.GitCheckResponse
	if rec.Code == 200 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Code, out
}

func TestGitCheck(t *testing.T) {
	var asked []string
	port, ca := privateServer(t, func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.RequestURI())
		switch strings.Split(r.URL.Path, "/")[1] {
		case "open", "open.git":
			w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
		case "near":
			http.Redirect(w, r, "/open.git/info/refs?service=git-upload-pack", http.StatusMovedPermanently)
		case "away":
			http.Redirect(w, r, "https://Elsewhere.example.org/a/info/refs", http.StatusMovedPermanently)
		case "inside":
			http.Redirect(w, r, "https://10.0.0.1/a/info/refs", http.StatusMovedPermanently)
		case "login":
			w.WriteHeader(http.StatusUnauthorized)
		case "absent":
			w.WriteHeader(http.StatusNotFound)
		case "page":
			_, _ = w.Write([]byte("a web page with a secret"))
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	name := "localhost:" + port
	listed := &config.Config{GitServers: []config.GitServer{{URL: "https://" + name, Addresses: []string{"127.0.0.1"}, CA: ca}}}
	for path, want := range map[string]accounts.GitCheckResponse{
		"open/repo": {State: accounts.GitOpen}, "near": {State: accounts.GitOpen}, "login": {State: accounts.GitLogin},
		"absent": {State: accounts.GitLogin}, "away": {State: accounts.GitMoved, To: "elsewhere.example.org"},
		// An address is not a server's name, so it is not passed on.
		"inside": {State: accounts.GitUnreachable},
		"page":   {State: accounts.GitUnreachable}, "broken": {State: accounts.GitUnreachable},
	} {
		want.Host = "localhost"
		if code, got := checked(t, listed, "https://"+name+"/"+path); code != 200 || got != want {
			t.Errorf("%s: %d %+v, want %+v", path, code, got, want)
		}
	}
	if !slices.Contains(asked, "/open/repo/info/refs?service=git-upload-pack") {
		t.Error("asked", asked)
	}

	// Without the listed address, the same server is out of reach: nothing arrives.
	asked = nil
	for _, cfg := range []*config.Config{
		{GitServers: []config.GitServer{{URL: "https://" + name, CA: ca}}},
		// Another server's address is not this one's.
		{GitServers: []config.GitServer{{URL: "https://localhost", CA: ca}, {URL: "https://git.lan:" + port, Addresses: []string{"127.0.0.1", "::1"}}}},
	} {
		code, got := checked(t, cfg, "https://"+name+"/open/repo")
		// The second isn't listed on this port at all.
		if code == 200 && got.State != accounts.GitPrivate {
			t.Errorf("%d %+v", code, got)
		}
	}
	for _, address := range []string{"https://127.0.0.1:" + port + "/a", "https://localhost/a", "http://" + name + "/a", "https://u:p@" + name + "/a"} {
		if code, got := checked(t, &config.Config{}, address); code != 400 {
			t.Errorf("%s: %d %+v", address, code, got)
		}
	}
	if len(asked) != 0 {
		t.Error("a private server was reached", asked)
	}
}

func noErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// What no longer holds is left out, and never stops the sandbox.
func TestOpenedGitServersOfASandbox(t *testing.T) {
	cfg := &config.Config{
		Home: config.Home{PublicHost: "agents.example.com"},
		GitServers: []config.GitServer{
			{URL: "https://git.lan:3443", Addresses: []string{"192.168.1.2"}},
			{URL: "https://packages.example.org", Addresses: []string{"192.168.1.3"}},
		},
	}
	p := config.Profile{AllowedHosts: []string{"github.com", "packages.example.org"}, VendorHosts: []string{"api.example.net"}}
	grants := []config.Grant{{Name: "g", Hosts: []string{"*.example.io"}}}
	var got []string
	for _, g := range gitServers(cfg, p, grants, []string{
		"codeberg.org", "codeberg.org", "git.lan:3443", "gone.lan:8443", "github.com", "api.example.net", "x.example.io",
		"agents.example.com", "10.0.0.1", "kubernetes.default.svc", "Upper.example.org", "*.org", "packages.example.org",
	}) {
		got = append(got, g.Name())
	}
	// A listed one is opened even where its name is allowed: it needs its address.
	if want := []string{"codeberg.org", "git.lan:3443", "packages.example.org"}; !slices.Equal(got, want) {
		t.Error(got)
	}
}
