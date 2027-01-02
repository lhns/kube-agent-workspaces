// SPDX-License-Identifier: Apache-2.0

// Command front is what a browser reaches in test/second-ui-safety.sh: a stand-in for the
// sign-in proxy (TLS, a cookie for the whole domain) before the real gateway handler on a fake
// cluster. With -naive the sandboxes' host passes everything through and the app has no policy:
// the control, which must leak. With -outside it is the server a sandbox would send data to: it
// remembers what it was asked for, and /hits says what. It speaks TLS, as a browser fetches nothing
// else from a page that does.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/gateway"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

const (
	app   = "app.site.test"
	boxes = "boxes.site.test"
	ns    = "kaw"
)

func main() {
	listen := flag.String("listen", ":443", "listen address")
	web := flag.String("web", "http://web:8080", "the web app's server")
	list := flag.String("boxes", "", "alice's sandboxes as name=address, or name alone for one that is off")
	ids := flag.String("id", "", "print the server ID of this sandbox and stop")
	naive := flag.Bool("naive", false, "the control: no rules")
	beyond := flag.Bool("outside", false, "be the outside")
	old := flag.String("old", "", "sandboxes that are from before the second interface, by name")
	pages := flag.Bool("accounts", false, "with accounts and a little of the controller (standin.go)")
	flag.Parse()
	if *beyond {
		check(serve(*listen, outside()))
	}
	if *ids != "" {
		fmt.Println(names.ServerID(*ids))
		return
	}

	extra := ""
	if *pages {
		extra = fmt.Sprintf("litellm: {service: litellm, workspaceBudget: \"10\", userBudget: \"50\", models: [{name: shared-model, maxOutputTokens: 1000}]}\naccounts: {intake: http://%s, signIn: http://%s}\nkeptDisks: {days: %d}\n"+
			"grants: [{name: registry, hosts: [registry.example.org]}]\n", intakeAddress, intakeAddress, keptDays)
	}
	cfg, err := config.Parse(fmt.Appendf(nil, "profiles:\n  default: {image: img:1, storage: 2Gi, secondUIImage: img:2}\n"+
		"home: {publicHost: home.site.test}\nsecondUI: {host: %s, boxesHost: %s, web: %q}\n%s", app, boxes, *web, extra))
	check(err)
	scheme, err := v1alpha1.Scheme()
	check(err)
	addresses := map[string]*url.URL{}
	objects := []client.Object{&v1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Name: names.User("alice"), Namespace: ns, UID: "alice"},
		Spec:       v1alpha1.UserSpec{Name: "alice"},
	}}
	add := func(name, owner string, on bool) {
		ws := &v1alpha1.Workspace{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, UID: types.UID(name),
				CreationTimestamp: metav1.NewTime(time.Now().Add(-24 * time.Hour))},
			Spec:   v1alpha1.WorkspaceSpec{Owner: owner, Profile: "default", PowerState: v1alpha1.PowerOff},
			Status: v1alpha1.WorkspaceStatus{Phase: v1alpha1.PhaseOff},
		}
		if on {
			ws.Spec.PowerState, ws.Status.Phase = v1alpha1.PowerOn, v1alpha1.PhaseRunning
		}
		if slices.Contains(strings.Split(*old, ","), name) {
			// As the controller says of a running pod from before the second interface.
			ws.Status.Conditions = []metav1.Condition{{Type: v1alpha1.ConditionSecondUI, Status: metav1.ConditionFalse,
				Reason: v1alpha1.ReasonRestartNeeded, LastTransitionTime: metav1.Now()}}
		}
		objects = append(objects, ws)
	}
	for _, entry := range strings.Split(*list, ",") {
		if entry == "" {
			continue
		}
		name, address, on := strings.Cut(entry, "=")
		add(name, "alice", on)
		if on {
			addresses[name], err = url.Parse(address)
			check(err)
		}
	}
	add("bobs", "bob", true)
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).WithStatusSubresource(&v1alpha1.User{}).Build()
	stand := &standin{c: c}
	if *pages {
		stand.run()
	}
	h, err := gateway.New(gateway.Options{
		Namespace: ns, Config: cfg, TrustedCIDRs: []string{"127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"},
		Client: c, Users: c,
		AccountsToken: "t",
		Projects: func(ws *v1alpha1.Workspace) *url.URL {
			return &url.URL{Scheme: "http", Host: intakeAddress, Path: "/report/" + ws.Name}
		},
		Box: func(ws *v1alpha1.Workspace) *url.URL { return boxOf(addresses, names.Plain(ws.Name, ws.Spec.Owner)) },
	})
	check(err)

	var gw http.Handler = h
	if *naive {
		gw = control(h, addresses)
	}
	var mu sync.Mutex
	changes := []string{}
	check(serve(*listen, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login": // signs in for both hosts, as the sign-in proxy's cookie does
			http.SetCookie(w, &http.Cookie{Name: "sso", Value: "alice", Domain: "site.test", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
			_, _ = w.Write([]byte("signed in"))
			return
		case "/_changes": // what the user API was asked to change
			mu.Lock()
			defer mu.Unlock()
			_ = json.NewEncoder(w).Encode(slices.Clone(changes))
			return
		case "/_seed": // ?as=none, one or several
			stand.seed(r.Context(), r.URL.Query().Get("as"))
			return
		case "/_setup": // ?name=SANDBOX, what its helper says of the setup as JSON in the body
			stand.helperSays(w, r)
			return
		case "/_say": // ?name=SANDBOX&state=&code=&text=
			q := r.URL.Query()
			stand.say(q.Get("name"), q.Get("state"), q.Get("code"), q.Get("text"))
			return
		}
		r.Header.Del("Remote-User")
		// Browsers send no cookies with a preflight: the proxy lets it pass.
		if r.Method != http.MethodOptions {
			if c, err := r.Cookie("sso"); err != nil || c.Value != "alice" {
				http.Error(w, "not signed in", http.StatusUnauthorized)
				return
			}
			r.Header.Set("Remote-User", "alice")
		}
		if strings.HasPrefix(r.URL.Path, "/.kaw/") && r.Method != http.MethodGet {
			rec := &status{ResponseWriter: w, code: http.StatusOK}
			gw.ServeHTTP(rec, r)
			mu.Lock()
			defer mu.Unlock()
			changes = append(changes, fmt.Sprintf("%s %s %d", r.Method, r.URL.Path, rec.code))
			return
		}
		gw.ServeHTTP(w, r)
	})))
}

