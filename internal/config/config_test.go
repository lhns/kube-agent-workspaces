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
	if c.ProxyImage != DefaultProxyImage || c.Home.GatewayNetwork != "gateway" || c.Home.Image != DefaultHomeImage || c.Home.Storage != "1Gi" || c.Profiles["default"].Storage != "5Gi" {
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
