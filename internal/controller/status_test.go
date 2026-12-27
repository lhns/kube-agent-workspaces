// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"slices"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/render"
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
	unschedulable := func(message string) *corev1.Pod {
		return &corev1.Pod{Status: corev1.PodStatus{Conditions: []corev1.PodCondition{{
			Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Reason: corev1.PodReasonUnschedulable, Message: message,
		}}}}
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
		"no room": {
			phaseInput{sandbox: unschedulable("0/3 nodes are available: 3 Insufficient memory."),
				proxies: []corev1.Pod{*unschedulable("0/3 nodes are available: 3 Too many pods.")}},
			v1alpha1.PhaseStarting, noRoom,
		},
		// Not a full cluster: the scheduler's own words say more.
		"unbound volume": {
			phaseInput{sandbox: unschedulable("pod has unbound immediate PersistentVolumeClaims"), proxy: up},
			v1alpha1.PhaseStarting, "pod has unbound immediate PersistentVolumeClaims",
		},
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

func TestOutOfMemory(t *testing.T) {
	now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	pod := func(reason string, ago time.Duration) corev1.Pod {
		return corev1.Pod{Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{
			Name: "session-server",
			LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
				Reason: reason, FinishedAt: metav1.NewTime(now.Add(-ago)),
			}},
		}}}}
	}
	want := "The sandbox ran out of memory and restarted on 24 Dec at 14:30 UTC."
	if got := outOfMemory(pod("OOMKilled", 30*time.Minute), now); got != want {
		t.Errorf("%q", got)
	}
	// Another message stays.
	if got := withOutOfMemory(want, "stop and start the sandbox to set X"); got != want+" Also: stop and start the sandbox to set X" {
		t.Errorf("both messages: %q", got)
	}
	if withOutOfMemory("", "x") != "x" || withOutOfMemory(want, "") != want {
		t.Error("one message alone changed")
	}
	if got := outOfMemory(pod("OOMKilled", 2*time.Hour), now); got != "" {
		t.Errorf("an old one stays: %q", got)
	}
	if outOfMemory(pod("Error", time.Minute), now) != "" || outOfMemory(corev1.Pod{}, now) != "" {
		t.Error("a message without reason")
	}
}

func TestMissingVariables(t *testing.T) {
	desired := &unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{"podTemplate": map[string]any{"spec": map[string]any{
		"containers": []any{map[string]any{"env": []any{map[string]any{"name": "NEW"}, map[string]any{"name": render.EnvAllowedHosts}}}},
	}}}}}
	// The list of hosts is for the agents' information: not worth asking for a restart.
	got := missingVariables(desired, &corev1.Pod{Spec: corev1.PodSpec{Containers: []corev1.Container{{}}}})
	if !slices.Equal(got, []string{"NEW"}) {
		t.Error(got)
	}
}

// A pod whose list of accounts is behind needs a restart only where nothing follows the list.
func TestAccountsApplied(t *testing.T) {
	w := render.Workspace{Name: "demo", LLM: &render.LLM{AccountsKey: []byte("sk-x"), Accounts: []render.Account{{ID: "a000000000001", Label: "New"}}}}
	desired, err := w.Sandbox(true, "10.0.0.9")
	if err != nil {
		t.Fatal(err)
	}
	w.LLM.Accounts = nil
	pod := &corev1.Pod{Spec: w.PodTemplate("10.0.0.9").Spec}
	stale := func(ws *v1alpha1.Workspace) bool {
		accountsApplied(ws, desired, pod)
		return meta.IsStatusConditionFalse(ws.Status.Conditions, v1alpha1.ConditionAccountsApplied)
	}
	ws := &v1alpha1.Workspace{}
	if !stale(ws) {
		t.Error("an older image shows no need of a restart")
	}
	pod.Status.InitContainerStatuses = []corev1.ContainerStatus{{Name: "ca-bundle", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: "live-accounts\n"}}}}
	if stale(ws) {
		t.Error("a sandbox that follows the list is to be restarted")
	}
	if initMessage(*pod) != "" {
		t.Error("the user is told", initMessage(*pod))
	}
}

// Waiting for projects doesn't help where the pod isn't shown them or the image can't make them.
func TestProjectsFollowed(t *testing.T) {
	ws := &v1alpha1.Workspace{Spec: v1alpha1.WorkspaceSpec{Projects: []v1alpha1.Project{{ID: "p000000000001"}}}}
	reason := func(ws *v1alpha1.Workspace, pod *corev1.Pod) string {
		projectsFollowed(ws, pod)
		if c := meta.FindStatusCondition(ws.Status.Conditions, v1alpha1.ConditionProjectsFollowed); c != nil {
			return c.Reason
		}
		return ""
	}
	says := func(message string) *corev1.Pod {
		return &corev1.Pod{Spec: render.Workspace{Name: "demo"}.PodTemplate("10.0.0.9").Spec, Status: corev1.PodStatus{InitContainerStatuses: []corev1.ContainerStatus{
			{Name: "ca-bundle", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: message}}},
		}}}
	}
	starting := says("")
	starting.Status = corev1.PodStatus{}
	for want, pod := range map[string]*corev1.Pod{v1alpha1.ReasonRestartNeeded: {}, v1alpha1.ReasonImageUnable: says("live-accounts\n")} {
		if got := reason(ws, pod); got != want {
			t.Error(got, "for", want)
		}
	}
	for name, pod := range map[string]*corev1.Pod{"able": says("live-accounts\nprojects\n"), "starting": starting, "off": nil} {
		if got := reason(ws, pod); got != "" {
			t.Error(name, got)
		}
	}
	if got := reason(&v1alpha1.Workspace{}, &corev1.Pod{}); got != "" {
		t.Error("without projects", got)
	}
}

// Only a running pod from before the interface was on for it needs a restart.
func TestHasSecondUI(t *testing.T) {
	w := render.Workspace{Name: "demo"}
	w.Profile.SecondUIImage = "img:2"
	before := &corev1.Pod{Spec: w.PodTemplate("10.0.0.9").Spec}
	w.SecondUI = true
	after := &corev1.Pod{Spec: w.PodTemplate("10.0.0.9").Spec}
	ws := &v1alpha1.Workspace{}
	for _, tc := range []struct {
		name   string
		pod    *corev1.Pod
		wanted bool
		want   bool
	}{{"before", before, true, true}, {"after", after, true, false}, {"before again", before, true, true}, {"off", nil, true, false}, {"not wanted", before, false, false}} {
		hasSecondUI(ws, tc.pod, tc.wanted)
		if got := meta.IsStatusConditionFalse(ws.Status.Conditions, v1alpha1.ConditionSecondUI); got != tc.want {
			t.Error(tc.name, got)
		}
	}
}
