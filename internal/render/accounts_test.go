// SPDX-License-Identifier: Apache-2.0

package render

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

// Whatever accounts there are, the proxy stays the same: only the sandbox's list changes.
func TestAccounts(t *testing.T) {
	files := func(w Workspace) map[string]string { return w.ConfigMap().Data }
	withAccounts := func(list ...Account) Workspace {
		w := llmWorkspace()
		llm := *w.LLM
		llm.AccountsKey, llm.Accounts = []byte("sk-made-up"), list
		w.LLM = &llm
		return w
	}
	none := withAccounts()
	some := withAccounts(
		Account{ID: "a000000000001", Label: "Work $(HOME)", Harnesses: []string{"claude"}, Models: []accounts.Model{{Name: "claude-opus-5-6"}}, AtAnthropic: true},
		Account{ID: "a000000000002", Label: "Home", Harnesses: []string{"codex"}},
	)
	hash := func(w Workspace) string { return ConfigHash(files(w), nil, w.LLM) }
	if !reflect.DeepEqual(files(none), files(some)) || hash(none) != hash(some) || !reflect.DeepEqual(none.Deployment(1, "h"), some.Deployment(1, "h")) {
		t.Fatal("an account changes the proxy")
	}
	if off := llmWorkspace(); strings.Contains(files(off)[configFileTLS], accountsPlaceholder) || hash(off) == hash(none) || off.PodTemplate("10.0.0.9").Annotations[names.AnnotationAccounts] != "" {
		t.Error("with accounts off")
	}

	tls := files(some)[configFileTLS]
	placeholders := []string{llmPlaceholder, "placeholder-open-model", accountsPlaceholder}
	for i, p := range placeholders {
		if !strings.Contains(tls, "proxy_value: "+p+"\n") {
			t.Error("the proxy doesn't replace", p)
		}
		// The proxy replaces substrings.
		for j, other := range placeholders {
			if i != j && strings.Contains(other, p) {
				t.Errorf("%s holds %s", other, p)
			}
		}
	}
	if strings.Contains(tls, "sk-made-up") {
		t.Error("a key in the ConfigMap")
	}
	// What the proxy makes of a stand-in is the key registered in LiteLLM.
	if got := strings.ReplaceAll(AccountPlaceholder("a000000000001"), accountsPlaceholder, "sk-made-up"); got != AccountKey(some.LLM.AccountsKey, "a000000000001") {
		t.Error(got)
	}
	containers := some.Deployment(1, "h").Spec.Template.Spec.Containers
	i := slices.IndexFunc(containers[0].Env, func(e corev1.EnvVar) bool { return e.Name == accountsKeyEnv })
	if i < 0 || containers[0].Env[i].ValueFrom.SecretKeyRef.Name != "demo-accounts" || len(containers[1].Env) != 0 {
		t.Error("the key's variable")
	}

	pod := some.PodTemplate("10.0.0.9")
	list := pod.Annotations[names.AnnotationAccounts]
	if !strings.Contains(list, `"label":"Work $(HOME)"`) || !strings.Contains(list, `"key":"placeholder_account_a000000000002"`) || strings.Contains(list, "sk-") ||
		strings.Count(list, `"atAnthropic":true`) != 1 {
		t.Error(list)
	}
	// The same for an image from before the file, where Kubernetes would expand $(...).
	if env := envOf(pod.Spec.Containers[0])[EnvAccounts]; strings.ReplaceAll(env, "$$", "$") != list {
		t.Error(env)
	}
	// Without accounts an empty list, so that the last one can go, and no variable.
	empty := none.PodTemplate("10.0.0.9")
	if _, ok := envOf(empty.Spec.Containers[0])[EnvAccounts]; ok || empty.Annotations[names.AnnotationAccounts] != "[]" {
		t.Error(empty.Annotations)
	}
	i = slices.IndexFunc(empty.Spec.Volumes, func(v corev1.Volume) bool { return v.Name == "accounts" })
	if i < 0 || empty.Spec.Volumes[i].DownwardAPI.Items[0].FieldRef.FieldPath != "metadata.annotations['"+names.AnnotationAccounts+"']" {
		t.Error("the list isn't shown to the sandbox")
	}
}

// Only a pod that shows the list, of an image that follows it.
func TestTakesAccounts(t *testing.T) {
	pod := func(message string, volumes ...corev1.Volume) *corev1.Pod {
		return &corev1.Pod{Spec: corev1.PodSpec{Volumes: volumes}, Status: corev1.PodStatus{InitContainerStatuses: []corev1.ContainerStatus{
			{Name: bundleContainer, State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: message}}},
		}}}
	}
	list := corev1.Volume{Name: "accounts"}
	if !TakesAccounts(pod(takesAccounts+"\n", list)) {
		t.Error("a current one")
	}
	if TakesAccounts(pod("", list)) || TakesAccounts(pod(takesAccounts)) || TakesAccounts(&corev1.Pod{}) {
		t.Error("an older image or pod")
	}
}
