// SPDX-License-Identifier: Apache-2.0

// Package config is the configuration file of the controller and the gateway: profiles,
// grants and home servers.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/yaml"
)

const (
	DefaultProxyImage     = "ironsh/iron-proxy:0.65.0@sha256:f27364d022e255a3454f997679f1d8a0eb103eeac56bd58735e20a46ac9488fe"
	DefaultHomeImage      = "ghcr.io/getpaseo/paseo:0.22.2"
	DefaultGatewayNetwork = "gateway"
	defaultStorage        = "20Gi"
	defaultHomeStorage    = "1Gi"
	defaultHeader         = "Authorization"
)

type Config struct {
	ProxyImage string             `json:"proxyImage"`
	Profiles   map[string]Profile `json:"profiles"`
	Grants     []Grant            `json:"grants"`
	Home       Home               `json:"home"`
	// ImagePullSecrets go to the sandbox, proxy and home pods.
	ImagePullSecrets []corev1.LocalObjectReference `json:"imagePullSecrets,omitempty"`
	// LiteLLM, if set, gives every workspace a model key with a budget.
	LiteLLM *LiteLLM `json:"litellm,omitempty"`
	// Accounts, if set, lets users store subscriptions and API keys (ADR 0031). Needs LiteLLM.
	Accounts *Accounts `json:"accounts,omitempty"`
	// UserLimits bound what one user may have. The gateway enforces them.
	UserLimits UserLimits `json:"userLimits,omitzero"`
	// KeptDisks says how long the volume of a deleted workspace stays (ADR 0036).
	KeptDisks KeptDisks `json:"keptDisks,omitzero"`
	// GitServers are those on private networks or with a CA of their own that users may open
	// (ADR 0035). Public ones need no entry, and an entry opens nothing by itself.
	GitServers []GitServer `json:"gitServers,omitempty"`
	// SecondUI, if set, is the second interface beside Paseo (ADR 0040).
	SecondUI *SecondUI `json:"secondUI,omitempty"`
}

// SecondUI is where the second interface is reached.
type SecondUI struct {
	// Host serves its web app and BoxesHost its sandboxes. They are the host names browsers
	// use, with a port only if it isn't 443.
	Host      string `json:"host"`
	BoxesHost string `json:"boxesHost"`
	// Web is the address of the server of the web app's files.
	Web string `json:"web"`
}

// Accounts says where the gateway hands the controller what it may not store itself.
type Accounts struct {
	// Intake is the URL of the controller's intake, such as http://kaw-intake:8082.
	Intake string `json:"intake"`
	// SignIn is the URL of the sign-in service (ADR 0032); without one only pasting is offered.
	SignIn string `json:"signIn,omitempty"`
}

// UserAccountPrefix starts the names of the models of users' accounts in LiteLLM, so that no
// administrator's model may start with it.
const UserAccountPrefix = "u/"

// UserLimits are the most one user may have. An absent one is no limit.
type UserLimits struct {
	Sandboxes *int `json:"sandboxes,omitempty"`
	// Storage is the total size of the volumes, kept disks included.
	Storage string `json:"storage,omitempty"`
}

// KeptDisks are the volumes of deleted workspaces.
type KeptDisks struct {
	// Days after which the controller deletes one for good. 0, as when absent, keeps them.
	Days int `json:"days"`
}

// maxKeptDays is ten years: more is a mistake, and 0 keeps disks for ever.
const maxKeptDays = 3650

// LiteLLM is the proxy that holds the provider keys and counts the costs.
type LiteLLM struct {
	// Service is its Service in the controller's namespace.
	Service string  `json:"service"`
	Models  []Model `json:"models"`
	// WorkspaceBudget and UserBudget are the budgets of those without their own, in dollars.
	// A user's is per month.
	WorkspaceBudget string `json:"workspaceBudget"`
	UserBudget      string `json:"userBudget"`
}

// Model is what a harness needs to know about a model LiteLLM offers.
type Model struct {
	Name string `json:"name"`
	// MaxOutputTokens limits one answer. Until it is done, a call holds the price of that
	// many tokens of the budget.
	MaxOutputTokens int `json:"maxOutputTokens"`
	// ContextWindow is what the model takes in, in tokens. The image assumes one if absent.
	ContextWindow int `json:"contextWindow,omitempty"`
	// Harnesses also offer the model, besides OpenCode and omp: "claude", "codex".
	Harnesses []string `json:"harnesses,omitempty"`
	// Efforts are the thinking levels Claude Code and Codex offer for the model. None unless
	// named: LiteLLM drops them for many models, and a level would do nothing.
	Efforts []string `json:"efforts,omitempty"`
}

