// SPDX-License-Identifier: Apache-2.0

// Package accounts holds what the gateway and the controller share about the subscriptions and
// API keys that users store: the providers, the checks of what users type, and the protocol of
// the controller's intake (ADR 0031).
package accounts

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// The harnesses an account can be offered in.
const (
	HarnessClaude   = "claude"
	HarnessCodex    = "codex"
	HarnessOpenCode = "opencode"
	HarnessOmp      = "omp"
)

// Who is billed for an account's calls.
const (
	BilledByVendor  = "vendor" // an API key
	CoveredByAPlan  = "plan"   // a subscription
	MaxModels       = 10
	MaxPerUser      = 10
	maxLabel        = 64
	maxModel        = 128
	maxKey          = 512
	minKey          = 8
	setupTokenStart = "sk-ant-oat"
)

// Model is a model of an account, with what a harness needs to know about it.
type Model struct {
	Name string `json:"name"`
	// Label is what people call it, if known.
	Label           string `json:"label,omitempty"`
	ContextWindow   int    `json:"contextWindow"`
	MaxOutputTokens int    `json:"maxOutputTokens"`
	// Efforts are the thinking levels that make a difference, lowest first, and DefaultEffort the
	// one of a new chat. Unknown for a model that isn't suggested. Codex knows its own models'.
	Efforts       []string `json:"efforts,omitempty"`
	DefaultEffort string   `json:"defaultEffort,omitempty"`
	// Price is set where LiteLLM's own list, as it comes with LiteLLM, has none.
	Price *Price `json:"-"`
}

// Price is in dollars per million tokens. CacheWrite keeps for 5 minutes, CacheWriteHour for
// an hour. WebSearch is per thousand searches at the vendor.
type Price struct {
	Input, Output, CacheWrite, CacheWriteHour, CacheRead, WebSearch float64
}

// Provider is a vendor whose accounts users may store. The addresses are fixed: no user
// chooses where a key goes.
type Provider struct {
	ID    string
	Label string
	// Prefix is LiteLLM's, and APIBase where it sends the calls.
	Prefix, APIBase string
	Billing         string
	// Suggested are offered when an account is added.
	Suggested []Model
	// Test is the cheapest model, which a test of a key calls.
	Test string
	// Harnesses are those allowed, Defaults those of a new account.
	Harnesses, Defaults []string
}

var all = []string{HarnessClaude, HarnessCodex, HarnessOpenCode, HarnessOmp}

// efforts of the vendors, as LiteLLM passes them on.
var (
	// Claude Code's own levels and default (image/test.sh compares them), and OpenAI's.
	allEfforts = []string{"low", "medium", "high", "xhigh", "max"}
	// api-docs.deepseek.com/guides/thinking_mode: it takes the others for one of these.
	deepSeekEfforts = []string{"low", "high", "max"}
	// LiteLLM sends OpenRouter nothing above "high" for Claude Code.
	openRouterEfforts = []string{"low", "medium", "high"}
)

// The prices: platform.claude.com/docs/en/about-claude/pricing, December 2026.
var claudeModels = []Model{
	{Name: "claude-opus-5-6", Label: "Opus 5.6", ContextWindow: 1000000, MaxOutputTokens: 128000, Efforts: allEfforts, DefaultEffort: "medium",
		Price: &Price{Input: 4, Output: 20, CacheWrite: 5, CacheWriteHour: 8, CacheRead: 0.2, WebSearch: 10}},
	{Name: "claude-sonnet-5-6", Label: "Sonnet 5.6", ContextWindow: 1000000, MaxOutputTokens: 128000, Efforts: allEfforts, DefaultEffort: "medium",
		Price: &Price{Input: 2, Output: 10, CacheWrite: 2.5, CacheWriteHour: 4, CacheRead: 0.1, WebSearch: 10}},
	{Name: "claude-fable-5-2", Label: "Fable 5.2", ContextWindow: 1000000, MaxOutputTokens: 128000, Efforts: allEfforts, DefaultEffort: "medium"},
	{Name: "claude-haiku-5-5", Label: "Haiku 5.5", ContextWindow: 1000000, MaxOutputTokens: 128000, Efforts: allEfforts, DefaultEffort: "medium"},
}

