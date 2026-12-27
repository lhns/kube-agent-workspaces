// SPDX-License-Identifier: Apache-2.0

package render

import (
	"reflect"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/lhns/kube-agent-workspaces/internal/names"
)

func TestSecondUIPod(t *testing.T) {
	w := testWorkspace()
	w.Profile.Resources = corev1.ResourceRequirements{
		Requests: corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("2Gi")},
		Limits:   corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("6Gi")},
	}
	plain := w.PodTemplate("10.0.0.9")

	// Off, or a profile without an image for it: the pod is as before.
	off := w
	off.Profile.SecondUIImage = "img:2"
	on := w
	on.SecondUI = true
	for name, pod := range map[string]corev1.PodTemplateSpec{"off": off.PodTemplate("10.0.0.9"), "no image": on.PodTemplate("10.0.0.9")} {
		if !reflect.DeepEqual(pod, plain) {
			t.Error(name, "differs:", pod)
		}
	}

	on.Profile.SecondUIImage = "img:2"
	p := on.PodTemplate("10.0.0.9")
	for _, c := range append(p.Spec.InitContainers, p.Spec.Containers...) {
		if c.Image != "img:2" {
			t.Error("image of", c.Name, c.Image)
		}
	}
	// test/e1-isolation.sh and the chart's network go by these.
	if p.Labels["kube-vnet/net.boxes"] != "ingress" || p.Labels[names.NetworkLabel(w.HomeNetwork)] != "ingress" ||
		p.Labels["workspaces.lhns.github.io/role"] != "sandbox" || p.Labels["kube-vnet/net.gateway"] != "" {
		t.Error("labels", p.Labels)
	}
	session := p.Spec.Containers[0]
	if n := len(session.Ports); n != 2 || session.Ports[1].ContainerPort != 3773 {
		t.Error("ports", session.Ports)
	}
	if got := session.Resources.Requests[corev1.ResourceMemory]; got.Cmp(resource.MustParse("2560Mi")) != 0 {
		t.Error("request", got.String())
	}
	// The profile is shared: it must not grow with each sandbox.
	if got := on.Profile.Resources.Requests[corev1.ResourceMemory]; got.String() != "2Gi" {
		t.Error("the profile changed:", got.String())
	}

	on.Profile.Resources.Limits[corev1.ResourceMemory] = resource.MustParse("2Gi")
	got := on.PodTemplate("10.0.0.9").Spec.Containers[0].Resources.Requests[corev1.ResourceMemory]
	if got.String() != "2Gi" {
		t.Error("over the limit:", got.String())
	}
}
