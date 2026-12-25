// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/lhns/kube-agent-workspaces/internal/config"
)

const listedValues = `
accounts:
  gitServers:
    - url: https://git.example.org
    - url: https://git.lan.example.org:3443
      addresses: [192.168.1.20, "fd00::20"]
      ca: |
`

// Listing private servers works without accounts, and opens addresses in the network only where
// they are given. Needs helm.
func TestChartGitServers(t *testing.T) {
	without, err := renderChart(t)
	if err != nil || strings.Contains(without, "gitServers") {
		t.Fatal(err, "shows while empty")
	}
	file := filepath.Join(t.TempDir(), "values.yaml")
	_, ca := privateServer(t, nil)
	values := listedValues + "        " + strings.ReplaceAll(strings.TrimSpace(ca), "\n", "\n        ") + "\n"
	if err := os.WriteFile(file, []byte(values), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := renderChart(t, "-f", file)
	if err != nil {
		t.Fatal(err, out)
	}
	for _, want := range []string{
		"cidr: 192.168.1.20/32\n      ports:\n        - {protocol: TCP, port: 3443}",
		"cidr: fd00::20/128\n      ports:\n        - {protocol: TCP, port: 3443}",
	} {
		if strings.Count(out, want) != 1 {
			t.Error("not in exactly one policy:", want)
		}
	}
	// Only the proxies' policy: no other role may reach the server.
	for _, doc := range strings.Split(out, "\n---\n") {
		if strings.Contains(doc, "192.168.1.20/32") && !strings.Contains(doc, "-proxy-egress\n") && !strings.Contains(doc, "kind: ConfigMap") {
			t.Error("opened elsewhere:", doc)
		}
	}
	// The controller and the gateway read the list as it is.
	section := out[strings.Index(out, "    gitServers:"):]
	section = section[:strings.Index(section, "    grants:")]
	var parsed struct {
		GitServers []config.GitServer `json:"gitServers"`
	}
	if err := yaml.Unmarshal([]byte(strings.ReplaceAll(section, "\n    ", "\n")[4:]), &parsed); err != nil || len(parsed.GitServers) != 2 {
		t.Fatal(err, section)
	}
	b, _ := yaml.Marshal(parsed)
	if _, err := config.Parse(append([]byte("profiles: {default: {image: i}}\n"), b...)); err != nil {
		t.Error(err)
	}
	if plain, err := renderChart(t, "-f", file, "--set", "networkPolicy.enabled=false"); err != nil || strings.Contains(plain, "cidr: 192.168.1.20") {
		t.Error("a policy while off", err)
	}

	listed := func(entry string) []string {
		return []string{"--set-json", "accounts.gitServers=[" + entry + "]"}
	}
	for entry, want := range map[string]string{
		`{}`:                                                                  "needs a url",
		`{"url":"http://git.example.org"}`:                                    "url must be",
		`{"url":"https://git.example.org/path"}`:                              "url must be",
		`{"url":"https://user@git.example.org"}`:                              "url must be",
		`{"url":"https://192.168.1.2"}`:                                       "url must be",
		`{"url":"https://gitlab"}`:                                            "url must be",
		`{"url":"https://*.example.org"}`:                                     "url must be",
		`{"url":"https://github.com"}`:                                        "github.com can't be listed",
		`{"url":"https://GitHub.com:443"}`:                                    "github.com can't be listed",
		`{"url":"https://git.example.org:8443"}`:                              "needs addresses",
		`{"url":"https://a.example.org","addresses":["10/8"]}`:                "not a single IP",
		`{"url":"https://a.example.org","addresses":["10.0.0.0/8"]}`:          "not a single IP",
		`{"url":"https://a.example.org","addresses":["a.example.com"]}`:       "not a single IP",
		`{"url":"https://a.example.org"},{"url":"https://A.example.org:443"}`: "listed twice",
	} {
		if out, err := renderChart(t, slices.Clone(listed(entry))...); err == nil || !strings.Contains(out, want) {
			t.Errorf("%s: %v %.300s", entry, err, out)
		}
	}
}
