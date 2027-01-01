// SPDX-License-Identifier: Apache-2.0

// Package gateway is the one entrance: it serves the user API (docs/user-api.md) and forwards
// everything else to the home server of the signed-in user (ADR 0017 and 0019).
package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
	"github.com/lhns/kube-agent-workspaces/internal/render"
)

// Nothing else: the gateway faces users, so its credential is as small as the API needs.
//
// +kubebuilder:rbac:groups=workspaces.lhns.github.io,resources=users,verbs=get;list;watch;create
// +kubebuilder:rbac:groups=workspaces.lhns.github.io,resources=workspaces,verbs=get;list;create;patch;delete
// +kubebuilder:rbac:groups=workspaces.lhns.github.io,resources=diskdeletions,verbs=create
// +kubebuilder:rbac:groups=workspaces.lhns.github.io,resources=setups,verbs=get;create;patch

const (
	// reserved is the path segment of the gateway's own URLs. No path that holds it in any
	// reading is ever forwarded.
	reserved  = ".kaw"
	apiPrefix = "/" + reserved + "/api/v1/"
)

// Options configure a Handler.
type Options struct {
	Namespace string
	// Config is the controller's: profiles and grants.
	Config *config.Config
	// TrustedCIDRs are the addresses of the sign-in proxy. Only they may name a user.
	TrustedCIDRs []string
	// RequiredGroups, if set, are the groups of which every user must be in one.
	RequiredGroups []string
	UserHeader     string
	GroupsHeader   string
	// AccountsToken is sent to the controller's intake, with an accounts section in Config.
	AccountsToken string

	// Client reads and writes past any cache.
	Client client.Client
	// Users may be cached: it is read on every request.
	Users client.Reader
	// Home is the address of a User's home server; nil means its Service.
	Home func(user string) *url.URL
	// Box is the address of the second interface's server in a sandbox; nil means its Service.
	Box func(*v1alpha1.Workspace) *url.URL
	// Projects is where a sandbox's helper listens, about its projects and the setup; nil means
	// its Service.
	Projects func(*v1alpha1.Workspace) *url.URL
}

// Handler is the gateway's HTTP handler.
type Handler struct {
	o       Options
	trusted []netip.Prefix
	proxy   *httputil.ReverseProxy
	// locks holds a mutex per user, see lock.
	locks sync.Map
	// recent are the times of what each user did lately, see may.
	recentMu sync.Mutex
	recent   map[string][]time.Time
	// second is nil without the second interface.
	second *secondUI
	// projectsClient asks sandboxes about their projects.
	projectsClient *http.Client
	// runWait is how long a run waits for a change to arrive; tests shorten it.
	runWait time.Duration
}

type targetKey struct{}

// New refuses to build a gateway that would believe anybody's identity headers.
func New(o Options) (*Handler, error) {
	if len(o.TrustedCIDRs) == 0 {
		return nil, errors.New("gateway: no trusted proxy CIDRs: nobody could be believed")
	}
	if o.Client == nil || o.Users == nil || o.Config == nil || o.Namespace == "" {
		return nil, errors.New("gateway: namespace, config and clients are required")
	}
	if o.Config.Accounts != nil && o.AccountsToken == "" {
		return nil, errors.New("gateway: accounts need the token of the controller's intake")
	}
	if o.UserHeader == "" {
		o.UserHeader = "Remote-User"
	}
	if o.GroupsHeader == "" {
		o.GroupsHeader = "Remote-Groups"
	}
	if o.Home == nil {
		o.Home = func(user string) *url.URL {
			u, err := url.Parse(render.HomeURL(o.Namespace, user))
			if err != nil {
				panic(err) // names and namespaces are DNS labels
			}
			return u
		}
	}
	h := &Handler{o: o, projectsClient: newProjectsClient(), runWait: runWait}
	for _, c := range o.TrustedCIDRs {
		p, err := netip.ParsePrefix(strings.TrimSpace(c))
		if err != nil {
			return nil, fmt.Errorf("gateway: trusted CIDR: %w", err)
		}
		h.trusted = append(h.trusted, p.Masked())
	}
	h.proxy = &httputil.ReverseProxy{
		Rewrite:        h.rewrite,
		ModifyResponse: h.modifyResponse,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, errPage) {
				slog.Error("proxy", "path", r.URL.Path, "error", err)
				badPage(w, r)
				return
			}
			slog.Debug("proxy", "path", r.URL.Path, "error", err)
			notReady(w, r, "")
		},
		FlushInterval: -1,
		Transport: &http.Transport{
			// In-cluster targets: never through a proxy from the environment.
			DialContext:         (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			MaxIdleConnsPerHost: 32,
			IdleConnTimeout:     90 * time.Second,
		},
	}
	// The second interface is on with its part of the configuration (ADR 0040).
	if o.Config.SecondUI != nil {
		s, err := newSecondUI(h)
		if err != nil {
			return nil, err
		}
		h.second = s
	}
	return h, nil
}

