// SPDX-License-Identifier: Apache-2.0

// Package render builds the objects of a workspace and of a user's home server.
package render

import (
	"encoding/json"
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

const (
	SessionPort = 6767

	sandboxUID = 1000 // the image's paseo user

	caFile     = "/ca/ca.crt"     // our CA alone
	bundleFile = "/bundle/ca.pem" // the system's CAs and ours
)

// Workspace is what rendering needs to know about one workspace.
type Workspace struct {
	Name, Namespace, UID string
	// Owner is the name of the owner's User object.
	Owner string

	Profile    config.Profile
	Grants     []config.Grant
	ProxyImage string
	// HomeNetwork is the kube-vnet network of the owner's home server.
	HomeNetwork string
	PullSecrets []corev1.LocalObjectReference
	// LLM is nil without LiteLLM.
	LLM *LLM

	// RepoURL, RepoRef and RepoDir are empty without a repository.
	RepoURL, RepoRef, RepoDir string
}

func (w Workspace) selector(role string) map[string]string {
	return map[string]string{names.LabelName: w.Name, names.LabelRole: role}
}

func (w Workspace) labels(role string) map[string]string {
	l := w.selector(role)
	l["app.kubernetes.io/managed-by"] = "kube-agent-workspaces"
	return l
}

func (w Workspace) meta(name, role string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Name: name, Namespace: w.Namespace, Labels: w.labels(role)}
}

// PVC is the workspace's volume. It never gets an owner reference.
func (w Workspace) PVC(size resource.Quantity) *corev1.PersistentVolumeClaim {
	meta := w.meta(names.Volume(w.Name), names.RoleSandbox)
	meta.Labels[names.LabelUID] = w.UID
	meta.Labels[names.LabelOwner] = w.Owner
	pvc := &corev1.PersistentVolumeClaim{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "PersistentVolumeClaim"},
		ObjectMeta: meta,
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			Resources:   corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{corev1.ResourceStorage: size}},
		},
	}
	// nil, not "": an empty class would disable dynamic provisioning.
	if c := w.Profile.StorageClassName; c != "" {
		pvc.Spec.StorageClassName = &c
	}
	return pvc
}

// cloneScript gets everything as variables, so URL and ref stay data. It clones aside and
// renames, so a broken clone is not taken for a finished one.
const cloneScript = `set -eu
[ -e "$REPO_DIR" ] && exit 0
case "$REPO_REF" in -*) echo "ref must not start with -" >&2; exit 1 ;; esac
tmp=".clone-$REPO_DIR"
rm -rf -- "$tmp"
git clone -- "$REPO_URL" "$tmp"
if [ -n "$REPO_REF" ]; then git -C "$tmp" checkout "$REPO_REF" --; fi
mv -- "$tmp" "$REPO_DIR"
`

const bundleScript = "cat /etc/ssl/certs/ca-certificates.crt " + caFile + " > " + bundleFile

// folderScript makes the folder a sandbox without a repository opens in, so that Paseo names
// the project after the sandbox and not "workspace". A workspace folder that has files stays
// the one to open: the plugin falls back to it (plugin/client/open.ts).
const folderScript = `if [ -z "$(ls -A)" ]; then mkdir -- "$FOLDER"; fi`

// Sandbox is the agent-sandbox object. proxyIP is the address of the proxy Service.
func (w Workspace) Sandbox(running bool, proxyIP string) (*unstructured.Unstructured, error) {
	template := w.PodTemplate(proxyIP)
	pod, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&template)
	if err != nil {
		return nil, err
	}
	mode := "Suspended"
	if running {
		mode = "Running"
	}
	u := &unstructured.Unstructured{Object: m{
		"spec": m{"operatingMode": mode, "service": true, "podTemplate": pod},
	}}
	u.SetAPIVersion("agents.x-k8s.io/v1beta1")
	u.SetKind("Sandbox")
	u.SetName(w.Name)
	u.SetNamespace(w.Namespace)
	u.SetLabels(w.labels(names.RoleSandbox))
	return u, nil
}

func (w Workspace) proxyEnv() []corev1.EnvVar {
	proxy := "http://" + names.Proxy(w.Name) + ":8080"
	// Vendor names must not go through HTTPS_PROXY: hostAliases lead them to the other proxy.
	noProxy := strings.Join(append([]string{"localhost", "127.0.0.1"}, w.Profile.VendorHosts...), ",")
	env := []corev1.EnvVar{
		{Name: "HTTPS_PROXY", Value: proxy},
		{Name: "HTTP_PROXY", Value: proxy},
		{Name: "NO_PROXY", Value: noProxy},
		{Name: "NODE_EXTRA_CA_CERTS", Value: caFile},
	}
	for _, name := range []string{"SSL_CERT_FILE", "GIT_SSL_CAINFO", "CURL_CA_BUNDLE", "CODEX_CA_CERTIFICATE"} {
		env = append(env, corev1.EnvVar{Name: name, Value: bundleFile})
	}
	return env
}

