// SPDX-License-Identifier: Apache-2.0

package render

import (
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	"github.com/lhns/kube-agent-workspaces/internal/names"
)

// The setup's volume is projected, may be missing and is mounted whole: a subPath would never
// change, and Kata loses the file of a plain ConfigMap volume.
func TestSetupVolume(t *testing.T) {
	w := testWorkspace()
	w.Setup = "abc"
	tpl := w.PodTemplate("10.0.0.9")
	if tpl.Annotations[names.AnnotationSetup] != "abc" {
		t.Error(tpl.Annotations)
	}
	i := slices.IndexFunc(tpl.Spec.Volumes, func(v corev1.Volume) bool { return v.Name == setupVolume })
	p := tpl.Spec.Volumes[i].Projected
	if p == nil || p.Sources[0].ConfigMap.Name != names.Setup(w.Name) || !*p.Sources[0].ConfigMap.Optional || len(p.Sources[0].ConfigMap.Items) != 0 {
		t.Errorf("%+v", tpl.Spec.Volumes[i])
	}
	m := tpl.Spec.Containers[0].VolumeMounts
	j := slices.IndexFunc(m, func(m corev1.VolumeMount) bool { return m.Name == setupVolume })
	if m[j].MountPath != "/etc/kaw/setup" || m[j].SubPath != "" || !m[j].ReadOnly {
		t.Errorf("%+v", m[j])
	}
	w.Setup = ""
	if _, there := w.PodTemplate("10.0.0.9").Annotations[names.AnnotationSetup]; there {
		t.Error("a version without a ConfigMap")
	}
	if !strings.Contains(bundleScript, "/etc/kaw/setup.js ] || echo setup") {
		t.Error("the image doesn't say whether it follows the setup")
	}
}

func TestTakesSetup(t *testing.T) {
	said := func(words string) *corev1.Pod {
		p := &corev1.Pod{Spec: corev1.PodSpec{Volumes: []corev1.Volume{{Name: setupVolume}}}}
		p.Status.InitContainerStatuses = []corev1.ContainerStatus{{Name: bundleContainer,
			State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: words}}}}
		return p
	}
	for words, able := range map[string]bool{"live-accounts projects setup\n": true, "live-accounts projects\n": false} {
		if shown, got := TakesSetup(said(words)); !shown || got != able {
			t.Error(words, shown, got)
		}
	}
	if shown, able := TakesSetup(&corev1.Pod{}); shown || !able {
		t.Error("a pod from before, before its image has said anything")
	}
}
