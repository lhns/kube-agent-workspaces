// SPDX-License-Identifier: Apache-2.0

// Package render builds the objects of a workspace and of a user's home server.
package render

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

const (
	SessionPort = 6767

	sandboxUID = 1000 // the image's paseo user

	// SecondUIPort is where the second interface's server listens (ADR 0040), and ProjectsPort
	// where a sandbox tells how far the projects asked for are (ADR 0041, image/projects.js).
	SecondUIPort = 3773
	ProjectsPort = 3775
	// BoxesNetwork is the kube-vnet network through which the gateway reaches both. Sandboxes
	// and home servers never share a network.
	BoxesNetwork = "boxes"
	// secondUIMemory is what that server needs in a sandbox beside everything else.
	secondUIMemory = "512Mi"

	// EnvAllowedHosts tells the agents which hosts they can reach (image/agent-notes.md).
	EnvAllowedHosts = "KAW_ALLOWED_HOSTS"

	caFile     = "/ca/ca.crt"     // our CA alone
	bundleFile = "/bundle/ca.pem" // the system's CAs and ours
)

// Workspace is what rendering needs to know about one workspace.
type Workspace struct {
	Name, Namespace, UID string
	// Plain is the owner's name of the sandbox, if that is not Name. It is for what a person sees.
	Plain string
	// Owner is the name of the owner's User object.
	Owner string

	Profile config.Profile
	Grants  []config.Grant
	// Git are the servers opened for reading, besides what profile and grants reach.
	Git []config.GitServer
	// Accounts are the Git accounts of the sandbox.
	Accounts   Git
	ProxyImage string
	// HomeNetwork is the kube-vnet network of the owner's home server.
	HomeNetwork string
	PullSecrets []corev1.LocalObjectReference
	// LLM is nil without LiteLLM.
	LLM *LLM
	// SecondUI: the second interface is on.
	SecondUI bool
	// Projects are those asked for in it.
	Projects []v1alpha1.Project
	// UseSetup is the switch "Use my setup", and Setup the version of what the sandbox's
	// ConfigMap holds of it, "" before there is one.
	UseSetup bool
	Setup    string

	// RepoURL, RepoRef and RepoDir are empty without a repository.
	RepoURL, RepoRef, RepoDir string
}

