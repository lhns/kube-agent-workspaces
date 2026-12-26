// SPDX-License-Identifier: Apache-2.0

package render

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lhns/kube-agent-workspaces/internal/accounts"
)

// Without accounts everything is as before; with them the proxy swaps one stand-in per account.
func TestAccounts(t *testing.T) {
	plain, with := llmWorkspace(), llmWorkspace()
	empty := *with.LLM
	empty.Accounts = []Account{}
	with.LLM = &empty
	files := func(w Workspace) map[string]string { return w.ConfigMap().Data }
	if !reflect.DeepEqual(files(plain), files(with)) || !reflect.DeepEqual(plain.PodTemplate("10.0.0.9"), with.PodTemplate("10.0.0.9")) ||
		ConfigHash(files(plain), nil, plain.LLM) != ConfigHash(files(with), nil, with.LLM) ||
		!reflect.DeepEqual(plain.Deployment(1, "h"), with.Deployment(1, "h")) {
		t.Fatal("an empty list of accounts changes something")
	}

	model := []accounts.Model{{Name: "claude-opus-5-6", ContextWindow: 1000000, MaxOutputTokens: 128000}}
	with.LLM.Accounts = []Account{
		{ID: "a000000000001", Label: "Work $(HOME)", Harnesses: []string{"claude"}, Models: model, AtAnthropic: true, Key: []byte("sk-one")},
		{ID: "a000000000002", Label: "Home", Harnesses: []string{"codex"}, Models: model, Key: []byte("sk-two")},
	}
	tls := files(with)[configFileTLS]
	placeholders := []string{llmPlaceholder, "placeholder-open-model", AccountPlaceholder("a000000000001"), AccountPlaceholder("a000000000002")}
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
	if strings.Contains(tls, "sk-one") {
		t.Error("a key in the ConfigMap")
	}
	env := envOf(with.PodTemplate("10.0.0.9").Spec.Containers[0])[EnvAccounts]
	if !strings.Contains(env, `"label":"Work $$(HOME)"`) || !strings.Contains(env, `"key":"placeholder_account_a000000000002"`) || strings.Contains(env, "sk-") ||
		strings.Count(env, `"atAnthropic":true`) != 1 {
		t.Error(env)
	}
	d := with.Deployment(1, "h")
	containers := d.Spec.Template.Spec.Containers
	var names []string
	for _, e := range containers[0].Env {
		if strings.HasPrefix(e.Name, "ACCOUNT_") {
			names = append(names, e.Name+" "+e.ValueFrom.SecretKeyRef.Name+" "+e.ValueFrom.SecretKeyRef.Key)
		}
	}
	if !slices.Equal(names, []string{"ACCOUNT_A000000000001 demo-accounts a000000000001", "ACCOUNT_A000000000002 demo-accounts a000000000002"}) || len(containers[1].Env) != 0 {
		t.Error(names)
	}
	old := ConfigHash(files(with), nil, with.LLM)
	with.LLM.Accounts[0].Key = []byte("sk-new")
	if old == ConfigHash(files(with), nil, with.LLM) {
		t.Error("a new key doesn't restart the proxy")
	}
}