const (
	// LiteLLMPort is the port of LiteLLM's Service.
	LiteLLMPort            = 4000
	defaultMaxOutputTokens = 32000
	// LiteLLMGrant is the name whose placeholder stands for the model key in the sandbox.
	LiteLLMGrant = "litellm"

	EnvLLMBaseURL = "LITELLM_BASE_URL"
	EnvLLMKey     = "LITELLM_API_KEY"
	EnvLLMModels  = "KAW_LLM_MODELS"
)

// Home is what every user's home server looks like.
type Home struct {
	Image            string                      `json:"image"`
	RuntimeClassName string                      `json:"runtimeClassName"`
	Resources        corev1.ResourceRequirements `json:"resources"`
	StorageClassName string                      `json:"storageClassName"`
	Storage          string                      `json:"storage"`
	NodeSelector     map[string]string           `json:"nodeSelector"`
	Tolerations      []corev1.Toleration         `json:"tolerations"`
	Affinity         *corev1.Affinity            `json:"affinity"`
	// PublicHost is the host name browsers use. The session server refuses unknown ones.
	PublicHost string `json:"publicHost"`
	// GatewayNetwork is the kube-vnet network through which the gateway reaches home servers.
	GatewayNetwork string `json:"gatewayNetwork"`
}

type Profile struct {
	Image            string                      `json:"image"`
	Resources        corev1.ResourceRequirements `json:"resources"`
	RuntimeClassName string                      `json:"runtimeClassName"`
	StorageClassName string                      `json:"storageClassName"`
	// Storage is the default volume size.
	Storage string `json:"storage"`
	// VendorHosts go through the proxy that only checks host names and never opens TLS.
	VendorHosts []string `json:"vendorHosts"`
	// AllowedHosts are reachable through the proxy that opens TLS, in addition to grant hosts.
	AllowedHosts []string `json:"allowedHosts"`
	// Groups, if set, are the groups whose members alone may use it through the gateway.
	Groups []string `json:"groups,omitempty"`
	// SecondUIImage is the image of its sandboxes while the second interface is on: Image with
	// that interface's server (second-ui/box). Without one they don't have it.
	SecondUIImage string `json:"secondUIImage,omitempty"`
}

// Grant opens hosts, optionally with a secret that only the proxy gets.
type Grant struct {
	Name   string     `json:"name"`
	Hosts  []string   `json:"hosts"`
	Secret *SecretRef `json:"secret,omitempty"`
	// Header in which the proxy replaces the placeholder.
	Header string `json:"header,omitempty"`
	// Env is the sandbox variable that holds the placeholder.
	Env string `json:"env,omitempty"`
	// Groups, if set, are the groups whose members alone may use it through the gateway.
	Groups []string `json:"groups,omitempty"`
}

// SecretRef names a key of a Secret in the controller's namespace.
type SecretRef struct {
	Name string `json:"name"`
	Key  string `json:"key"`
}

// Placeholder is what the sandbox sees instead of the grant's secret.
func (g Grant) Placeholder() string { return "placeholder-" + g.Name }

// GitHubTokenGrant is a grant that sets a GitHub token in the sandbox, which a GitHub account
// can't stand beside: gh knows one.
func GitHubTokenGrant(grants []Grant) (Grant, bool) {
	i := slices.IndexFunc(grants, func(g Grant) bool { return g.Env == "GH_TOKEN" || g.Env == "GITHUB_TOKEN" })
	if i < 0 {
		return Grant{}, false
	}
	return grants[i], true
}

// reservedEnv are sandbox variables the controller or the session server depends on.
var reservedEnv = []string{
	"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "PATH", "HOME",
	"NODE_EXTRA_CA_CERTS", "SSL_CERT_FILE", "GIT_SSL_CAINFO", "CURL_CA_BUNDLE", "CODEX_CA_CERTIFICATE",
	"KAW_GIT_ACCOUNTS",
}