// RepositoryAnnotations are what the volume keeps of the repository; nil without one.
func (w Workspace) RepositoryAnnotations() map[string]string {
	if w.RepoURL == "" {
		return nil
	}
	return names.RepositoryAnnotations(w.RepoURL, w.RepoRef)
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
	meta.Annotations = w.RepositoryAnnotations()
	if w.UseSetup {
		if meta.Annotations == nil {
			meta.Annotations = map[string]string{}
		}
		meta.Annotations[names.AnnotationUseSetup] = "true"
	}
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

// cloneScript clones the sandbox's repository unless its folder holds one. It gets everything as
// variables, so URL and ref stay data. It clones aside and then moves the content into the folder,
// .git last, so a broken clone is not taken for a finished one. The folder itself stays, as a
// terminal or Paseo may have it open; one with other files is left alone. A few attempts cover
// passing network errors. The init container runs it.
const cloneScript = `set -eu
[ -e "$KAW_REPO_DIR/.git" ] && exit 0
empty() {
  [ ! -e "$KAW_REPO_DIR" ] && return
  [ -d "$KAW_REPO_DIR" ] && [ -z "$(ls -A -- "$KAW_REPO_DIR")" ] && return
  echo "$KAW_REPO_DIR has files in it, so the repository was not cloned there" >&2
  exit 1
}
empty
case "$KAW_REPO_REF" in -*) echo "ref must not start with -" >&2; exit 1 ;; esac
tmp=".clone-$KAW_REPO_DIR"
trap 'rm -rf -- "$tmp"' EXIT
for try in 1 2 3; do
  rm -rf -- "$tmp"
  git clone -- "$KAW_REPO_URL" "$tmp" && break
  [ "$try" != 3 ] || exit 1
  sleep "${KAW_CLONE_PAUSE:-3}"
done
if [ -n "$KAW_REPO_REF" ]; then git -C "$tmp" checkout "$KAW_REPO_REF" --; fi
# A clone takes a while: something may have been written there meanwhile.
empty
mkdir -p -- "$KAW_REPO_DIR"
for f in "$tmp"/* "$tmp"/.[!.]* "$tmp"/..?*; do
  { [ -e "$f" ] || [ -L "$f" ]; } && [ "$f" != "$tmp/.git" ] || continue
  mv -- "$f" "$KAW_REPO_DIR"/
done
mv -- "$tmp/.git" "$KAW_REPO_DIR"/
`

// initCloneScript runs cloneScript, its first argument. It never fails: a private repository
// can only be cloned after signing in, which needs a started sandbox. The folder is there either
// way, so that the sandbox opens in the same one before and after.
const initCloneScript = `# The proxy starts at the same time as the sandbox: wait while nothing answers there (curl
# exit codes 7 and 28), not for any particular answer.
n=0
while [ -n "${HTTPS_PROXY:-}" ] && [ "$n" -lt 30 ]; do
  curl -s -o /dev/null --max-time 2 --noproxy '*' "$HTTPS_PROXY" && break
  case $? in 7 | 28) ;; *) break ;; esac
  n=$((n+1))
  sleep 2
done
sh -c "$1" && exit 0
mkdir -p -- "$KAW_REPO_DIR" || true
message="` + notCloned + `"
[ -z "${KAW_GIT_ACCOUNTS:-}" ] || message="$message: for a private one, choose an account under Access and restart the sandbox"
echo "$message" | tee /dev/termination-log >&2
exit 0
`

// notCloned becomes the sandbox's status message.
const notCloned = "the repository was not cloned at the last start"

// bundleScript also says what the image follows while it runs, changed accounts, projects and
// the setup: only the image itself knows (TakesAccounts, TakesProjects, TakesSetup).
const bundleScript = "cat /etc/ssl/certs/ca-certificates.crt " + caFile + " > " + bundleFile +
	" && { [ ! -e /etc/kaw/accounts-live.sh ] || echo " + takesAccounts +
	"; [ ! -e /etc/kaw/projects.js ] || echo " + takesProjects +
	"; [ ! -e /etc/kaw/setup.js ] || echo " + takesSetup + "; } > /dev/termination-log"

const (
	bundleContainer = "ca-bundle"
	takesAccounts   = "live-accounts"
	takesProjects   = "projects"

	accountsDir  = "/etc/kaw/accounts"
	accountsFile = "accounts.json"
	projectsDir  = "/etc/kaw/projects"
	projectsFile = "projects.json"
)

// imageSays returns what the image said of itself at the pod's start, and whether it has.
func imageSays(p *corev1.Pod) ([]string, bool) {
	for _, s := range p.Status.InitContainerStatuses {
		if s.Name == bundleContainer && s.State.Terminated != nil {
			return strings.Fields(s.State.Terminated.Message), true
		}
	}
	return nil, false
}

func hasVolume(p *corev1.Pod, name string) bool {
	return slices.ContainsFunc(p.Spec.Volumes, func(v corev1.Volume) bool { return v.Name == name })
}

// HasSecondUI reports whether the pod was made with the second interface.
func HasSecondUI(p *corev1.Pod) bool {
	return slices.ContainsFunc(p.Spec.Containers, func(c corev1.Container) bool {
		return slices.ContainsFunc(c.Ports, func(p corev1.ContainerPort) bool { return p.ContainerPort == SecondUIPort })
	})
}

// TakesProjects reports whether the running sandbox is shown the projects asked for, and
// whether its image can make them. Before the image has said so, it is taken to.
func TakesProjects(p *corev1.Pod) (shown, able bool) {
	says, said := imageSays(p)
	return hasVolume(p, "projects"), !said || slices.Contains(says, takesProjects)
}

// TakesAccounts reports whether the running sandbox takes a changed list of accounts without a
// restart: its pod shows the list and its image follows it.
func TakesAccounts(p *corev1.Pod) bool {
	says, _ := imageSays(p)
	return slices.Contains(says, takesAccounts) && hasVolume(p, "accounts")
}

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
	// The sandbox's own addresses, which Node's proxy support sends to the proxy unless named.
	// Node, curl and Python each match an IPv6 address with or without brackets, not both.
	local := []string{"localhost", "127.0.0.1", "0.0.0.0", "::1", "[::1]"}
	noProxy := strings.Join(append(local, w.Profile.VendorHosts...), ",")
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

// reachableHosts lists what either proxy lets through, apart from the model proxy, which the
// harnesses are set up for.
func (w Workspace) reachableHosts() string {
	hosts := append(config.TLSHosts(w.Profile, w.Grants), w.Profile.VendorHosts...)
	slices.Sort(hosts)
	return strings.Join(slices.Compact(hosts), " ")
}

func (w Workspace) repositoryEnv() []corev1.EnvVar {
	return []corev1.EnvVar{
		{Name: "KAW_REPO_URL", Value: w.RepoURL},
		{Name: "KAW_REPO_REF", Value: w.RepoRef},
		{Name: "KAW_REPO_DIR", Value: w.RepoDir},
	}
}

// escaped keeps Kubernetes from expanding $(VAR) in the values.
func escaped(env []corev1.EnvVar) []corev1.EnvVar {
	for i := range env {
		env[i].Value = strings.ReplaceAll(env[i].Value, "$", "$$")
	}
	return env
}

// PodTemplate is the sandbox pod. It has no DNS, through which data could leave past the
// proxy: the names it needs are in its hosts file and the proxy resolves the rest.
func (w Workspace) PodTemplate(proxyIP string) corev1.PodTemplateSpec {
	// A profile without an image for it has no second interface.
	second := w.SecondUI && w.Profile.SecondUIImage != ""
	if second {
		w.Profile.Image = w.Profile.SecondUIImage
	}
	env := append(w.proxyEnv(),
		corev1.EnvVar{Name: "PASEO_SERVER_ID", Value: names.ServerID(w.UID)},
		corev1.EnvVar{Name: "PASEO_RELAY_ENABLED", Value: "false"},
		corev1.EnvVar{Name: "PASEO_HOSTNAMES", Value: "true"},
		corev1.EnvVar{Name: EnvAllowedHosts, Value: w.reachableHosts()},
	)
	env = append(env, w.gitEnv()...)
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
		// For images from before the file, which the others prefer.
		if len(w.LLM.Accounts) > 0 {
			// The labels are the user's: Kubernetes must not expand them.
			env = append(env, escaped([]corev1.EnvVar{{Name: EnvAccounts, Value: w.LLM.accounts()}})...)
		}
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
	bundle := container(bundleContainer, caMount, corev1.VolumeMount{Name: "bundle", MountPath: "/bundle"})
	bundle.Command = []string{"sh", "-c", bundleScript}
	init := []corev1.Container{bundle}
	if w.RepoURL != "" {
		clone := container("clone", workspace, caMount, bundleMount)
		clone.Command = []string{"sh", "-c", initCloneScript, "sh", cloneScript}
		clone.WorkingDir = workspace.MountPath
		clone.Env = escaped(append(append(append(w.proxyEnv(), w.gitEnv()...),
			corev1.EnvVar{Name: "HOME", Value: "/tmp"},
			corev1.EnvVar{Name: "GIT_ALLOW_PROTOCOL", Value: "https"},
			corev1.EnvVar{Name: "GIT_TERMINAL_PROMPT", Value: "0"},
			// A stalled transfer must not hold the start up.
			corev1.EnvVar{Name: "GIT_HTTP_LOW_SPEED_LIMIT", Value: "1000"},
			corev1.EnvVar{Name: "GIT_HTTP_LOW_SPEED_TIME", Value: "30"},
		), w.repositoryEnv()...))
		init = append(init, clone)
	}

	session := container("session-server", home, workspace, caMount, bundleMount)
	session.Ports = []corev1.ContainerPort{{Name: "http", ContainerPort: SessionPort, Protocol: corev1.ProtocolTCP}}
	session.Env = env
	if w.Accounts.StandIns {
		session.VolumeMounts = append(session.VolumeMounts, corev1.VolumeMount{Name: "git", MountPath: gitConfigDir, ReadOnly: true})
	}
	// Asked every second, because the user waits for the first answer. Only after 30 s without one
	// is it unready, as with Kubernetes' own values: a busy sandbox stays reachable.
	session.ReadinessProbe = &corev1.Probe{ProbeHandler: corev1.ProbeHandler{
		HTTPGet: &corev1.HTTPGetAction{Path: "/api/health", Port: intstr.FromString("http")},
	}, PeriodSeconds: 1, FailureThreshold: 30}

	labels := w.labels(names.RoleSandbox)
	labels[names.NetworkLabel(names.Proxy(w.Name))] = "egress"
	labels[names.NetworkLabel(w.HomeNetwork)] = "ingress"
	labels[names.NetworkLabel(BoxesNetwork)] = "ingress"
	if second {
		session.Ports = append(session.Ports, corev1.ContainerPort{Name: "second-ui", ContainerPort: SecondUIPort, Protocol: corev1.ProtocolTCP})
		session.Resources = moreMemory(session.Resources, resource.MustParse(secondUIMemory))
	}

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
	if w.Accounts.StandIns {
		// Projected, because Kata loses the file of a plain ConfigMap volume at its first change
		// (docs/test-results.md).
		spec.Volumes = append(spec.Volumes, corev1.Volume{Name: "git", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{
			Sources: []corev1.VolumeProjection{{ConfigMap: &corev1.ConfigMapProjection{
				LocalObjectReference: corev1.LocalObjectReference{Name: names.Git(w.Name)},
			}}},
		}}})
	}
	annotations := map[string]string{}
	// An annotation in place of a ConfigMap: agent-sandbox copies it to the running pod, and the
	// kubelet shows the change within seconds, not after a minute (ADR 0038).
	show := func(volume, dir, file, annotation, content string) {
		annotations[annotation] = content
		mounts := &spec.Containers[0].VolumeMounts
		*mounts = append(*mounts, corev1.VolumeMount{Name: volume, MountPath: dir, ReadOnly: true})
		spec.Volumes = append(spec.Volumes, corev1.Volume{Name: volume, VolumeSource: corev1.VolumeSource{DownwardAPI: &corev1.DownwardAPIVolumeSource{
			Items: []corev1.DownwardAPIVolumeFile{{Path: file, FieldRef: &corev1.ObjectFieldSelector{
				FieldPath: "metadata.annotations['" + annotation + "']",
			}}},
		}}})
	}
	if w.LLM != nil && len(w.LLM.AccountsKey) > 0 {
		show("accounts", accountsDir, accountsFile, names.AnnotationAccounts, w.LLM.accounts())
	}
	show("projects", projectsDir, projectsFile, names.AnnotationProjects, w.projects())
	w.addSetup(&spec, annotations)
	// Shown by shells and the session server. Only where it differs, so that other pods stay.
	if w.Plain != "" && w.Plain != w.Name && w.Plain != "localhost" {
		spec.Hostname = w.Plain
	}
	if c := w.Profile.RuntimeClassName; c != "" {
		spec.RuntimeClassName = &c
	}
	return corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: labels, Annotations: annotations}, Spec: spec}
}