// PodTemplate is the sandbox pod. It has no DNS, through which data could leave past the
// proxy: the names it needs are in its hosts file and the proxy resolves the rest.
func (w Workspace) PodTemplate(proxyIP string) corev1.PodTemplateSpec {
	env := append(w.proxyEnv(),
		corev1.EnvVar{Name: "PASEO_SERVER_ID", Value: names.ServerID(w.UID)},
		corev1.EnvVar{Name: "PASEO_RELAY_ENABLED", Value: "false"},
		corev1.EnvVar{Name: "PASEO_HOSTNAMES", Value: "true"},
	)
	for _, g := range w.Grants {
		if g.Env != "" {
			env = append(env, corev1.EnvVar{Name: g.Env, Value: g.Placeholder()})
		}
	}

	// The image's entrypoint turns these into a provider of the harnesses.
	if w.LLM != nil {
		models, err := json.Marshal(w.LLM.Models)
		if err != nil {
			panic(err) // names and numbers always marshal
		}
		env = append(env,
			corev1.EnvVar{Name: config.EnvLLMBaseURL, Value: fmt.Sprintf("http://%s:%d/v1", w.LLM.Host, config.LiteLLMPort)},
			corev1.EnvVar{Name: config.EnvLLMKey, Value: llmPlaceholder},
			corev1.EnvVar{Name: config.EnvLLMModels, Value: string(models)},
		)
	}

	caMount := corev1.VolumeMount{Name: "ca", MountPath: "/ca", ReadOnly: true}
	bundleMount := corev1.VolumeMount{Name: "bundle", MountPath: "/bundle", ReadOnly: true}
	home := corev1.VolumeMount{Name: "data", MountPath: "/home/paseo", SubPath: "home"}
	workspace := corev1.VolumeMount{Name: "data", MountPath: "/workspace", SubPath: "workspace"}

	container := func(name string, mounts ...corev1.VolumeMount) corev1.Container {
		return corev1.Container{
			Name:      name,
			Image:     w.Profile.Image,
			Resources: w.Profile.Resources,
			SecurityContext: &corev1.SecurityContext{
				AllowPrivilegeEscalation: new(false),
				Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
			},
			VolumeMounts: mounts,
		}
	}
	bundle := container("ca-bundle", caMount, corev1.VolumeMount{Name: "bundle", MountPath: "/bundle"})
	bundle.Command = []string{"sh", "-c", bundleScript}
	if w.RepoURL == "" {
		// Done here, so that there is no container only for this.
		bundle.VolumeMounts = append(bundle.VolumeMounts, workspace)
		bundle.WorkingDir = workspace.MountPath
		bundle.Env = []corev1.EnvVar{{Name: "FOLDER", Value: w.Name}}
		bundle.Command[2] += " && " + folderScript
	}
	init := []corev1.Container{bundle}
	if w.RepoURL != "" {
		clone := container("clone", workspace, caMount, bundleMount)
		clone.Command = []string{"sh", "-c", cloneScript}
		clone.WorkingDir = workspace.MountPath
		clone.Env = append(w.proxyEnv(),
			corev1.EnvVar{Name: "HOME", Value: "/tmp"},
			corev1.EnvVar{Name: "GIT_ALLOW_PROTOCOL", Value: "https"},
			corev1.EnvVar{Name: "REPO_URL", Value: w.RepoURL},
			corev1.EnvVar{Name: "REPO_REF", Value: w.RepoRef},
			corev1.EnvVar{Name: "REPO_DIR", Value: w.RepoDir},
		)
		// $(VAR) in values would be expanded by Kubernetes.
		for i := range clone.Env {
			clone.Env[i].Value = strings.ReplaceAll(clone.Env[i].Value, "$", "$$")
		}
		init = append(init, clone)
	}

	session := container("session-server", home, workspace, caMount, bundleMount)
	session.Ports = []corev1.ContainerPort{{Name: "http", ContainerPort: SessionPort, Protocol: corev1.ProtocolTCP}}
	session.Env = env
	session.ReadinessProbe = &corev1.Probe{ProbeHandler: corev1.ProbeHandler{
		HTTPGet: &corev1.HTTPGetAction{Path: "/api/health", Port: intstr.FromString("http")},
	}}

	labels := w.labels(names.RoleSandbox)
	labels[names.NetworkLabel(names.Proxy(w.Name))] = "egress"
	labels[names.NetworkLabel(w.HomeNetwork)] = "ingress"

	spec := corev1.PodSpec{
		ImagePullSecrets:             w.PullSecrets,
		AutomountServiceAccountToken: new(false),
		EnableServiceLinks:           new(false),
		// No seccompProfile: RuntimeDefault forbids user namespaces, which Codex's sandbox needs.
		SecurityContext: &corev1.PodSecurityContext{
			RunAsNonRoot: new(true), RunAsUser: new(int64(sandboxUID)), RunAsGroup: new(int64(sandboxUID)), FSGroup: new(int64(sandboxUID)),
		},
		InitContainers: init,
		Containers:     []corev1.Container{session},
		HostAliases:    []corev1.HostAlias{{IP: proxyIP, Hostnames: append([]string{names.Proxy(w.Name)}, w.Profile.VendorHosts...)}},
		DNSPolicy:      corev1.DNSNone,
		// Nothing listens there, so a lookup fails at once instead of timing out.
		DNSConfig: &corev1.PodDNSConfig{Nameservers: []string{"127.0.0.1"}},
		Volumes: []corev1.Volume{
			{Name: "data", VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: names.Volume(w.Name)}}},
			// The certificate only: the key stays with the proxy.
			{Name: "ca", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{
				SecretName: names.CASecret(w.Name), Items: []corev1.KeyToPath{{Key: CACertKey, Path: CACertKey}},
			}}},
			{Name: "bundle", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
		},
	}
	if c := w.Profile.RuntimeClassName; c != "" {
		spec.RuntimeClassName = &c
	}
	return corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels}, Spec: spec}
}