var (
	envName    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	headerName = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	secondHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]{1,5})?$`)
	// Model names end up in variables and YAML.
	modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]*$`)
)

func Load(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	return Parse(b)
}

// Parse reads the YAML, fills defaults and validates.
func Parse(b []byte) (*Config, error) {
	c := &Config{}
	if err := yaml.UnmarshalStrict(b, c); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	c.setDefaults()
	if err := c.validate(); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	return c, nil
}

func (c *Config) setDefaults() {
	if c.ProxyImage == "" {
		c.ProxyImage = DefaultProxyImage
	}
	if c.Home.Image == "" {
		c.Home.Image = DefaultHomeImage
	}
	if c.Home.Storage == "" {
		c.Home.Storage = defaultHomeStorage
	}
	if c.Home.GatewayNetwork == "" {
		c.Home.GatewayNetwork = DefaultGatewayNetwork
	}
	for name, p := range c.Profiles {
		if p.Storage == "" {
			p.Storage = defaultStorage
			c.Profiles[name] = p
		}
	}
	if l := c.LiteLLM; l != nil {
		for i := range l.Models {
			if l.Models[i].MaxOutputTokens == 0 {
				l.Models[i].MaxOutputTokens = defaultMaxOutputTokens
			}
		}
	}
	for i := range c.Grants {
		if g := &c.Grants[i]; g.Secret != nil && g.Header == "" {
			g.Header = defaultHeader
		}
	}
}