// moreMemory raises a request of memory, but never over the limit. Without a request there is
// nothing to raise: the limit is then what is requested.
func moreMemory(r corev1.ResourceRequirements, more resource.Quantity) corev1.ResourceRequirements {
	// The profile's maps are shared by all its sandboxes.
	r = *r.DeepCopy()
	request, ok := r.Requests[corev1.ResourceMemory]
	if !ok {
		return r
	}
	request.Add(more)
	if limit, ok := r.Limits[corev1.ResourceMemory]; ok && request.Cmp(limit) > 0 {
		request = limit
	}
	r.Requests[corev1.ResourceMemory] = request
	return r
}

// projects is the list of the projects asked for as image/projects.js reads it.
func (w Workspace) projects() string {
	type project struct {
		ID            string               `json:"id"`
		Attempt       int32                `json:"attempt"`
		Kind          v1alpha1.ProjectKind `json:"kind"`
		Name          string               `json:"name"`
		Folder        string               `json:"folder"`
		URL           string               `json:"url,omitempty"`
		Branch        string               `json:"branch,omitempty"`
		AccessChanged bool                 `json:"accessChanged,omitempty"`
	}
	out := make([]project, len(w.Projects))
	for i, p := range w.Projects {
		out[i] = project{p.ID, p.Attempt, p.Kind, p.Name, p.Folder, p.URL, p.Branch, p.AccessChanged}
	}
	b, err := json.Marshal(out)
	if err != nil {
		panic(err) // strings and numbers always marshal
	}
	return string(b)
}

// EnvAccounts lists the owner's accounts for the image (litellm-setup.js). Absent without any.
const EnvAccounts = "KAW_ACCOUNTS"

// accounts is the list of the accounts as the image reads it, with stand-ins for their keys.
func (l *LLM) accounts() string {
	type account struct {
		ID          string           `json:"id"`
		Label       string           `json:"label"`
		Harnesses   []string         `json:"harnesses"`
		Models      []accounts.Model `json:"models"`
		AtAnthropic bool             `json:"atAnthropic,omitempty"`
		Key         string           `json:"key"`
	}
	out := make([]account, len(l.Accounts))
	for i, a := range l.Accounts {
		out[i] = account{a.ID, a.Label, a.Harnesses, a.Models, a.AtAnthropic, AccountPlaceholder(a.ID)}
	}
	b, err := json.Marshal(out)
	if err != nil {
		panic(err) // names and numbers always marshal
	}
	return string(b)
}
