// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"slices"
	"strings"
	"testing"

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
