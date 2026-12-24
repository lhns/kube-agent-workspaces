// SPDX-License-Identifier: Apache-2.0

package render

import (
	"cmp"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

//go:embed hostsync.js
var hostSync string

//go:embed homeplugin.js
var homePlugin string

const (
	hostSyncKey   = "hostsync.js"
	homePluginKey = "homeplugin.js"
	workspacesKey = "workspaces.json"
	syncDir       = "/sync"
)

// Home is what rendering needs to know about one user's home server.
type Home struct {
	// User is the name of the User object.
	User, Namespace, UID string

	Config      config.Home
	PullSecrets []corev1.LocalObjectReference
	// Workspaces are the user's, by name and UID.
	Workspaces []HomeWorkspace
}

// HomeWorkspace is a sandbox by its object name and, if that differs, the owner's name for it.
type HomeWorkspace struct{ Name, UID, Plain string }

// HomeURL is where a user's home server answers inside the cluster.
func HomeURL(namespace, user string) string {
	return fmt.Sprintf("http://%s.%s.svc:%d", names.Home(user), namespace, SessionPort)
}

func (h Home) selector() map[string]string {
	return map[string]string{names.LabelUser: h.User, names.LabelRole: names.RoleHome}
}

func (h Home) meta() metav1.ObjectMeta {
	l := h.selector()
	l["app.kubernetes.io/managed-by"] = "kube-agent-workspaces"
	return metav1.ObjectMeta{Name: names.Home(h.User), Namespace: h.Namespace, Labels: l}
}

// PVC holds UI settings only, so unlike a workspace's it goes with its owner.
func (h Home) PVC() *corev1.PersistentVolumeClaim {
	pvc := &corev1.PersistentVolumeClaim{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "PersistentVolumeClaim"},
		ObjectMeta: h.meta(),
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes: []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			Resources: corev1.VolumeResourceRequirements{Requests: corev1.ResourceList{
				corev1.ResourceStorage: resource.MustParse(h.Config.Storage), // checked by config
			}},
		},
	}
	if c := h.Config.StorageClassName; c != "" {
		pvc.Spec.StorageClassName = &c
	}
	return pvc
}

// ConfigMap holds the scripts, and the list the sync works from.
func (h Home) ConfigMap() *corev1.ConfigMap {
	type entry struct {
		Name     string `json:"name"`
		ServerID string `json:"serverID"`
		Address  string `json:"address"`
	}
	list := []entry{}
	for _, w := range slices.SortedFunc(slices.Values(h.Workspaces), func(a, b HomeWorkspace) int { return cmp.Compare(a.Name, b.Name) }) {
		list = append(list, entry{cmp.Or(w.Plain, w.Name), names.ServerID(w.UID), fmt.Sprintf("%s.%s.svc:%d", w.Name, h.Namespace, SessionPort)})
	}
	b, err := json.Marshal(map[string]any{"workspaces": list})
	if err != nil {
		panic(err) // strings always marshal
	}
	return &corev1.ConfigMap{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
		ObjectMeta: h.meta(),
		Data:       map[string]string{hostSyncKey: hostSync, homePluginKey: homePlugin, workspacesKey: string(b)},
	}
}

func (h Home) Service() *corev1.Service {
	return &corev1.Service{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Service"},
		ObjectMeta: h.meta(),
		Spec: corev1.ServiceSpec{
			Selector: h.selector(),
			Ports:    []corev1.ServicePort{{Name: "http", Port: SessionPort, TargetPort: intstr.FromInt32(SessionPort), Protocol: corev1.ProtocolTCP}},
		},
	}
}

// VirtualNetwork connects the home server to the user's workspaces.
func (h Home) VirtualNetwork() *unstructured.Unstructured {
	u := &unstructured.Unstructured{Object: m{
		"spec": m{"description": "home server of a user -> the user's workspaces."},
	}}
	u.SetAPIVersion("kube-vnet.lhns.de/v1alpha1")
	u.SetKind("VirtualNetwork")
	meta := h.meta()
	u.SetName(meta.Name)
	u.SetNamespace(meta.Namespace)
	u.SetLabels(meta.Labels)
	return u
}