func (h *Handler) peerTrusted(r *http.Request) bool {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := ap.Addr().Unmap().WithZone("")
	return slices.ContainsFunc(h.trusted, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// identity is the signed-in user, or "" if the request does not name exactly one.
func (h *Handler) identity(r *http.Request) string {
	// Two values would mean the proxy appended its own to a client's.
	v := r.Header.Values(h.o.UserHeader)
	if len(v) != 1 {
		return ""
	}
	user := strings.TrimSpace(v[0])
	if len(user) > 253 || strings.ContainsFunc(user, unicode.IsControl) {
		return ""
	}
	return user
}

// groups are the signed-in user's, as the sign-in proxy names them.
func (h *Handler) groups(r *http.Request) []string {
	v := r.Header.Values(h.o.GroupsHeader)
	if len(v) != 1 {
		return nil
	}
	var out []string
	for g := range strings.SplitSeq(v[0], ",") {
		// A blank name is no group.
		if g = strings.TrimSpace(g); g != "" {
			out = append(out, g)
		}
	}
	return out
}

func (h *Handler) member(r *http.Request) bool {
	return config.Admits(h.o.RequiredGroups, h.groups(r))
}

// hasReserved reports whether any reading of the decoded path has the gateway's segment:
// dot segments, repeated and encoded slashes and backslashes included.
func hasReserved(path string) bool {
	return slices.ContainsFunc(strings.FieldsFunc(path, func(c rune) bool { return c == '/' || c == '\\' }),
		func(s string) bool { return strings.EqualFold(s, reserved) })
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// On everything, the gateway's and the home server's alike. Not no-referrer: browsers
	// would then send "Origin: null" with a POST, which the origin checks refuse.
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if !h.peerTrusted(r) {
		writeError(w, http.StatusForbidden, codeForbidden, "this address may not use the gateway")
		return
	}
	// By host: the sandboxes' one has no user API and no home server.
	if h.second != nil && h.second.isBoxes(r) {
		h.second.serveBoxes(w, r)
		return
	}
	user := h.identity(r)
	if user == "" {
		writeError(w, http.StatusUnauthorized, codeForbidden, "no user was identified")
		return
	}
	if !h.member(r) {
		writeError(w, http.StatusForbidden, codeForbidden, "your account may not use sandboxes")
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/") {
		writeError(w, http.StatusBadRequest, codeInvalid, "not a path")
		return
	}

	own := hasReserved(r.URL.Path)
	// Only the plain spelling is the API: no escapes, dot segments or doubled slashes.
	rest, isAPI := strings.CutPrefix(r.URL.EscapedPath(), apiPrefix)
	if own && (!isAPI || r.URL.EscapedPath() != r.URL.Path || strings.Contains("/"+rest+"/", "//") || strings.Contains("/"+rest+"/", "/../") || strings.Contains("/"+rest+"/", "/./")) {
		writeError(w, http.StatusNotFound, codeNotFound, "there is nothing here")
		return
	}

	u, err := h.signIn(r.Context(), user)
	if err != nil {
		slog.Error("sign-in", "error", err)
		writeError(w, http.StatusServiceUnavailable, codeUnavailable, "try again in a moment")
		return
	}
	if u.Spec.Name != user {
		writeError(w, http.StatusForbidden, codeForbidden, "your user name collides with another: ask an administrator")
		return
	}

	if own {
		h.api(w, r, u, rest)
		return
	}

	if h.second != nil && h.second.isApp(r) {
		h.second.serveApp(w, r)
		return
	}

	// The sign-in proxy's own cookie would authenticate another site's request.
	upgrade := r.Header.Get("Upgrade") != ""
	safe := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
	if upgrade && !originMatches(r) || !safe && !sameOrigin(r) {
		writeError(w, http.StatusForbidden, codeForbidden, "request from another origin")
		return
	}
	if !meta.IsStatusConditionTrue(u.Status.Conditions, v1alpha1.ConditionReady) {
		notReady(w, r, waitsForRoom(u))
		return
	}
	h.proxy.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), targetKey{}, h.o.Home(u.Name))))
}