// One made during a test has no server: nothing answers there.
func boxOf(addresses map[string]*url.URL, name string) *url.URL {
	if at := addresses[name]; at != nil {
		return at
	}
	return &url.URL{Scheme: "http", Host: "127.0.0.1:1"}
}

func serve(listen string, h http.Handler) error {
	s := &http.Server{Addr: listen, Handler: h, ReadHeaderTimeout: 10 * time.Second,
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{certificate()}}}
	return s.ListenAndServeTLS("", "")
}

func outside() http.Handler {
	var mu sync.Mutex
	hits := []string{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/hits" {
			_ = json.NewEncoder(w).Encode(hits)
			return
		}
		hits = append(hits, r.URL.RequestURI())
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		_, _ = io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9"/>`)
	})
}

type status struct {
	http.ResponseWriter
	code int
}

func (s *status) WriteHeader(code int) { s.code = code; s.ResponseWriter.WriteHeader(code) }

// control passes everything between the browser and a sandbox, and drops the app's policy.
func control(h http.Handler, addresses map[string]*url.URL) http.Handler {
	var mu sync.Mutex
	tokens := map[string]string{}
	token := func(name string) string {
		mu.Lock()
		defer mu.Unlock()
		if tokens[name] == "" {
			res, err := http.PostForm(addresses[name].JoinPath("oauth/token").String(), url.Values{
				"grant_type":           {"urn:ietf:params:oauth:grant-type:token-exchange"},
				"subject_token":        {"kaw-gateway"},
				"subject_token_type":   {"urn:t3:params:oauth:token-type:environment-bootstrap"},
				"requested_token_type": {"urn:ietf:params:oauth:token-type:access_token"},
			})
			if err == nil {
				var granted struct {
					Token string `json:"access_token"`
				}
				_ = json.NewDecoder(res.Body).Decode(&granted)
				_ = res.Body.Close()
				tokens[name] = granted.Token
			}
		}
		return tokens[name]
	}
	cors := func(h http.Header) {
		h.Set("Access-Control-Allow-Origin", "https://"+app)
		h.Set("Access-Control-Allow-Credentials", "true")
		h.Set("Access-Control-Allow-Headers", "authorization, content-type, range, if-none-match, if-modified-since, b3, traceparent, x-t3-orchestration-protocol")
	}
	pass := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			name, rest, _ := strings.Cut(pr.In.URL.Path[1:], "/")
			pr.SetURL(addresses[name])
			pr.Out.URL.Path, pr.Out.URL.RawPath = "/"+rest, ""
			q := pr.Out.URL.Query()
			q.Del("wsTicket")
			pr.Out.URL.RawQuery = q.Encode()
			pr.SetXForwarded()
			pr.Out.Header.Del("Origin")
			pr.Out.Header.Set("Authorization", "Bearer "+token(name))
		},
		ModifyResponse: func(res *http.Response) error {
			if res.Header.Get("Access-Control-Allow-Origin") != "" || res.StatusCode != http.StatusSwitchingProtocols {
				cors(res.Header)
			}
			return nil
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Host == boxes && r.Method == http.MethodOptions:
			cors(w.Header())
			w.WriteHeader(http.StatusNoContent)
		case r.Host == boxes:
			name, _, _ := strings.Cut(r.URL.Path[1:], "/")
			if addresses[name] == nil {
				http.NotFound(w, r)
				return
			}
			pass.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.Path, "/.kaw/"):
			h.ServeHTTP(w, r)
		default:
			h.ServeHTTP(noPolicy{w}, r)
		}
	})
}

type noPolicy struct{ http.ResponseWriter }

func (w noPolicy) WriteHeader(code int) {
	w.Header().Del("Content-Security-Policy")
	w.ResponseWriter.WriteHeader(code)
}

func certificate() tls.Certificate {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	check(err)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "site.test"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), DNSNames: []string{app, boxes, "home.site.test", "outside"}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	check(err)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
