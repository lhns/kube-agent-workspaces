// SPDX-License-Identifier: Apache-2.0

package render

import (
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"slices"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/yaml"

	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/guard"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

const (
	// Both proxies share a pod, so their ports differ. Listeners nothing uses stay on loopback.
	tunnelPort = 8080 // MITM proxy, behind HTTPS_PROXY
	httpsPort  = 8443 // SNI proxy, behind the vendor names

	proxyUID = 65532

	configFileTLS = "tls.yaml"
	configFileSNI = "sni.yaml"
	// The CAs of opened private servers, and where the proxy that opens TLS finds them.
	gitCAFile = "git-ca.pem"
	gitCADir  = "/git-ca"
)

// denyCIDRs keeps both proxies away from the cluster and the local network.
var denyCIDRs = guard.Denied

// gitReadPaths are what clone and fetch ask for, with one to eight folders before them: a "*" of
// the proxy stands for one.
var gitReadPaths = func() (paths []string) {
	for folders := 1; folders <= 8; folders++ {
		for _, end := range []string{"info/refs", "git-upload-pack"} {
			paths = append(paths, strings.Repeat("/*", folders)+"/"+end)
		}
	}
	return paths
}()

type m = map[string]any

// LLM is what a workspace needs to use LiteLLM with its own key.
type LLM struct {
	// Host is LiteLLM's Service by its DNS name, which only the proxy that opens TLS allows.
	Host string
	// IPs are the addresses of that Service, the only ones in denyCIDRs it may reach. Empty
	// while there is no Service.
	IPs    []string
	Models []config.Model
	// Key is the value in the workspace's Secret, so that the proxy restarts if it changes.
	Key []byte
	// AccountsKey is what the workspace's keys of its owner's accounts start with (AccountKey).
	// Empty where accounts are off.
	AccountsKey []byte
	// Accounts are those of the owner that are offered somewhere.
	Accounts []Account
}

// Account is an account of the owner, as a workspace uses it (ADR 0031).
type Account struct {
	ID        string
	Label     string
	Harnesses []string
	Models    []accounts.Model
	// AtAnthropic is what accounts.Provider says.
	AtAnthropic bool
}

// accountsPlaceholder is what the proxy replaces, wherever it stands, with LLM.AccountsKey: so
// it turns the stand-in of every account into its key without knowing the accounts, and a new
// one doesn't replace it (ADR 0038). No grant's placeholder is part of it or holds it, as
// grants have no "_".
const accountsPlaceholder = "placeholder_account"

// AccountPlaceholder stands for the account's key in the sandbox.
func AccountPlaceholder(id string) string { return accountsPlaceholder + "_" + id }

// AccountKey is the workspace's key of the account.
func AccountKey(accountsKey []byte, id string) string { return string(accountsKey) + "_" + id }

// llmPlaceholder is what the sandbox sees instead of its model key.
var llmPlaceholder = config.Grant{Name: config.LiteLLMGrant}.Placeholder()

const (
	llmKeyEnv      = "LITELLM_KEY"
	accountsKeyEnv = "ACCOUNTS_KEY"
)

// LLMSecretKey is the entry of the workspace's Secrets that holds its model key, and what the
// keys of the accounts start with.
const LLMSecretKey = "key"

// without returns the ranges minus the single addresses.
func without(cidrs, addresses []string) []string {
	ranges := make([]netip.Prefix, len(cidrs))
	for i, c := range cidrs {
		ranges[i] = netip.MustParsePrefix(c)
	}
	for _, a := range addresses {
		ip, err := netip.ParseAddr(a)
		if err != nil {
			continue // a headless Service has "None"
		}
		var next []netip.Prefix
		for _, r := range ranges {
			if !r.Contains(ip) {
				next = append(next, r)
				continue
			}
			// The half of each ever smaller range that does not hold the address.
			for bits := r.Bits() + 1; bits <= ip.BitLen(); bits++ {
				sibling := netip.PrefixFrom(flip(ip, bits-1), bits).Masked()
				next = append(next, sibling)
			}
		}
		ranges = next
	}
	out := make([]string, len(ranges))
	for i, r := range ranges {
		out[i] = r.String()
	}
	return out
}

// flip inverts bit n of the address, counted from the front.
func flip(ip netip.Addr, n int) netip.Addr {
	b := ip.AsSlice()
	b[n/8] ^= 0x80 >> (n % 8)
	out, _ := netip.AddrFromSlice(b)
	return out
}

// ProxyConfigs are the files of the two iron-proxy instances: one opens TLS and holds the
// secrets, the other only checks host names. git are the servers opened for reading and accs the
// Git accounts (ADR 0035).
func ProxyConfigs(p config.Profile, grants []config.Grant, llm *LLM, git []config.GitServer, accs []GitAccount) map[string]string {
	hosts := config.TLSHosts(p, grants)
	// The private addresses this workspace's proxy may connect to.
	var private []string
	var secrets []m
	var cas string
	servers := slices.Clone(git)
	for _, a := range accs {
		servers = append(servers, a.Server)
	}
	for _, g := range servers {
		private = append(private, g.Addresses...)
		if ca := strings.TrimSpace(g.CA); ca != "" {
			cas += ca + "\n"
		}
	}
	if llm != nil {
		hosts = append(hosts, llm.Host)
		private = append(private, llm.IPs...)
		secrets = append(secrets, m{
			"source":  m{"type": "env", "var": llmKeyEnv},
			"replace": m{"proxy_value": llmPlaceholder, "match_headers": []string{"Authorization"}},
			"rules":   []m{{"host": llm.Host}},
		})
		if len(llm.AccountsKey) > 0 {
			secrets = append(secrets, m{
				"source":  m{"type": "env", "var": accountsKeyEnv},
				"replace": m{"proxy_value": accountsPlaceholder, "match_headers": []string{"Authorization"}},
				"rules":   []m{{"host": llm.Host}},
			})
		}
	}
	allowlist := m{"domains": nonNil(hosts)}
	var rules []m
	// The Go module proxy redirects large modules to a bucket of its own on a host where anyone
	// may have one: reading its folder is all that is let through.
	if slices.Contains(hosts, "proxy.golang.org") {
		rules = append(rules,
			// The tunnel is asked for first and has no path; the requests in it are checked again.
			m{"host": "storage.googleapis.com", "methods": []string{"CONNECT"}},
			m{"host": "storage.googleapis.com", "methods": []string{"GET", "HEAD"}, "paths": []string{"/proxy-golang-org-prod/*"}},
		)
	}
	for _, g := range git {
		host, port := config.HostPort(g.Name())
		rules = append(rules,
			m{"host": host, "ports": []int{port}, "methods": []string{"CONNECT"}},
			m{"host": host, "ports": []int{port}, "methods": []string{"GET", "POST"}, "paths": gitReadPaths},
		)
	}
	for _, a := range accs {
		for _, r := range a.rules() {
			// An account opens its server, where nothing else does.
			if config.MatchHost(hosts, r.host) && r.port == 443 {
				continue
			}
			rule := m{"host": r.host, "ports": []int{r.port}, "methods": r.methods}
			if r.paths != nil {
				rule["paths"] = r.paths
			}
			rules = append(rules, m{"host": r.host, "ports": []int{r.port}, "methods": []string{"CONNECT"}}, rule)
		}
	}
	if len(rules) > 0 {
		allowlist["rules"] = rules
	}
	transforms := []m{{"name": "allowlist", "config": allowlist}}
	for _, g := range grants {
		if g.Secret == nil {
			continue
		}
		var rules []m
		for _, h := range g.Hosts {
			// Over plain HTTP the secret would leave the proxy in clear text.
			rules = append(rules, m{"host": h, "require_tls": true})
		}
		secrets = append(secrets, m{
			"source":  m{"type": "env", "var": proxyEnv(g)},
			"replace": m{"proxy_value": g.Placeholder(), "match_headers": []string{g.Header}},
			"rules":   rules,
		})
	}
	for _, a := range accs {
		secrets = append(secrets, a.secrets()...)
	}
	if len(secrets) > 0 {
		transforms = append(transforms, m{"name": "secrets", "config": m{"secrets": secrets}})
	}
	files := map[string]string{
		configFileTLS: marshal(m{
			"dns": m{"enabled": false},
			"proxy": m{
				"http_listen": "127.0.0.1:8081", "https_listen": "127.0.0.1:8444", "tunnel_listen": ":8080",
				"upstream_deny_cidrs": without(denyCIDRs, private),
				// The default of 30s cuts off a model that thinks before a call that doesn't stream answers.
				"upstream_response_header_timeout": "10m",
			},
			"metrics":    m{"listen": "127.0.0.1:9090"},
			"tls":        m{"mode": "mitm", "ca_cert": "/ca/ca.crt", "ca_key": "/ca/ca.key"},
			"transforms": transforms,
		}),
		configFileSNI: marshal(m{
			"dns": m{"enabled": false},
			"proxy": m{
				"http_listen": "127.0.0.1:8082", "https_listen": ":8443", "tunnel_listen": "127.0.0.1:8083",
				"upstream_deny_cidrs": denyCIDRs,
			},
			"metrics":    m{"listen": "127.0.0.1:9091"},
			"tls":        m{"mode": "sni-only"},
			"transforms": []m{{"name": "allowlist", "config": m{"domains": nonNil(p.VendorHosts)}}},
		}),
	}
	if cas != "" {
		files[gitCAFile] = cas
	}
	return files
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func marshal(v any) string {
	b, err := yaml.Marshal(v)
	if err != nil {
		panic(err) // maps of strings always marshal
	}
	return string(b)
}

func proxyEnv(g config.Grant) string {
	return "GRANT_" + strings.ToUpper(strings.ReplaceAll(g.Name, "-", "_"))
}

// ConfigHash changes whenever the running proxy has to reread its files.
// The model key is part of it only with LiteLLM, so that nothing rolls without.
func ConfigHash(files map[string]string, caCert []byte, llm *LLM) string {
	parts := []string{files[configFileTLS], files[configFileSNI], string(caCert)}
	if ca, ok := files[gitCAFile]; ok {
		parts = append(parts, ca)
	}
	if llm != nil {
		parts = append(parts, string(llm.Key))
		if len(llm.AccountsKey) > 0 {
			parts = append(parts, string(llm.AccountsKey))
		}
	}
	h := sha256.New()
	for _, s := range parts {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

func (w Workspace) ConfigMap() *corev1.ConfigMap {
	return &corev1.ConfigMap{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
		ObjectMeta: w.meta(names.Proxy(w.Name), names.RoleProxy),
		Data:       ProxyConfigs(w.Profile, w.Grants, w.LLM, w.Git, w.Accounts.Accounts),
	}
}

func (w Workspace) ServiceAccount() *corev1.ServiceAccount {
	return &corev1.ServiceAccount{
		TypeMeta:                     metav1.TypeMeta{APIVersion: "v1", Kind: "ServiceAccount"},
		ObjectMeta:                   w.meta(names.Proxy(w.Name), names.RoleProxy),
		AutomountServiceAccountToken: new(false),
	}
}

func (w Workspace) Service() *corev1.Service {
	return &corev1.Service{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Service"},
		ObjectMeta: w.meta(names.Proxy(w.Name), names.RoleProxy),
		Spec: corev1.ServiceSpec{
			Selector: w.selector(names.RoleProxy),
			Ports: []corev1.ServicePort{
				{Name: "tunnel", Port: tunnelPort, TargetPort: intstr.FromInt32(tunnelPort), Protocol: corev1.ProtocolTCP},
				{Name: "https", Port: 443, TargetPort: intstr.FromInt32(httpsPort), Protocol: corev1.ProtocolTCP},
			},
		},
	}
}

// VirtualNetwork connects the sandbox to its own proxy.
func (w Workspace) VirtualNetwork() *unstructured.Unstructured {
	u := &unstructured.Unstructured{Object: m{
		"spec": m{"description": "sandbox " + w.Name + " -> its proxy."},
	}}
	u.SetAPIVersion("kube-vnet.lhns.de/v1alpha1")
	u.SetKind("VirtualNetwork")
	meta := w.meta(names.Proxy(w.Name), names.RoleProxy)
	u.SetName(meta.Name)
	u.SetNamespace(meta.Namespace)
	u.SetLabels(meta.Labels)
	return u
}

// Deployment runs the two proxies. Only the one that opens TLS gets the CA key and the secrets.
func (w Workspace) Deployment(replicas int32, configHash string) *appsv1.Deployment {
	var env []corev1.EnvVar
	for _, g := range w.Grants {
		if g.Secret != nil {
			env = append(env, corev1.EnvVar{Name: proxyEnv(g), ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: g.Secret.Name}, Key: g.Secret.Key,
			}}})
		}
	}
	container := func(name, file string, port int32, mounts ...corev1.VolumeMount) corev1.Container {
		return corev1.Container{
			Name:  name,
			Image: w.ProxyImage,
			Args:  []string{"-config", "/config/" + file},
			Ports: []corev1.ContainerPort{{Name: name, ContainerPort: port, Protocol: corev1.ProtocolTCP}},
			ReadinessProbe: &corev1.Probe{ProbeHandler: corev1.ProbeHandler{
				TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromInt32(port)},
			}},
			SecurityContext: &corev1.SecurityContext{
				AllowPrivilegeEscalation: new(false),
				ReadOnlyRootFilesystem:   new(true),
				Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
			},
			Resources: corev1.ResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("25m"), corev1.ResourceMemory: resource.MustParse("64Mi")},
				Limits:   corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("256Mi")},
			},
			VolumeMounts: append([]corev1.VolumeMount{{Name: "config", MountPath: "/config", ReadOnly: true}}, mounts...),
		}
	}
	if w.LLM != nil {
		env = append(env, corev1.EnvVar{Name: llmKeyEnv, ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
			LocalObjectReference: corev1.LocalObjectReference{Name: names.LLMSecret(w.Name)}, Key: LLMSecretKey,
		}}})
		if len(w.LLM.AccountsKey) > 0 {
			env = append(env, corev1.EnvVar{Name: accountsKeyEnv, ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{
				LocalObjectReference: corev1.LocalObjectReference{Name: names.LLMAccountsSecret(w.Name)}, Key: LLMSecretKey,
			}}})
		}
	}
	tls := container("tls", configFileTLS, tunnelPort, corev1.VolumeMount{Name: "ca", MountPath: "/ca", ReadOnly: true})
	tls.Env = env
	volumes := []corev1.Volume{
		{Name: "config", VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{
			LocalObjectReference: corev1.LocalObjectReference{Name: names.Proxy(w.Name)},
		}}},
		{Name: "ca", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: names.CASecret(w.Name)}}},
	}
	// The tokens go to the proxy that opens TLS alone. Not by subPath, which wouldn't follow a
	// new one. Optional: an account that goes must not hold up the proxy that still names it.
	for _, a := range w.Accounts.Accounts {
		items := []corev1.KeyToPath{{Key: "key", Path: "key"}}
		if a.Kind == accounts.PlainGit {
			items = append(items, corev1.KeyToPath{Key: "username", Path: "username"})
		}
		name := "git-" + a.ID
		tls.VolumeMounts = append(tls.VolumeMounts, corev1.VolumeMount{Name: name, MountPath: gitTokenDir + "/" + a.ID, ReadOnly: true})
		volumes = append(volumes, corev1.Volume{Name: name, VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{
			SecretName: names.AccountSecret(a.ID), Items: items, Optional: new(true),
		}}})
	}
	// Go reads the folder in addition to the system's CAs.
	if _, ok := ProxyConfigs(w.Profile, w.Grants, w.LLM, w.Git, w.Accounts.Accounts)[gitCAFile]; ok {
		tls.Env = append(tls.Env, corev1.EnvVar{Name: "SSL_CERT_DIR", Value: "/etc/ssl/certs:" + gitCADir})
		tls.VolumeMounts = append(tls.VolumeMounts, corev1.VolumeMount{Name: "git-ca", MountPath: gitCADir, ReadOnly: true})
		volumes = append(volumes, corev1.Volume{Name: "git-ca", VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{
			LocalObjectReference: corev1.LocalObjectReference{Name: names.Proxy(w.Name)},
			Items:                []corev1.KeyToPath{{Key: gitCAFile, Path: gitCAFile}},
		}}})
	}

	labels := w.labels(names.RoleProxy)
	labels[names.NetworkLabel(names.Proxy(w.Name))] = "ingress"
	if w.LLM != nil {
		labels[names.NetworkLabel(names.NetworkLLM)] = "egress"
	}
	return &appsv1.Deployment{
		TypeMeta:   metav1.TypeMeta{APIVersion: "apps/v1", Kind: "Deployment"},
		ObjectMeta: w.meta(names.Proxy(w.Name), names.RoleProxy),
		Spec: appsv1.DeploymentSpec{
			Replicas: &replicas,
			Selector: &metav1.LabelSelector{MatchLabels: w.selector(names.RoleProxy)},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels, Annotations: map[string]string{names.AnnotationConfigHash: configHash}},
				Spec: corev1.PodSpec{
					ServiceAccountName:           names.Proxy(w.Name),
					ImagePullSecrets:             w.PullSecrets,
					AutomountServiceAccountToken: new(false),
					EnableServiceLinks:           new(false),
					SecurityContext: &corev1.PodSecurityContext{
						RunAsNonRoot: new(true), RunAsUser: new(int64(proxyUID)), RunAsGroup: new(int64(proxyUID)), FSGroup: new(int64(proxyUID)),
						SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
					},
					Containers: []corev1.Container{tls, container("sni", configFileSNI, httpsPort)},
					Volumes:    volumes,
				},
			},
		},
	}
}