// signIn returns the user's User and creates it at the first sign-in.
func (h *Handler) signIn(ctx context.Context, user string) (*v1alpha1.User, error) {
	key := client.ObjectKey{Namespace: h.o.Namespace, Name: names.User(user)}
	u := &v1alpha1.User{}
	err := h.o.Users.Get(ctx, key, u)
	if !apierrors.IsNotFound(err) {
		return u, err
	}
	u = &v1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Name: key.Name, Namespace: key.Namespace},
		Spec:       v1alpha1.UserSpec{Name: user},
	}
	err = h.o.Client.Create(ctx, u)
	if apierrors.IsAlreadyExists(err) {
		// Not yet in the cache.
		err = h.o.Client.Get(ctx, key, u)
	}
	return u, err
}

// forbiddenUpstream reports request headers a home server must never see: credentials and
// identities. Underscores count as hyphens, as some servers read them.
func (h *Handler) forbiddenUpstream(header string) bool {
	norm := func(s string) string { return strings.ReplaceAll(strings.ToLower(s), "_", "-") }
	n := norm(header)
	return n == "cookie" || n == "authorization" || n == "proxy-authorization" || strings.HasPrefix(n, "remote-") ||
		n == norm(h.o.UserHeader) || n == norm(h.o.GroupsHeader)
}

func (h *Handler) rewrite(pr *httputil.ProxyRequest) {
	pr.SetURL(pr.In.Context().Value(targetKey{}).(*url.URL))
	// The session server checks host and origin against what the browser used.
	pr.Out.Host = pr.In.Host
	pr.SetXForwarded()
	// The peer is the trusted proxy, which knows the external scheme, host and client.
	for _, name := range []string{"X-Forwarded-Proto", "X-Forwarded-Host"} {
		if v := pr.In.Header.Get(name); v != "" {
			pr.Out.Header.Set(name, v)
		}
	}
	if v := pr.In.Header.Values("X-Forwarded-For"); len(v) > 0 {
		pr.Out.Header.Set("X-Forwarded-For", strings.Join(v, ", ")+", "+pr.Out.Header.Get("X-Forwarded-For"))
	}
	for name := range pr.Out.Header {
		if h.forbiddenUpstream(name) {
			delete(pr.Out.Header, name)
		}
	}
	pr.Out.Trailer = nil
	askWhole(pr.Out.Header)
}

// modifyResponse keeps a home server from setting the gateway's cookies, and adds the policy.
func (h *Handler) modifyResponse(res *http.Response) error {
	// ServeHTTP has set them: the home server's would come on top.
	res.Header.Del("X-Content-Type-Options")
	res.Header.Del("Referrer-Policy")
	cookies := res.Header.Values("Set-Cookie")
	res.Header.Del("Set-Cookie")
	for _, c := range cookies {
		name, _, _ := strings.Cut(c, "=")
		name = strings.ToLower(strings.TrimSpace(name))
		name = strings.TrimPrefix(strings.TrimPrefix(name, "__host-"), "__secure-")
		if !strings.HasPrefix(name, "kaw") {
			res.Header.Add("Set-Cookie", c)
		}
	}
	return setPolicy(res, h.o.Config.Home.PublicHost)
}
