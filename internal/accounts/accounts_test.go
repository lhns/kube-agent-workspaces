// SPDX-License-Identifier: Apache-2.0

package accounts

import (
	"slices"
	"strings"
	"testing"
)

// LiteLLM would read these from its environment or elsewhere.
func TestRefusedValues(t *testing.T) {
	deepseek, _ := ProviderByID("deepseek")
	for _, v := range []string{
		"os.environ/LITELLM_MASTER_KEY", "OS.ENVIRON/x", " os.environ/x", "\tos.environ/x", "os.environ/x ",
		"oidc/google/aud", "Oidc/x", "  oidc/x", "sk-made\nup-key", "sk-made-up\r", "sk-made-up\x00", "sk-made\x7fup-key",
		"sk-made\u0085up-key",
	} {
		if !Resolved(v) {
			t.Errorf("%q", v)
		}
		for field, err := range map[string]error{
			"key": CheckKey(deepseek, v), "label": CheckLabel(v), "model": CheckModel(v), "models": CheckModels([]string{"m", v}),
		} {
			if err == nil {
				t.Errorf("%s takes %q", field, v)
			} else if strings.Contains(err.Error(), "MASTER") {
				t.Errorf("%s repeats the value: %v", field, err)
			}
		}
	}
}

func TestChecks(t *testing.T) {
	get := func(id string) Provider {
		p, ok := ProviderByID(id)
		if !ok {
			t.Fatal(id)
		}
		return p
	}
	const token = "sk-ant-oat01-made-up"
	for name, ok := range map[string]bool{
		"claude":                CheckKey(get("claude"), token) == nil && CheckKey(get("claude"), "sk-ant-api03-made-up") != nil,
		"anthropic":             CheckKey(get("anthropic"), "sk-ant-api03-made-up") == nil && CheckKey(get("anthropic"), token) != nil,
		"setup token elsewhere": !slices.ContainsFunc(Providers, func(p Provider) bool { return p.ID != "claude" && CheckKey(p, token) == nil }),
		"keys":                  CheckKey(get("openai"), "short") != nil && CheckKey(get("openai"), "sk with spaces") != nil && CheckKey(get("openai"), strings.Repeat("a", 513)) != nil,
		"labels":                CheckLabel("Work · 2") == nil && CheckLabel("") != nil && CheckLabel(" x") != nil && CheckLabel(strings.Repeat("ü", 65)) != nil,
		"models": CheckModel("openai/gpt-6.2-sol") == nil && CheckModel("*") != nil && CheckModel("openai/*") != nil &&
			CheckModel("a,b") != nil && CheckModels(nil) != nil && CheckModels([]string{"a", "a"}) != nil,
		"harnesses": CheckHarnesses(get("claude"), []string{"claude"}) == nil && CheckHarnesses(get("claude"), []string{"opencode"}) != nil &&
			CheckHarnesses(get("openai"), []string{}) == nil && CheckHarnesses(get("openai"), []string{"other"}) != nil,
	} {
		if !ok {
			t.Error(name)
		}
	}
	for _, p := range Providers {
		// A model priced by us needs the price of a search too, or it counts as $0.
		if slices.ContainsFunc(p.Suggested, func(m Model) bool { return p.AtAnthropic() && m.Price != nil && m.Price.WebSearch == 0 }) {
			t.Error(p.ID, "searches for free")
		}
		if !strings.HasPrefix(p.APIBase, "https://") || CheckModels(p.ModelNames()) != nil || CheckHarnesses(p, p.Defaults) != nil ||
			!slices.Contains(p.ModelNames(), p.Test) {
			t.Error(p.ID)
		}
	}
}
