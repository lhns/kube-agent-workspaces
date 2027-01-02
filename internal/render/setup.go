// SPDX-License-Identifier: Apache-2.0

package render

import (
	"slices"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lhns/kube-agent-workspaces/internal/names"
)

// The owner's setup reaches a sandbox as a file of its own ConfigMap (ADR 0046,
// docs/research/setup-api.md).
const (
	setupVolume = "setup"
	setupDir    = "/etc/kaw/setup"
	SetupFile   = "setup.json"

	takesSetup = "setup"
)

// SetupConfigMap holds setup.json. As binary data, which no client writes six times as long.
func (w Workspace) SetupConfigMap(data []byte, version string) *corev1.ConfigMap {
	meta := w.meta(names.Setup(w.Name), names.RoleSandbox)
	meta.Annotations = map[string]string{names.AnnotationSetup: version}
	return &corev1.ConfigMap{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
		ObjectMeta: meta,
		BinaryData: map[string][]byte{SetupFile: data},
	}
}

// addSetup mounts it, whole, so that changes arrive. Projected, as Kata loses the file of a plain
// ConfigMap volume at its first change; optional, as a sandbox starts without it too.
func (w Workspace) addSetup(spec *corev1.PodSpec, annotations map[string]string) {
	spec.Volumes = append(spec.Volumes, corev1.Volume{Name: setupVolume, VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{
		Sources: []corev1.VolumeProjection{{ConfigMap: &corev1.ConfigMapProjection{
			LocalObjectReference: corev1.LocalObjectReference{Name: names.Setup(w.Name)},
			Optional:             new(true),
		}}},
	}}})
	spec.Containers[0].VolumeMounts = append(spec.Containers[0].VolumeMounts, corev1.VolumeMount{Name: setupVolume, MountPath: setupDir, ReadOnly: true})
	// Its change makes the kubelet look at the ConfigMap at once.
	if w.Setup != "" {
		annotations[names.AnnotationSetup] = w.Setup
	}
}

// TakesSetup reports whether the running sandbox is shown a setup, and whether its image follows
// it. Before the image has said so, it is taken to.
func TakesSetup(p *corev1.Pod) (shown, able bool) {
	says, said := imageSays(p)
	return hasVolume(p, setupVolume), !said || slices.Contains(says, takesSetup)
}