func (c *Config) validate() error {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	if len(validation.IsDNS1123Label(c.Home.GatewayNetwork)) > 0 {
		fail("home: gatewayNetwork %q is not a DNS label", c.Home.GatewayNetwork)
	}
	if q, err := resource.ParseQuantity(c.Home.Storage); err != nil || q.Sign() <= 0 {
		fail("home: storage %q is not a size", c.Home.Storage)
	}
	if h := c.Home.PublicHost; h != "" && len(validation.IsDNS1123Subdomain(h)) > 0 {
		fail("home: publicHost %q is not a host name (no scheme, no port)", h)
	}
	if s := c.SecondUI; s != nil {
		for _, host := range []string{s.Host, s.BoxesHost} {
			if !secondHost.MatchString(host) || strings.HasSuffix(host, ":443") {
				fail("secondUI: %q is not a host name (no scheme, no port 443)", host)
			}
		}
		if s.Host == s.BoxesHost || s.Host == c.Home.PublicHost || s.BoxesHost == c.Home.PublicHost {
			fail("secondUI: its two hosts must differ from each other and from the first interface's")
		}
		if u, err := url.Parse(s.Web); err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" {
			fail("secondUI: web %q is not an address", s.Web)
		}
	}
	if len(c.Profiles) == 0 {
		fail("no profiles")
	}
	var vendor []string
	for name, p := range c.Profiles {
		if p.Image == "" {
			fail("profile %q: image is required", name)
		}
		if q, err := resource.ParseQuantity(p.Storage); err != nil || q.Sign() <= 0 {
			fail("profile %q: storage %q is not a size", name, p.Storage)
		}
		// hostAliases take no wildcards.
		for _, h := range p.VendorHosts {
			if len(validation.IsDNS1123Subdomain(h)) > 0 {
				fail("profile %q: vendor host %q is not a host name", name, h)
			}
		}
		for _, h := range p.AllowedHosts {
			if !isHostPattern(h) {
				fail("profile %q: allowed host %q is not a host name or *.domain", name, h)
			}
		}
		if !validGroups(p.Groups) {
			fail("profile %q: groups must be names, or left out to admit everyone", name)
		}
		vendor = append(vendor, p.VendorHosts...)
	}
	if n := c.UserLimits.Sandboxes; n != nil && *n < 1 {
		fail("userLimits: sandboxes must be positive")
	}
	if s := c.UserLimits.Storage; s != "" {
		if q, err := resource.ParseQuantity(s); err != nil || q.Sign() <= 0 {
			fail("userLimits: storage %q is not a size", s)
		}
	}
	if d := c.KeptDisks.Days; d < 0 || d > maxKeptDays {
		fail("keptDisks: days must be from 1 to %d, or 0 to keep disks for ever, not %d", maxKeptDays, d)
	}
	seen := map[string]bool{}
	for _, g := range c.Grants {
		if len(validation.IsDNS1123Label(g.Name)) > 0 {
			fail("grant %q: name is not a DNS label", g.Name)
		}
		if seen[g.Name] {
			fail("grant %q is defined twice", g.Name)
		}
		seen[g.Name] = true
		if !validGroups(g.Groups) {
			fail("grant %q: groups must be names, or left out to admit everyone", g.Name)
		}
		if len(g.Hosts) == 0 {
			fail("grant %q: hosts are required", g.Name)
		}
		for _, h := range g.Hosts {
			if !isHostPattern(h) {
				fail("grant %q: host %q is not a host name or *.domain", g.Name, h)
			}
			// Traffic to vendor hosts bypasses the proxy that would use the secret.
			if g.Secret != nil && slices.ContainsFunc(vendor, func(v string) bool { return MatchHost([]string{h}, v) }) {
				fail("grant %q: host %q is a vendor host, whose TLS is not opened", g.Name, h)
			}
		}
		if g.Secret == nil {
			if g.Env != "" || g.Header != "" {
				fail("grant %q: env and header need a secret", g.Name)
			}
			continue
		}
		if g.Secret.Name == "" || g.Secret.Key == "" {
			fail("grant %q: secret needs name and key", g.Name)
		}
		if !headerName.MatchString(g.Header) {
			fail("grant %q: invalid header %q", g.Name, g.Header)
		}
		if !envName.MatchString(g.Env) || slices.Contains(reservedEnv, strings.ToUpper(g.Env)) || strings.HasPrefix(g.Env, "PASEO_") || strings.HasPrefix(g.Env, "KAW_") {
			fail("grant %q: env %q is missing, invalid or reserved", g.Name, g.Env)
		}
		// The proxy replaces substrings, so one placeholder must not contain another.
		for _, o := range c.Grants {
			if o.Name != g.Name && o.Secret != nil && strings.HasPrefix(o.Name, g.Name) {
				fail("grants %q and %q: a secret grant's name must not be a prefix of another's", g.Name, o.Name)
			}
		}
	}
	if l := c.LiteLLM; l != nil {
		errs = append(errs, l.validate(c.Grants)...)
	}
	errs = append(errs, validateGitServers(c.GitServers)...)
	if a := c.Accounts; a != nil {
		if c.LiteLLM == nil {
			fail("accounts need litellm")
		}
		if u, err := url.Parse(a.Intake); err != nil || u.Scheme != "http" || u.Host == "" {
			fail("accounts: intake %q is not an http URL", a.Intake)
		}
		if a.SignIn != "" {
			if u, err := url.Parse(a.SignIn); err != nil || u.Scheme != "http" || u.Host == "" {
				fail("accounts: signIn %q is not an http URL", a.SignIn)
			}
		}
		// The proxy replaces substrings: an account's stand-in starts with "placeholder_".
		for _, g := range c.Grants {
			if strings.HasPrefix(g.Name, "placeholder") {
				fail("grant %q: the name is reserved", g.Name)
			}
		}
	}
	return errors.Join(errs...)
}

