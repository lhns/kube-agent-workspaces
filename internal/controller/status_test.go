// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
)

func TestInitMessage(t *testing.T) {
	init := func(code int32, message string) corev1.Pod {
		return corev1.Pod{Status: corev1.PodStatus{InitContainerStatuses: []corev1.ContainerStatus{
			{Name: "ca-bundle", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{}}},
			{Name: "clone", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: code, Message: message}}},
		}}}
	}
	if got := initMessage(init(0, "not cloned\n")); got != "not cloned" {
		t.Errorf("%q", got)
	}
	// A failed one is the phase's business.
	if initMessage(init(1, "boom")) != "" || initMessage(init(0, "")) != "" || initMessage(corev1.Pod{}) != "" {
		t.Error("a message without reason")
	}
}

func TestCloneCondition(t *testing.T) {
	ran := func(message string) corev1.Pod {
		return corev1.Pod{Status: corev1.PodStatus{InitContainerStatuses: []corev1.ContainerStatus{
			{Name: "clone", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: message}}},
		}}}
	}
	var conditions []metav1.Condition
	cloneCondition(&conditions, corev1.Pod{}, 1)
	if len(conditions) != 0 {
		t.Fatal(conditions)
	}
	cloneCondition(&conditions, ran("not cloned"), 1)
	if !meta.IsStatusConditionFalse(conditions, v1alpha1.ConditionRepositoryCloned) {
		t.Fatal(conditions)
	}
	cloneCondition(&conditions, ran(""), 2)
	if !meta.IsStatusConditionTrue(conditions, v1alpha1.ConditionRepositoryCloned) {
		t.Fatal(conditions)
	}
}

func TestPhase(t *testing.T) {
	ready := &corev1.Pod{Status: corev1.PodStatus{Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}}}
	waitingPod := func(name, reason, msg string) corev1.Pod {
		return corev1.Pod{Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{
			{Name: name, State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: reason, Message: msg}}},
		}}}
	}
	up := &appsv1.Deployment{Status: appsv1.DeploymentStatus{Replicas: 1, UpdatedReplicas: 1, AvailableReplicas: 1}}
	clone := waitingPod("clone", "CrashLoopBackOff", "back-off")
	for name, tc := range map[string]struct {
		in      phaseInput
		phase   v1alpha1.Phase
		message string
	}{
		"off":      {phaseInput{off: true}, v1alpha1.PhaseOff, ""},
		"stopping": {phaseInput{off: true, sandbox: ready}, v1alpha1.PhaseStopping, ""},
		"error":    {phaseInput{off: true, problem: "bad"}, v1alpha1.PhaseError, "bad"},
		"running":  {phaseInput{sandbox: ready, proxy: up}, v1alpha1.PhaseRunning, ""},
		"no pod":   {phaseInput{sandboxMessage: "quota", proxy: up}, v1alpha1.PhaseStarting, "quota"},
		"no proxy": {phaseInput{sandbox: ready}, v1alpha1.PhaseStarting, ""},
		"missing secret": {
			phaseInput{sandbox: &clone, proxies: []corev1.Pod{waitingPod("tls", "CreateContainerConfigError", `secret "x" not found`)}},
			v1alpha1.PhaseStarting, `tls: CreateContainerConfigError: secret "x" not found; clone: CrashLoopBackOff: back-off`,
		},
	} {
		if p, m := phase(tc.in); p != tc.phase || m != tc.message {
			t.Errorf("%s: %s %q", name, p, m)
		}
	}
}
