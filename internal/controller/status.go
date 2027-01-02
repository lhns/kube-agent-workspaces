// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/names"
	"github.com/lhns/kube-agent-workspaces/internal/render"
)

const (
	// noRoom stands for the scheduler's report that the cluster is full.
	noRoom = "There is no room for this sandbox right now. Stop another one or ask the administrator."
	// oomShown is how long a restart for lack of memory stays in the status. The kubelet keeps
	// the last termination for the pod's life; the resync takes the message away.
	oomShown = time.Hour
)

// phaseInput is everything the phase depends on.
type phaseInput struct {
	off     bool
	problem string // blocks the workspace
	sandbox *corev1.Pod
	proxies []corev1.Pod
	proxy   *appsv1.Deployment
	// sandboxMessage explains a missing pod.
	sandboxMessage string
}

func phase(in phaseInput) (v1alpha1.Phase, string) {
	switch {
	case in.problem != "":
		return v1alpha1.PhaseError, in.problem
	case in.off:
		if in.sandbox != nil || len(in.proxies) > 0 {
			return v1alpha1.PhaseStopping, ""
		}
		return v1alpha1.PhaseOff, ""
	}
	if deploymentReady(in.proxy) && in.sandbox != nil && podReady(in.sandbox) {
		return v1alpha1.PhaseRunning, ""
	}
	// The proxy comes first: a sandbox that cannot clone is usually its consequence.
	var msgs []string
	for _, p := range in.proxies {
		msgs = append(msgs, waiting(p))
	}
	if in.sandbox != nil {
		msgs = append(msgs, waiting(*in.sandbox))
	} else {
		msgs = append(msgs, in.sandboxMessage)
	}
	msgs = slices.DeleteFunc(msgs, func(m string) bool { return m == "" })
	msgs = slices.Compact(msgs) // the proxy and the sandbox may both find no room
	return v1alpha1.PhaseStarting, strings.Join(msgs, "; ")
}

// deploymentReady reports whether the one replica of the current template is available.
func deploymentReady(d *appsv1.Deployment) bool {
	return d != nil && d.Status.ObservedGeneration >= d.Generation &&
		d.Status.UpdatedReplicas == 1 && d.Status.AvailableReplicas >= 1 && d.Status.Replicas == 1
}

func podReady(p *corev1.Pod) bool {
	return p.DeletionTimestamp.IsZero() && slices.ContainsFunc(p.Status.Conditions, func(c corev1.PodCondition) bool {
		return c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue
	})
}

// waiting says why a pod is not running, for the errors a person can act on.
func waiting(p corev1.Pod) string {
	for _, s := range slices.Concat(p.Status.InitContainerStatuses, p.Status.ContainerStatuses) {
		w := s.State.Waiting
		if w == nil || w.Reason == "PodInitializing" || w.Reason == "ContainerCreating" {
			continue
		}
		msg := fmt.Sprintf("%s: %s", s.Name, w.Reason)
		if t := s.LastTerminationState.Terminated; t != nil {
			msg += fmt.Sprintf(" (exit code %d, see the log of pod %s)", t.ExitCode, p.Name)
		} else if w.Message != "" {
			msg += ": " + w.Message
		}
		return msg
	}
	for _, c := range p.Status.Conditions {
		if c.Type == corev1.PodScheduled && c.Status == corev1.ConditionFalse {
			// Other reasons, such as a volume not bound yet, are not a full cluster.
			if c.Reason == corev1.PodReasonUnschedulable && (strings.Contains(c.Message, "Insufficient ") || strings.Contains(c.Message, "Too many pods")) {
				return noRoom
			}
			return c.Message
		}
	}
	return ""
}

// memoryKill is when a container of the pod last ended for lack of memory, or nil.
func memoryKill(p corev1.Pod) *metav1.Time {
	for _, s := range p.Status.ContainerStatuses {
		if t := s.LastTerminationState.Terminated; t != nil && t.Reason == "OOMKilled" {
			return &t.FinishedAt
		}
	}
	return nil
}

// outOfMemory says that the sandbox was restarted for lack of memory a short while ago.
func outOfMemory(p corev1.Pod, now time.Time) string {
	if at := memoryKill(p); at != nil && now.Sub(at.Time) < oomShown {
		return "The sandbox ran out of memory and restarted on " + at.UTC().Format("2 Jan at 15:04 UTC") + "."
	}
	return ""
}

// memoryRestart keeps that for as long as the pod says it: the message above goes sooner, and a
// script that it ended is still shown then.
func memoryRestart(ws *v1alpha1.Workspace, pod *corev1.Pod) {
	var at *metav1.Time
	if pod != nil {
		at = memoryKill(*pod)
	}
	c := meta.FindStatusCondition(ws.Status.Conditions, v1alpha1.ConditionMemoryRestart)
	// A condition keeps its time while its status stays.
	if c != nil && (at == nil || !c.LastTransitionTime.Equal(at)) {
		meta.RemoveStatusCondition(&ws.Status.Conditions, v1alpha1.ConditionMemoryRestart)
	}
	if at != nil {
		meta.SetStatusCondition(&ws.Status.Conditions, metav1.Condition{
			Type: v1alpha1.ConditionMemoryRestart, Status: metav1.ConditionTrue, Reason: "OOMKilled",
			Message: "the sandbox ran out of memory and restarted", LastTransitionTime: *at, ObservedGeneration: ws.Generation,
		})
	}
}