// Providers are those of this version, in the order a form shows them.
var Providers = []Provider{
	{
		// Claude Code alone: Anthropic takes a subscription's token from nothing else.
		ID: "claude", Label: "Claude subscription", Prefix: "anthropic", APIBase: "https://api.anthropic.com",
		Billing: CoveredByAPlan, Suggested: claudeModels, Test: "claude-haiku-5-5",
		Harnesses: []string{HarnessClaude}, Defaults: []string{HarnessClaude},
	},
	{
		ID: "anthropic", Label: "Anthropic", Prefix: "anthropic", APIBase: "https://api.anthropic.com",
		Billing: BilledByVendor, Suggested: claudeModels, Test: "claude-haiku-5-5",
		Harnesses: all, Defaults: []string{HarnessClaude, HarnessOpenCode, HarnessOmp},
	},
	{
		ID: "openai", Label: "OpenAI", Prefix: "openai", APIBase: "https://api.openai.com/v1",
		Billing: BilledByVendor, Test: "gpt-6-luna",
		Suggested: []Model{
			{Name: "gpt-6.2-sol", Label: "GPT-6.2 Sol", ContextWindow: 922000, MaxOutputTokens: 128000, Efforts: allEfforts, DefaultEffort: "medium"},
			{Name: "gpt-6.2-astra", Label: "GPT-6.2 Astra", ContextWindow: 922000, MaxOutputTokens: 128000, Efforts: allEfforts, DefaultEffort: "medium"},
			{Name: "gpt-6-luna", Label: "GPT-6 Luna", ContextWindow: 922000, MaxOutputTokens: 128000, Efforts: allEfforts, DefaultEffort: "medium"},
		},
		Harnesses: all, Defaults: []string{HarnessCodex, HarnessOpenCode, HarnessOmp},
	},
	{
		ID: "deepseek", Label: "DeepSeek", Prefix: "deepseek", APIBase: "https://api.deepseek.com/v1",
		Billing: BilledByVendor, Test: "deepseek-v4-flash",
		Suggested: []Model{
			{Name: "deepseek-v4-pro", Label: "DeepSeek V4 Pro", ContextWindow: 1000000, MaxOutputTokens: 393216, Efforts: deepSeekEfforts, DefaultEffort: "high"},
			{Name: "deepseek-v4-flash", Label: "DeepSeek V4 Flash", ContextWindow: 1000000, MaxOutputTokens: 393216, Efforts: deepSeekEfforts, DefaultEffort: "high"},
		},
		Harnesses: all, Defaults: []string{HarnessOpenCode, HarnessOmp},
	},
	{
		ID: "openrouter", Label: "OpenRouter", Prefix: "openrouter", APIBase: "https://openrouter.ai/api/v1",
		Billing: BilledByVendor, Test: "deepseek/deepseek-v4-pro",
		Suggested: []Model{
			{Name: "openai/gpt-6.2-sol", Label: "GPT-6.2 Sol", ContextWindow: 1050000, MaxOutputTokens: 128000, Efforts: openRouterEfforts, DefaultEffort: "medium"},
			{Name: "deepseek/deepseek-v4-pro", Label: "DeepSeek V4 Pro", ContextWindow: 1048576, MaxOutputTokens: 393216, Efforts: openRouterEfforts, DefaultEffort: "high"},
			{Name: "anthropic/claude-fable-5.2", Label: "Fable 5.2", ContextWindow: 1000000, MaxOutputTokens: 128000, Efforts: openRouterEfforts, DefaultEffort: "medium"},
		},
		Harnesses: all, Defaults: []string{HarnessOpenCode, HarnessOmp},
	},
}

// ProviderByID finds a provider.
func ProviderByID(id string) (Provider, bool) {
	i := slices.IndexFunc(Providers, func(p Provider) bool { return p.ID == id })
	if i < 0 {
		return Provider{}, false
	}
	return Providers[i], true
}

