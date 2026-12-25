// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/lhns/kube-agent-workspaces/internal/config"
)

var litellmValues = []string{
	"--set", "litellm.enabled=true", "--set", "litellm.existingSecret=llm-secrets",
	"--set", "litellm.workspaceBudget=10", "--set", "litellm.userBudget=20.5",
	"--set", "litellm.models[0].name=m", "--set", "litellm.models[0].model=openai/m",
	"--set", "litellm.models[0].apiBase=https://api.example.com/v1",
	"--set", "litellm.models[0].apiKey.name=provider", "--set", "litellm.models[0].apiKey.key=key",
}

func TestChartLiteLLM(t *testing.T) {
	off, err := renderChart(t)
	if err != nil || strings.Contains(strings.ToLower(off), "litellm") {
		t.Fatal("LiteLLM shows while off", err)
	}
	out, err := renderChart(t, litellmValues...)
	if err != nil {
		t.Fatal(err, out)
	}
	for _, want := range []string{
		"block_requests_for_models_without_pricing: true", "custom_auth_run_common_checks: true",
		"api_base: \"https://api.example.com/v1\"", "name: LITELLM_MASTER_KEY", "kube-vnet/net.litellm: egress",
		"name: PROVIDER_KEY_0", "helm.sh/resource-policy: keep", "workspaceBudget: \"10\"", "userBudget: \"20.5\"",
	} {
		if !strings.Contains(out, want) {
			t.Error("misses", want)
		}
	}
	// A comment warns of it; nothing sets it.
	if strings.Contains(out, "allow_requests_on_db_unavailable:") || strings.Contains(out, "kind: Secret") {
		t.Error("must not be there")
	}
	// The controller reads this section as it is.
	section := out[strings.Index(out, "    litellm:\n      models:"):]
	section = section[:strings.Index(section, "    profiles:")]
	c, err := config.Parse([]byte("profiles: {default: {image: i}}\n" + strings.ReplaceAll(section, "\n    ", "\n")[4:]))
	if err != nil || c.LiteLLM.Service != "r-kube-agent-workspaces-litellm" {
		t.Error(err, section)
	}

	offered := append(slices.Clone(litellmValues), "--set", "litellm.models[0].contextWindow=64000", "--set", "litellm.models[0].harnesses={claude,codex}")
	if out, err := renderChart(t, offered...); err != nil || !strings.Contains(out, "- contextWindow: 64000\n        harnesses:\n        - claude\n        - codex\n        name: m") {
		t.Error("harnesses", err, out)
	}

	priced := append(slices.Clone(litellmValues), "--set", "litellm.models[0].inputCostPerToken=0.0000001", "--set", "litellm.models[0].outputCostPerToken=0.000002")
	if out, err := renderChart(t, priced...); err != nil || !strings.Contains(out, "input_cost_per_token: 0.000000100000") {
		t.Error("prices", err)
	}
	for want, change := range map[string]string{
		"existingSecret": "litellm.existingSecret=", "litellm.models": "litellm.models=null",
		"needs name": "litellm.models[0].name=", "needs model": "litellm.models[0].model=",
		"needs apiBase": "litellm.models[0].apiBase=", "apiKey": "litellm.models[0].apiKey=null",
		"workspaceBudget": "litellm.workspaceBudget=", "userBudget": "litellm.userBudget=0",
		"positive amount": "litellm.userBudget=many",
		"both":            "litellm.models[0].inputCostPerToken=0.1",
		"a price of 0":    "litellm.models[0].inputCostPerToken=0,litellm.models[0].outputCostPerToken=0.1",
	} {
		if out, err := renderChart(t, append(slices.Clone(litellmValues), "--set", change)...); err == nil || !strings.Contains(out, want) {
			t.Errorf("%s: %v %.300s", change, err, out)
		}
	}
}

var accountsValues = append(slices.Clone(litellmValues), "--set", "accounts.enabled=true")

// Accounts are off by default, need LiteLLM, and without them the chart renders as before.
// Needs helm.
func TestChartAccounts(t *testing.T) {
	without, err := renderChart(t, append(slices.Clone(gatewayValues), litellmValues...)...)
	for _, not := range []string{"store_model_in_db", "KAW_ACCOUNTS_TOKEN", "-intake", "kube-vnet/net.accounts", "-sign-in", "signIn:", "resources: [accounts]", "patch]}\n  - {apiGroups: [agents"} {
		if err != nil || strings.Contains(without, not) {
			t.Error(err, "shows while off:", not)
		}
	}
	out, err := renderChart(t, append(slices.Clone(gatewayValues), accountsValues...)...)
	if err != nil {
		t.Fatal(err, out)
	}
	for _, want := range []string{
		"store_model_in_db: true", "supported_db_objects: [models]", "store_prompts_in_spend_logs: false",
		"key: accountsToken", "intake: http://r-kube-agent-workspaces-intake:8082", "name: r-kube-agent-workspaces-intake",
		"kube-vnet/net.accounts: ingress", "kube-vnet/net.accounts: egress", "name: r-kube-agent-workspaces-controller-ingress",
	} {
		if !strings.Contains(out, want) {
			t.Error("misses", want)
		}
	}
	section := out[strings.Index(out, "    accounts:\n      intake:"):]
	section = section[:strings.Index(section, "    gatewayNetwork:")]
	if !strings.HasPrefix(section, "    accounts:") {
		t.Error(section)
	}
	for want, change := range map[string]string{
		"needs litellm.enabled": "litellm.enabled=false",
		"starting with u/":      "litellm.models[0].name=u/x",
		"holding *":             "litellm.models[0].name=*",
	} {
		if out, err := renderChart(t, append(slices.Clone(accountsValues), "--set", change)...); err == nil || !strings.Contains(out, want) {
			t.Errorf("%s: %v %.300s", change, err, out)
		}
	}
}

