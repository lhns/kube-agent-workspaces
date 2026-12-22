// SPDX-License-Identifier: Apache-2.0

package render

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/yaml"

	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

const (
	// Both proxies share a pod, so their ports differ. Listeners nothing uses stay on loopback.
	tunnelPort = 8080 // MITM proxy, behind HTTPS_PROXY
	httpsPort  = 8443 // SNI proxy, behind the vendor names

	proxyUID = 65532

	configFileTLS = "tls.yaml"
	configFileSNI = "sni.yaml"
)

// denyCIDRs keeps both proxies away from the cluster and the local network.
var denyCIDRs = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16", "127.0.0.0/8", "::1/128", "fc00::/7", "fe80::/10"}

type m = map[string]any

// ProxyConfigs are the files of the two iron-proxy instances: one opens TLS and holds the
// secrets, the other only checks host names.
func ProxyConfigs(p config.Profile, grants []config.Grant) map[string]string {
	transforms := []m{{"name": "allowlist", "config": m{"domains": nonNil(config.TLSHosts(p, grants))}}}
	var secrets []m
	for _, g := range grants {
		if g.Secret == nil {
			continue
		}
		var rules []m
		for _, h := range g.Hosts {
			rules = append(rules, m{"host": h})
		}
		secrets = append(secrets, m{
			"source":  m{"type": "env", "var": proxyEnv(g)},
			"replace": m{"proxy_value": g.Placeholder(), "match_headers": []string{g.Header}},
			"rules":   rules,
		})
	}
	if len(secrets) > 0 {
		transforms = append(transforms, m{"name": "secrets", "config": m{"secrets": secrets}})
	}
	return map[string]string{
		configFileTLS: marshal(m{
			"dns": m{"enabled": false},
			"proxy": m{
				"http_listen": "127.0.0.1:8081", "https_listen": "127.0.0.1:8444", "tunnel_listen": ":8080",
				"upstream_deny_cidrs": denyCIDRs,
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
func ConfigHash(files map[string]string, caCert []byte) string {
	h := sha256.New()
	for _, s := range []string{files[configFileTLS], files[configFileSNI], string(caCert)} {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

func (w Workspace) ConfigMap() *corev1.ConfigMap {
	return &corev1.ConfigMap{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
		ObjectMeta: w.meta(names.Proxy(w.Name), names.RoleProxy),
		Data:       ProxyConfigs(w.Profile, w.Grants),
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
	tls := container("tls", configFileTLS, tunnelPort, corev1.VolumeMount{Name: "ca", MountPath: "/ca", ReadOnly: true})
	tls.Env = env

	labels := w.labels(names.RoleProxy)
	labels[names.NetworkLabel(names.Proxy(w.Name))] = "ingress"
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
					Volumes: []corev1.Volume{
						{Name: "config", VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{
							LocalObjectReference: corev1.LocalObjectReference{Name: names.Proxy(w.Name)},
						}}},
						{Name: "ca", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: names.CASecret(w.Name)}}},
					},
				},
			},
		},
	}
}