// setupFollowed says where a sandbox that is to have the setup can't get it.
func setupFollowed(ws *v1alpha1.Workspace, pod *corev1.Pod) {
	reason, message := "", ""
	if pod != nil && ws.Spec.UseSetup {
		switch shown, able := render.TakesSetup(pod); {
		case !shown:
			reason, message = v1alpha1.ReasonRestartNeeded, "stop and start the sandbox to get your setup"
		case !able:
			reason, message = v1alpha1.ReasonImageUnable, "the sandbox's image can't use your setup"
		}
	}
	if reason == "" {
		meta.RemoveStatusCondition(&ws.Status.Conditions, v1alpha1.ConditionSetupFollowed)
		return
	}
	meta.SetStatusCondition(&ws.Status.Conditions, metav1.Condition{
		Type: v1alpha1.ConditionSetupFollowed, Status: metav1.ConditionFalse, Reason: reason,
		Message: message, ObservedGeneration: ws.Generation,
	})
}

// withOutOfMemory puts the restart before the message, as it says why the agents' work was
// interrupted. It is a whole sentence, so both read by themselves.
func withOutOfMemory(restart, message string) string {
	if restart == "" || message == "" {
		return restart + message
	}
	return restart + " Also: " + message
}

// initMessage is what the clone container has to say if it succeeded: that the repository was
// not cloned.
func initMessage(p corev1.Pod) string {
	for _, s := range p.Status.InitContainerStatuses {
		if t := s.State.Terminated; s.Name == "clone" && t != nil && t.ExitCode == 0 && t.Message != "" {
			return strings.TrimSpace(t.Message)
		}
	}
	return ""
}

// cloneCondition records what the clone container said, if it has run.
func cloneCondition(conditions *[]metav1.Condition, p corev1.Pod, generation int64) {
	for _, s := range p.Status.InitContainerStatuses {
		t := s.State.Terminated
		if s.Name != "clone" || t == nil || t.ExitCode != 0 {
			continue
		}
		c := metav1.Condition{
			Type: v1alpha1.ConditionRepositoryCloned, Status: metav1.ConditionTrue, Reason: "Cloned",
			ObservedGeneration: generation,
		}
		if t.Message != "" {
			c.Status, c.Reason, c.Message = metav1.ConditionFalse, "NotCloned", strings.TrimSpace(t.Message)
		}
		meta.SetStatusCondition(conditions, c)
	}
}

func standIn(env any) bool {
	v, _ := env.(map[string]any)["value"].(string)
	return v == render.GitPlaceholder
}

// missingVariables lists the variables of the desired session container that the running pod
// does not have: a pod's environment is fixed until it is started again.
func missingVariables(desired *unstructured.Unstructured, pod *corev1.Pod) []string {
	containers, _, _ := unstructured.NestedSlice(desired.Object, "spec", "podTemplate", "spec", "containers")
	if len(containers) == 0 || len(pod.Spec.Containers) == 0 {
		return nil
	}
	env, _, _ := unstructured.NestedSlice(containers[0].(map[string]any), "env")
	var missing []string
	for _, e := range env {
		name, _ := e.(map[string]any)["name"].(string)
		// The list of hosts is only for the agents to read: not worth asking for a restart. New
		// accounts have a condition of their own (accounts.go).
		// The stand-ins for Git accounts matter once one is chosen (accountsApplied).
		if name != render.EnvAllowedHosts && name != render.EnvAccounts && name != render.EnvGitAccounts && !(name == "GH_TOKEN" && standIn(e)) && !slices.ContainsFunc(pod.Spec.Containers[0].Env, func(v corev1.EnvVar) bool { return v.Name == name }) {
			missing = append(missing, name)
		}
	}
	return missing
}

// projectsFollowed says where waiting for the projects asked for doesn't help.
func projectsFollowed(ws *v1alpha1.Workspace, pod *corev1.Pod) {
	reason, message := "", ""
	if pod != nil && len(ws.Spec.Projects) > 0 {
		switch shown, able := render.TakesProjects(pod); {
		case !shown:
			reason, message = v1alpha1.ReasonRestartNeeded, "stop and start the sandbox to set its projects up"
		case !able:
			reason, message = v1alpha1.ReasonImageUnable, "the sandbox's image can't set projects up"
		}
	}
	if reason == "" {
		meta.RemoveStatusCondition(&ws.Status.Conditions, v1alpha1.ConditionProjectsFollowed)
		return
	}
	meta.SetStatusCondition(&ws.Status.Conditions, metav1.Condition{
		Type: v1alpha1.ConditionProjectsFollowed, Status: metav1.ConditionFalse, Reason: reason,
		Message: message, ObservedGeneration: ws.Generation,
	})
}