// The sign-in service is there only with an image for it. Needs helm.
func TestChartSignIn(t *testing.T) {
	without, err := renderChart(t, append(slices.Clone(gatewayValues), accountsValues...)...)
	if err != nil || strings.Contains(without, "-sign-in\n") || strings.Contains(without, "net.sign-in") || strings.Contains(without, "signIn:") {
		t.Fatal(err, "shows without an image")
	}
	out, err := renderChart(t, append(slices.Clone(gatewayValues), append(slices.Clone(accountsValues),
		"--set", "accounts.signIn.image=workspace:1", "--set", "config.imagePullSecrets[0].name=pull")...)...)
	if err != nil {
		t.Fatal(err, out)
	}
	docs := map[string]string{}
	for _, doc := range strings.Split(out, "\n---") {
		var o struct {
			Kind     string
			Metadata struct{ Name string }
		}
		if err := yaml.Unmarshal([]byte(doc), &o); err != nil {
			t.Fatal(err)
		}
		docs[o.Kind+" "+o.Metadata.Name] = doc
	}
	const name = "r-kube-agent-workspaces-sign-in"
	for key, wants := range map[string][]string{
		"Deployment " + name: {"image: workspace:1", "replicas: 1", "type: Recreate", "automountServiceAccountToken: false",
			"runAsNonRoot: true", "readOnlyRootFilesystem: true", "drop: [ALL]", "medium: Memory", "memory: 1Gi", "name: pull",
			"/usr/bin/tini", "/etc/kaw/account-sign-in.js", "key: accountsToken", "value: http://r-kube-agent-workspaces-intake:8082",
			"kube-vnet/net.accounts: egress", "kube-vnet/net.sign-in: ingress"},
		"Service " + name: {"port: 8083"},
		"Deployment r-kube-agent-workspaces-gateway": {"kube-vnet/net.sign-in: egress"},
		"ConfigMap r-kube-agent-workspaces":          {"signIn: http://r-kube-agent-workspaces-sign-in:8083"},
		"NetworkPolicy " + name:                      {"port: 8083", "port: 8082", "port: 443", "port: 53"},
		"VirtualNetwork sign-in":                     {"8083"},
	} {
		for _, want := range wants {
			if !strings.Contains(docs[key], want) {
				t.Error(key, "misses", want)
			}
		}
	}
	// In from the gateway only, and the intake lets the service in.
	in, _, _ := strings.Cut(docs["NetworkPolicy "+name], "egress:\n")
	if strings.Count(in, "podSelector:") != 2 || !strings.Contains(in, "name: kube-agent-workspaces-gateway") {
		t.Error("ingress", in)
	}
	if !strings.Contains(docs["NetworkPolicy r-kube-agent-workspaces-controller-ingress"], "name: kube-agent-workspaces-sign-in") {
		t.Error("the intake does not let the service in")
	}
}

// The token comes from LiteLLM's Secret, or from one of its own, at all who read it. Needs helm.
func TestChartAccountsSecret(t *testing.T) {
	values := append(slices.Clone(gatewayValues), append(slices.Clone(accountsValues), "--set", "accounts.signIn.image=workspace:1")...)
	for secret, extra := range map[string][]string{
		"llm-secrets": nil,
		"own-token":   {"--set", "accounts.existingSecret=own-token"},
	} {
		out, err := renderChart(t, append(slices.Clone(values), extra...)...)
		if err != nil {
			t.Fatal(err, out)
		}
		ref := "secretKeyRef: {name: " + secret + ", key: accountsToken}"
		if n, all := strings.Count(out, ref), strings.Count(out, "key: accountsToken"); n != 3 || all != 3 {
			t.Error(secret, "references:", n, "of", all)
		}
		// LiteLLM's own keys stay where they were.
		if !strings.Contains(out, "secretKeyRef: {name: llm-secrets, key: masterKey}") {
			t.Error(secret, "masterKey moved")
		}
	}
}
