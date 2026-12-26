// SPDX-License-Identifier: Apache-2.0

package config

import (
	"slices"
	"strings"
	"testing"
)

const valid = `
profiles:
  default:
    image: img:1
    vendorHosts: [api.anthropic.com]
    allowedHosts: [registry.npmjs.org, "*.githubusercontent.com"]
grants:
  - name: deepseek
    hosts: [api.deepseek.com]
    secret: {name: open-model, key: key}
    env: DEEPSEEK_API_KEY
  - name: docs
    hosts: [docs.example.com]
`

func TestParseDefaults(t *testing.T) {
	c, err := Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	if c.ProxyImage != DefaultProxyImage || c.Home.GatewayNetwork != "gateway" || c.Home.Image != DefaultHomeImage || c.Home.Storage != "1Gi" || c.Profiles["default"].Storage != "20Gi" {
		t.Fatalf("defaults not set: %+v", c)
	}
	if c.Grants[0].Header != "Authorization" || c.Grants[0].Placeholder() != "placeholder-deepseek" {
		t.Fatalf("grant defaults: %+v", c.Grants[0])
	}
}

func TestParseErrors(t *testing.T) {
	const prof = "profiles: {default: {image: i}}\n"
	for name, tc := range map[string]struct{ yaml, want string }{
		"empty":           {"", "no profiles"},
		"unknown field":   {prof + "nope: 1", "nope"},
		"no image":        {"profiles: {default: {}}", "image is required"},
		"bad storage":     {"profiles: {default: {image: i, storage: lots}}", "not a size"},
		"vendor pattern":  {`profiles: {default: {image: i, vendorHosts: ["*.a.com"]}}`, "vendor host"},
		"bad host":        {prof + "grants: [{name: a, hosts: ['https://x']}]", "not a host name"},
		"no hosts":        {prof + "grants: [{name: a}]", "hosts are required"},
		"twice":           {prof + "grants: [{name: a, hosts: [x.com]}, {name: a, hosts: [x.com]}]", "defined twice"},
		"env no secret":   {prof + "grants: [{name: a, hosts: [x.com], env: A}]", "need a secret"},
		"no env":          {prof + "grants: [{name: a, hosts: [x.com], secret: {name: s, key: k}}]", "env"},
		"reserved env":    {prof + "grants: [{name: a, hosts: [x.com], secret: {name: s, key: k}, env: https_proxy}]", "reserved"},
		"secret key":      {prof + "grants: [{name: a, hosts: [x.com], secret: {name: s}, env: A}]", "name and key"},
		"prefix":          {prof + "grants: [{name: a, hosts: [x.com], secret: {name: s, key: k}, env: A}, {name: a-b, hosts: [x.com], secret: {name: s, key: k}, env: B}]", "prefix"},
		"no sandboxes":    {prof + "userLimits: {sandboxes: 0}", "must be positive"},
		"total storage":   {prof + "userLimits: {storage: lots}", "not a size"},
		"unknown limit":   {prof + "userLimits: {chats: 1}", "chats"},
		"no groups":       {"profiles: {default: {image: i, groups: []}}", "groups"},
		"blank group":     {prof + "grants: [{name: a, hosts: [x.com], groups: ['']}]", "groups"},
		"group list":      {prof + "grants: [{name: a, hosts: [x.com], groups: ['a,b']}]", "groups"},
		"our variable":    {prof + "grants: [{name: a, hosts: [x.com], secret: {name: s, key: k}, env: KAW_REPO_URL}]", "reserved"},
		"gateway network": {prof + "home: {gatewayNetwork: A_B}", "gatewayNetwork"},
		"home storage":    {prof + "home: {storage: lots}", "not a size"},
		"public URL":      {prof + "home: {publicHost: 'https://x.com'}", "publicHost"},
		"secret on vendor host": {
			"profiles: {default: {image: i, vendorHosts: [api.x.com]}}\ngrants: [{name: a, hosts: ['*.x.com'], secret: {name: s, key: k}, env: A}]",
			"vendor host",
		},
	} {
		if _, err := Parse([]byte(tc.yaml)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

func TestLimitsAndGroups(t *testing.T) {
	c, err := Parse([]byte("profiles: {default: {image: i, groups: [a]}}\nuserLimits: {sandboxes: 3, storage: 20Gi}"))
	if err != nil {
		t.Fatal(err)
	}
	if *c.UserLimits.Sandboxes != 3 || c.UserLimits.Storage != "20Gi" {
		t.Error(c.UserLimits)
	}
	for name, tc := range map[string]struct {
		allowed, groups []string
		want            bool
	}{
		"everyone": {nil, nil, true},
		"member":   {[]string{"a", "b"}, []string{"c", "b"}, true},
		"not":      {[]string{"a"}, []string{"c"}, false},
		"no group": {[]string{"a"}, nil, false},
	} {
		if Admits(tc.allowed, tc.groups) != tc.want {
			t.Error(name)
		}
	}
}

func TestResolve(t *testing.T) {
	c, err := Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	p, grants, err := c.Resolve("default", []string{"docs", "deepseek"})
	if err != nil || len(grants) != 2 || grants[0].Name != "deepseek" {
		t.Fatalf("%v %v", grants, err)
	}
	want := []string{"*.githubusercontent.com", "api.deepseek.com", "docs.example.com", "registry.npmjs.org"}
	if got := TLSHosts(p, grants); !slices.Equal(got, want) {
		t.Errorf("hosts %v", got)
	}
	if _, _, err := c.Resolve("big", nil); err == nil || !strings.Contains(err.Error(), `unknown profile "big"`) {
		t.Errorf("profile: %v", err)
	}
	if _, _, err := c.Resolve("default", []string{"nope"}); err == nil || !strings.Contains(err.Error(), `unknown grant "nope"`) {
		t.Errorf("grant: %v", err)
	}
}

func TestMatchHost(t *testing.T) {
	p := []string{"github.com", "*.example.com"}
	for host, want := range map[string]bool{
		"github.com": true, "a.example.com": true, "a.b.example.com": true, "example.com": true, "evilgithub.com": false, "a.example.com.evil": false,
	} {
		if MatchHost(p, host) != want {
			t.Errorf("%s: want %v", host, want)
		}
	}
}

const litellm = `
litellm:
  service: llm
  models: [{name: deepseek/deepseek-v4-pro}, {name: small, maxOutputTokens: 100}]
  workspaceBudget: "10"
  userBudget: "25.50"
`

func TestLiteLLM(t *testing.T) {
	c, err := Parse([]byte(valid + litellm))
	if err != nil {
		t.Fatal(err)
	}
	if m := c.LiteLLM.Models; m[0].MaxOutputTokens != 32000 || m[1].MaxOutputTokens != 100 {
		t.Errorf("output limits: %+v", m)
	}
	if c, err := Parse([]byte(valid)); err != nil || c.LiteLLM != nil {
		t.Error("on without being configured", err)
	}
}

func TestLiteLLMErrors(t *testing.T) {
	const base = "profiles: {default: {image: i}}\n"
	section := func(change, to string) string { return base + strings.Replace(litellm, change, to, 1) }
	grant := func(name, env string) string {
		return base + litellm + "grants: [{name: " + name + ", hosts: [x.com], secret: {name: s, key: k}, env: " + env + "}]"
	}
	for name, tc := range map[string]struct{ yaml, want string }{
		"a harness":        {section("[{name: deepseek/deepseek-v4-pro}, {name: small, maxOutputTokens: 100}]", "[{name: m, harnesses: [omp]}]"), "is not claude or codex"},
		"an effort":        {section("[{name: deepseek/deepseek-v4-pro}, {name: small, maxOutputTokens: 100}]", "[{name: m, efforts: [ultra]}]"), "is not low, medium"},
		"no models":        {section("[{name: deepseek/deepseek-v4-pro}, {name: small, maxOutputTokens: 100}]", "[]"), "models are required"},
		"bad model":        {section("name: small", "name: 'a $(B)'"), "model name"},
		"model twice":      {section("name: small", "name: deepseek/deepseek-v4-pro"), "twice"},
		"no budget":        {section(`workspaceBudget: "10"`, `workspaceBudget: ""`), "workspaceBudget"},
		"zero budget":      {section(`"25.50"`, `"0.00"`), "userBudget"},
		"infinite":         {section(`"25.50"`, `"Inf"`), "userBudget"},
		"reserved name":    {base + litellm + "grants: [{name: litellm, hosts: [x.com]}]", "reserved"},
		"extends the name": {grant("litellm-eu", "A"), "prefix"},
		"prefix of it":     {grant("lite", "A"), "prefix"},
		"reserved env":     {grant("a", "LITELLM_API_KEY"), "reserved"},
	} {
		if _, err := Parse([]byte(tc.yaml)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
	// Without LiteLLM the names are free.
	if _, err := Parse([]byte(base + "grants: [{name: litellm, hosts: [x.com], secret: {name: s, key: k}, env: LITELLM_API_KEY}]")); err != nil {
		t.Error(err)
	}
}

// Users' accounts need LiteLLM and keep "u/" and "*" for themselves.
func TestAccounts(t *testing.T) {
	const base = "profiles: {default: {image: i}}\n"
	const on = "accounts: {intake: 'http://intake:8082'}\n"
	if c, err := Parse([]byte(base + litellm + on)); err != nil || c.Accounts.Intake != "http://intake:8082" {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct{ yaml, want string }{
		"without litellm": {base + on, "accounts need litellm"},
		"no intake":       {base + litellm + "accounts: {}\n", "not an http URL"},
		"a u/ model":      {base + strings.Replace(litellm, "name: small", "name: u/x/y/z", 1), "is reserved"},
		"a wildcard":      {base + strings.Replace(litellm, "name: small", "name: '*'", 1), "model name"},
		"a grant":         {base + litellm + on + "grants: [{name: placeholder, hosts: [x.com]}]", "is reserved"},
	} {
		if _, err := Parse([]byte(tc.yaml)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestKeptDisks(t *testing.T) {
	const base = "profiles: {default: {image: i}}\n"
	// Left out, as an old config has it, keeps disks for ever.
	for yaml, want := range map[string]int{"": 0, "keptDisks: {}": 0, "keptDisks: {days: 0}": 0, "keptDisks: {days: 14}": 14, "keptDisks: {days: 3650}": 3650} {
		if c, err := Parse([]byte(base + yaml)); err != nil || c.KeptDisks.Days != want {
			t.Error(yaml, err)
		}
	}
	for _, yaml := range []string{"keptDisks: {days: -1}", "keptDisks: {days: 3651}", "keptDisks: {days: 1.5}", "keptDisks: {days: two}", "keptDisks: {hours: 1}"} {
		if _, err := Parse([]byte(base + yaml)); err == nil {
			t.Error("accepted", yaml)
		}
	}
}