// Model is what is known about a model of the provider; an unknown one gets careful figures.
func (p Provider) Model(name string) Model {
	if i := slices.IndexFunc(p.Suggested, func(m Model) bool { return m.Name == name }); i >= 0 {
		return p.Suggested[i]
	}
	return Model{Name: name, ContextWindow: 128000, MaxOutputTokens: 32000}
}

// AtAnthropic reports whether the calls end at Anthropic, which alone runs Claude Code's web
// search and auto mode's checks. The chart's filter goes by the same prefix (own_anthropic in
// kaw_filter.py).
func (p Provider) AtAnthropic() bool { return p.Prefix == "anthropic" }

// ModelNames of the suggested models.
func (p Provider) ModelNames() []string {
	var out []string
	for _, m := range p.Suggested {
		out = append(out, m.Name)
	}
	return out
}

// Resolved reports whether LiteLLM would not take a value as it is: it reads "os.environ/X" from
// its own environment, its master key included, and "oidc/X" from elsewhere. Control characters
// are refused with them, so that nothing hides the start of a value.
func Resolved(value string) bool {
	v := strings.ToLower(strings.TrimSpace(value))
	return strings.HasPrefix(v, "os.environ/") || strings.HasPrefix(v, "oidc/") ||
		strings.ContainsFunc(value, unicode.IsControl)
}

var (
	// No spaces: a key is one word of printable ASCII.
	keyPattern = regexp.MustCompile(`^[\x21-\x7e]+$`)
	// No "*", which would make a wildcard model, and no ",", which would name several.
	modelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]*$`)
)

// The messages of these never repeat the value.

// CheckKey checks the secret of an account of the provider.
func CheckKey(p Provider, key string) error {
	switch {
	case Resolved(key) || len(key) < minKey || len(key) > maxKey || !keyPattern.MatchString(key):
		return errors.New("that is not a key: paste it without spaces or line breaks")
	case p.ID == "claude" && !strings.HasPrefix(key, setupTokenStart):
		return errors.New(`that is not a setup token: run "claude setup-token" and paste what starts with ` + setupTokenStart)
	// No subscription's token goes to another vendor.
	case p.ID != "claude" && strings.HasPrefix(key, setupTokenStart):
		return errors.New("that is a subscription's setup token: add it as a Claude subscription")
	}
	return nil
}

// CheckLabel checks the name a user gives an account.
func CheckLabel(label string) error {
	if label == "" || label != strings.TrimSpace(label) || len([]rune(label)) > maxLabel || Resolved(label) {
		return errors.New("a name has 1 to 64 characters, without spaces around it or line breaks")
	}
	return nil
}

// CheckModel checks one model name.
func CheckModel(name string) error {
	if len(name) > maxModel || Resolved(name) || !modelPattern.MatchString(name) {
		return errors.New("that is not a model name")
	}
	return nil
}

// CheckModels checks an account's list of models.
func CheckModels(models []string) error {
	if len(models) == 0 || len(models) > MaxModels {
		return errors.New("an account has 1 to 10 models")
	}
	for i, m := range models {
		if err := CheckModel(m); err != nil {
			return err
		}
		if slices.Contains(models[:i], m) {
			return errors.New("a model is named twice")
		}
	}
	return nil
}

// TakesOmp takes omp out of the list and reports whether it was there: an Account CRD from before
// it refuses the whole account. Helm doesn't update CRDs.
func TakesOmp(harnesses *[]string) bool {
	left := slices.DeleteFunc(slices.Clone(*harnesses), func(h string) bool { return h == HarnessOmp })
	found := len(left) < len(*harnesses)
	*harnesses = left
	return found
}

// CheckHarnesses checks where an account is to be offered. None is allowed: stored, not offered.
func CheckHarnesses(p Provider, harnesses []string) error {
	for i, h := range harnesses {
		if !slices.Contains(p.Harnesses, h) || slices.Contains(harnesses[:i], h) {
			return errors.New(p.Label + " can be offered in: " + strings.Join(p.Harnesses, ", "))
		}
	}
	return nil
}