// hasSecondUI says where a restart would bring the second interface, if the sandbox is to have it.
func hasSecondUI(ws *v1alpha1.Workspace, pod *corev1.Pod, wanted bool) {
	if !wanted || pod == nil || render.HasSecondUI(pod) {
		meta.RemoveStatusCondition(&ws.Status.Conditions, v1alpha1.ConditionSecondUI)
		return
	}
	meta.SetStatusCondition(&ws.Status.Conditions, metav1.Condition{
		Type: v1alpha1.ConditionSecondUI, Status: metav1.ConditionFalse, Reason: v1alpha1.ReasonRestartNeeded,
		Message: "stop and start the sandbox to get the second interface", ObservedGeneration: ws.Generation,
	})
}

func readyMessage(sandbox *unstructured.Unstructured) string {
	if sandbox == nil {
		return ""
	}
	conditions, _, _ := unstructured.NestedSlice(sandbox.Object, "status", "conditions")
	for _, c := range conditions {
		if m, ok := c.(map[string]any); ok && m["type"] == "Ready" && m["status"] == "False" {
			s, _ := m["message"].(string)
			return s
		}
	}
	return ""
}

func (r *Reconciler) updateStatus(ctx context.Context, ws *v1alpha1.Workspace, obs observed, problem string) error {
	var pods corev1.PodList
	if err := r.List(ctx, &pods, client.InNamespace(ws.Namespace), client.MatchingLabels{names.LabelName: ws.Name}); err != nil {
		return err
	}
	in := phaseInput{
		off:            ws.Spec.PowerState == v1alpha1.PowerOff,
		problem:        problem,
		proxy:          obs.deployment,
		sandboxMessage: readyMessage(obs.sandbox),
	}
	for _, p := range pods.Items {
		switch {
		case p.Labels[names.LabelRole] == names.RoleProxy:
			in.proxies = append(in.proxies, p)
		case p.Name == ws.Name:
			in.sandbox = &p
		}
	}

	base := ws.DeepCopy()
	st := &ws.Status
	st.Phase, st.Message = phase(in)
	if st.Message == "" {
		st.Message = obs.warning
	}
	// What has no room says that, whatever else its pods report.
	noSpace := false
	if st.Phase == v1alpha1.PhaseStarting {
		refusal, ok := obs.warning, obs.noRoom
		if !ok {
			refusal, ok = quotaMessage(replicaFailure(obs.deployment), sandboxHelp)
		}
		if !ok {
			refusal, ok = quotaMessage(in.sandboxMessage, sandboxHelp)
		}
		if ok {
			st.Message = refusal
		}
		noSpace = ok || strings.Contains(st.Message, noRoom)
	}
	if st.Message == "" && !in.off && in.sandbox != nil {
		st.Message = initMessage(*in.sandbox)
	}
	if in.problem == "" && !in.off && in.sandbox != nil && obs.sandbox != nil {
		if m := missingVariables(obs.sandbox, in.sandbox); len(m) > 0 {
			st.Message = fmt.Sprintf("stop and start the sandbox to set %s", strings.Join(m, ", "))
		}
	}
	if in.problem == "" && !in.off && in.sandbox != nil {
		st.Message = withOutOfMemory(outOfMemory(*in.sandbox, time.Now()), st.Message)
	}
	if in.sandbox != nil {
		cloneCondition(&st.Conditions, *in.sandbox, ws.Generation)
	}
	if r.Config.Accounts == nil {
		meta.RemoveStatusCondition(&st.Conditions, v1alpha1.ConditionAccountsApplied)
	} else if obs.sandbox != nil {
		accountsApplied(ws, obs.sandbox, in.sandbox)
	}
	projectsFollowed(ws, in.sandbox)
	setupFollowed(ws, in.sandbox)
	memoryRestart(ws, in.sandbox)
	hasSecondUI(ws, in.sandbox, r.Config.SecondUI != nil && r.Config.Profiles[ws.Spec.Profile].SecondUIImage != "")
	st.ServerID = names.ServerID(string(ws.UID))
	st.URL = fmt.Sprintf("http://%s.%s.svc:%d", ws.Name, ws.Namespace, render.SessionPort)
	st.PodName = ""
	if in.sandbox != nil {
		st.PodName = in.sandbox.Name
	}
	st.ObservedGeneration = ws.Generation
	ready := metav1.ConditionFalse
	if st.Phase == v1alpha1.PhaseRunning {
		ready = metav1.ConditionTrue
	}
	reason := string(st.Phase)
	if noSpace {
		reason = reasonNoRoom
	}
	meta.SetStatusCondition(&st.Conditions, metav1.Condition{
		Type: v1alpha1.ConditionReady, Status: ready, Reason: reason,
		Message: st.Message, ObservedGeneration: ws.Generation,
	})
	// The keys' controller writes cost and its condition, into the same list of conditions.
	patch := client.MergeFrom(base)
	if r.Config.LiteLLM != nil {
		patch = client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})
	} else {
		st.Cost = nil
		meta.RemoveStatusCondition(&st.Conditions, v1alpha1.ConditionModelsReady)
	}
	if equality.Semantic.DeepEqual(st, &base.Status) {
		return nil
	}
	return client.IgnoreNotFound(r.Status().Patch(ctx, ws, patch))
}