// Deployment runs the session server without a harness or secret, and the host sync. The
// plugin is listed in the config before the server starts.
func (h Home) Deployment() *appsv1.Deployment {
	env := []corev1.EnvVar{
		{Name: "PASEO_SERVER_ID", Value: names.ServerID(h.UID)},
		{Name: "PASEO_RELAY_ENABLED", Value: "false"},
		// Only the gateway reaches it. Without this the UI takes a TLS front door for plain HTTP.
		{Name: "PASEO_TRUSTED_PROXIES", Value: "true"},
	}
	if h.Config.PublicHost != "" {
		env = append(env, corev1.EnvVar{Name: "PASEO_HOSTNAMES", Value: h.Config.PublicHost})
	}
	container := func(name string, mounts ...corev1.VolumeMount) corev1.Container {
		return corev1.Container{
			Name:  name,
			Image: h.Config.Image,
			SecurityContext: &corev1.SecurityContext{
				AllowPrivilegeEscalation: new(false),
				Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
			},
			VolumeMounts: mounts,
		}
	}
	server := container("session-server", corev1.VolumeMount{Name: "data", MountPath: "/home/paseo"})
	server.Resources = h.Config.Resources
	server.Env = env
	server.Ports = []corev1.ContainerPort{{Name: "http", ContainerPort: SessionPort, Protocol: corev1.ProtocolTCP}}
	server.ReadinessProbe = &corev1.Probe{ProbeHandler: corev1.ProbeHandler{
		HTTPGet: &corev1.HTTPGetAction{Path: "/api/health", Port: intstr.FromString("http")},
	}}
	// The directory, not a subPath: only then do updates arrive.
	sync := container("host-sync", corev1.VolumeMount{Name: "sync", MountPath: syncDir, ReadOnly: true})
	sync.Command = []string{"node", syncDir + "/" + hostSyncKey, syncDir + "/" + workspacesKey}
	// The CLI keeps its client ID there.
	sync.Env = []corev1.EnvVar{{Name: "PASEO_HOME", Value: "/tmp/paseo"}}
	sync.Resources = corev1.ResourceRequirements{
		Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("10m"), corev1.ResourceMemory: resource.MustParse("32Mi")},
		Limits:   corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("512Mi")},
	}

	plugin := container("plugin", corev1.VolumeMount{Name: "data", MountPath: "/home/paseo"},
		corev1.VolumeMount{Name: "sync", MountPath: syncDir, ReadOnly: true})
	plugin.Command = []string{"node", syncDir + "/" + homePluginKey}
	plugin.Resources = sync.Resources

	hash := sha256.Sum256([]byte(hostSync + homePlugin))
	labels := h.meta().Labels
	labels[names.NetworkLabel(names.Home(h.User))] = "egress"
	labels[names.NetworkLabel(h.Config.GatewayNetwork)] = "ingress"

	spec := corev1.PodSpec{
		ImagePullSecrets:             h.PullSecrets,
		AutomountServiceAccountToken: new(false),
		EnableServiceLinks:           new(false),
		SecurityContext: &corev1.PodSecurityContext{
			RunAsNonRoot: new(true), RunAsUser: new(int64(sandboxUID)), RunAsGroup: new(int64(sandboxUID)), FSGroup: new(int64(sandboxUID)),
			SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
		},
		InitContainers: []corev1.Container{plugin},
		Containers:     []corev1.Container{server, sync},
		NodeSelector:   h.Config.NodeSelector,
		Tolerations:    h.Config.Tolerations,
		Affinity:       h.Config.Affinity,
		Volumes: []corev1.Volume{
			{Name: "data", VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: names.Home(h.User)}}},
			{Name: "sync", VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{
				LocalObjectReference: corev1.LocalObjectReference{Name: names.Home(h.User)},
			}}},
		},
	}
	if c := h.Config.RuntimeClassName; c != "" {
		spec.RuntimeClassName = &c
	}
	return &appsv1.Deployment{
		TypeMeta:   metav1.TypeMeta{APIVersion: "apps/v1", Kind: "Deployment"},
		ObjectMeta: h.meta(),
		Spec: appsv1.DeploymentSpec{
			Replicas: new(int32(1)),
			// The volume admits one pod at a time.
			Strategy: appsv1.DeploymentStrategy{Type: appsv1.RecreateDeploymentStrategyType},
			Selector: &metav1.LabelSelector{MatchLabels: h.selector()},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels, Annotations: map[string]string{names.AnnotationConfigHash: hex.EncodeToString(hash[:16])}},
				Spec:       spec,
			},
		},
	}
}