func (l *LiteLLM) validate(grants []Grant) []error {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf("litellm: "+format, args...)) }
	if len(validation.IsDNS1035Label(l.Service)) > 0 {
		fail("service %q is not a Service name", l.Service)
	}
	// An empty list would give a key every model.
	if len(l.Models) == 0 {
		fail("models are required")
	}
	seen := map[string]bool{}
	for _, m := range l.Models {
		if !modelName.MatchString(m.Name) || seen[m.Name] {
			fail("model name %q is invalid or used twice", m.Name)
		}
		// Users' models are under "u/", and "*" would name them all.
		if strings.HasPrefix(m.Name, UserAccountPrefix) || strings.Contains(m.Name, "*") {
			fail("model name %q is reserved", m.Name)
		}
		seen[m.Name] = true
		if m.MaxOutputTokens < 1 {
			fail("model %q: maxOutputTokens must be positive", m.Name)
		}
		if m.ContextWindow < 0 {
			fail("model %q: contextWindow must be positive", m.Name)
		}
		for _, h := range m.Harnesses {
			if h != "claude" && h != "codex" {
				fail("model %q: harness %q is not claude or codex", m.Name, h)
			}
		}
		for _, e := range m.Efforts {
			if !slices.Contains([]string{"low", "medium", "high", "xhigh", "max"}, e) {
				fail("model %q: effort %q is not low, medium, high, xhigh or max", m.Name, e)
			}
		}
	}
	for name, v := range map[string]string{"workspaceBudget": l.WorkspaceBudget, "userBudget": l.UserBudget} {
		if _, err := ParseDollars(v); err != nil {
			fail("%s: %v", name, err)
		}
	}
	for _, g := range grants {
		if g.Name == LiteLLMGrant {
			fail("the grant name %q is reserved", g.Name)
		}
		if g.Secret == nil {
			continue
		}
		// The proxy replaces substrings, so one placeholder must not contain another.
		if strings.HasPrefix(g.Name, LiteLLMGrant) || strings.HasPrefix(LiteLLMGrant, g.Name) {
			fail("grant %q: the name of a secret grant and %q must not be a prefix of each other", g.Name, LiteLLMGrant)
		}
		if slices.Contains([]string{EnvLLMBaseURL, EnvLLMKey, EnvLLMModels}, strings.ToUpper(g.Env)) {
			fail("grant %q: env %q is reserved", g.Name, g.Env)
		}
	}
	return errs
}

var dollars = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})(\.[0-9]{1,6})?$`)

// ParseDollars reads a budget: a positive decimal amount, as the CRDs accept it.
func ParseDollars(s string) (float64, error) {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || !dollars.MatchString(s) || v <= 0 {
		return 0, fmt.Errorf("%q is not a positive amount of dollars", s)
	}
	return v, nil
}

func isHostPattern(h string) bool {
	return len(validation.IsDNS1123Subdomain(strings.TrimPrefix(h, "*."))) == 0
}

// MatchHost reports whether host is covered by a list of host names and *.domain patterns,
// read as iron-proxy reads them: *.domain is the domain and everything below it.
func MatchHost(patterns []string, host string) bool {
	for _, p := range patterns {
		domain, wildcard := strings.CutPrefix(p, "*.")
		if host == domain || wildcard && strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

// AllowsRepository reports whether a clone from host gets through one of the proxies without the
// host being opened for the workspace.
func AllowsRepository(p Profile, grants []Grant, host string) bool {
	return MatchHost(TLSHosts(p, grants), host) || MatchHost(p.VendorHosts, host)
}

// validGroups refuses what would admit nobody by accident: an empty list or a name that the
// comma-separated header cannot carry.
func validGroups(groups []string) bool {
	return groups == nil || len(groups) > 0 && !slices.ContainsFunc(groups, func(g string) bool {
		return g == "" || g != strings.TrimSpace(g) || strings.Contains(g, ",")
	})
}

// Admits reports whether a member of the groups may use a profile or grant of those allowed.
func Admits(allowed, groups []string) bool {
	return len(allowed) == 0 || slices.ContainsFunc(groups, func(g string) bool { return slices.Contains(allowed, g) })
}

// Resolve looks up what a workspace asks for. Grants come back in a stable order.
func (c *Config) Resolve(profile string, grants []string) (Profile, []Grant, error) {
	p, ok := c.Profiles[profile]
	if !ok {
		return Profile{}, nil, fmt.Errorf("unknown profile %q", profile)
	}
	var out []Grant
	env := map[string]string{}
	for _, name := range slices.Sorted(slices.Values(grants)) {
		i := slices.IndexFunc(c.Grants, func(g Grant) bool { return g.Name == name })
		if i < 0 {
			return Profile{}, nil, fmt.Errorf("unknown grant %q", name)
		}
		g := c.Grants[i]
		if g.Env != "" {
			if other, ok := env[g.Env]; ok {
				return Profile{}, nil, fmt.Errorf("grants %q and %q both use the variable %s", other, name, g.Env)
			}
			env[g.Env] = name
		}
		out = append(out, g)
	}
	return p, out, nil
}

// TLSHosts is the allow list of the proxy that opens TLS.
func TLSHosts(p Profile, grants []Grant) []string {
	hosts := slices.Clone(p.AllowedHosts)
	for _, g := range grants {
		hosts = append(hosts, g.Hosts...)
	}
	slices.Sort(hosts)
	return slices.Compact(hosts)
}
