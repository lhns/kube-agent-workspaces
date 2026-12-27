// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"slices"
	"strings"
	"testing"

	"github.com/lhns/kube-agent-workspaces/internal/config"
)

// Off, the chart has nothing of the second interface; on, its web app, its network and a
// configuration the gateway and the controller take. Needs helm.
func TestChartSecondUI(t *testing.T) {
	off, err := renderChart(t, gatewayValues...)
	if err != nil || strings.Contains(off, "second-ui") || strings.Contains(off, "secondUI") {
		t.Fatal("something of it while off", err)
	}
	// The gateway asks sandboxes about their projects either way.
	for _, want := range []string{"kube-vnet/net.boxes: egress", "  name: boxes\n"} {
		if !strings.Contains(off, want) {
			t.Error("off misses", want)
		}
	}
	on := append(slices.Clone(gatewayValues), "--set", "secondUI.enabled=true", "--set", "secondUI.host=app.example.com",
		"--set", "secondUI.boxesHost=boxes.example.com", "--set", "secondUI.web.image=web:1",
		"--set", "config.profiles.default.secondUIImage=box:1")
	out, err := renderChart(t, on...)
	if err != nil {
		t.Fatal(err, out)
	}
	for _, want := range []string{"kube-vnet/net.boxes: egress", "kube-vnet/net.second-ui: egress", "kube-vnet/net.second-ui: ingress",
		"  name: boxes\n", "image: web:1", "name: r-kube-agent-workspaces-second-ui"} {
		if !strings.Contains(out, want) {
			t.Error("misses", want)
		}
	}
	// Sandboxes reach their own proxy and nothing else, as before.
	if policy := func(all string) string {
		for _, doc := range strings.Split(all, "\n---") {
			if strings.Contains(doc, "-sandbox-egress\n") {
				return doc
			}
		}
		return ""
	}; policy(out) == "" || policy(out) != policy(off) {
		t.Error("the sandboxes' policy changed")
	}
	_, rest, ok := strings.Cut(out, "  config.yaml: |\n")
	rest, _, _ = strings.Cut(rest, "\n---")
	cfg, err := config.Parse([]byte(strings.ReplaceAll("\n"+rest, "\n    ", "\n")))
	if !ok || err != nil || cfg.SecondUI == nil || cfg.SecondUI.Web != "http://r-kube-agent-workspaces-second-ui:8080" ||
		cfg.Profiles["default"].SecondUIImage != "box:1" {
		t.Fatal("configuration:", err, rest)
	}
	for missing, want := range map[string]string{"secondUI.host=": "needs secondUI.host", "secondUI.boxesHost=": "needs secondUI.boxesHost",
		"secondUI.web.image=": "needs secondUI.web.image", "gateway.enabled=false": "needs gateway.enabled"} {
		if out, err := renderChart(t, append(slices.Clone(on), "--set", missing)...); err == nil || !strings.Contains(out, want) {
			t.Error(missing, err)
		}
	}
}
