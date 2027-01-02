// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"

	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/yaml"
)

const chart = "../../charts/kube-agent-workspaces"

// render renders the chart, with the gateway on.
func renderChart(t *testing.T, args ...string) (string, error) {
	t.Helper()
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("no helm")
	}
	out, err := exec.Command("helm", append([]string{"template", "r", chart, "--kube-version", "1.31.0"}, args...)...).CombinedOutput()
	return string(out), err
}

var gatewayValues = []string{
	"--set", "gateway.enabled=true", "--set", "gateway.publicHost=kaw.example.com",
	"--set", "gateway.trustedProxyCIDRs={10.0.0.1/32}", "--set", "config.home.image=patched:1",
}

// The chart's Roles must be the generated ones. The controller may delete only volumes, the
// requests to and accounts, and the gateway has no rights on volumes (ADR 0020). Needs helm.
func TestChartRBAC(t *testing.T) {
	// With everything on, which is what the generated Roles allow.
	out, err := renderChart(t, append(slices.Clone(gatewayValues), accountsValues...)...)
	if err != nil {
		t.Fatal(err, out)
	}
	rendered := map[string]rbacv1.Role{}
	for _, doc := range strings.Split(out, "\n---") {
		var r rbacv1.Role
		if err := yaml.Unmarshal([]byte(doc), &r); err != nil {
			t.Fatal(err)
		}
		if r.Kind == "Role" {
			rendered[r.Name] = r
		}
	}
	for name, file := range map[string]string{
		"r-kube-agent-workspaces":         "../../config/rbac/role.yaml",
		"r-kube-agent-workspaces-gateway": "../../config/rbac/gateway/role.yaml",
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var generated rbacv1.Role
		if err := yaml.Unmarshal(b, &generated); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(generated.Rules, rendered[name].Rules) {
			t.Errorf("chart and %s differ:\n%v\n%v", file, rendered[name].Rules, generated.Rules)
		}
	}
	for _, r := range rendered["r-kube-agent-workspaces"].Rules {
		asked := slices.Equal(r.Resources, []string{"persistentvolumeclaims"}) || slices.Equal(r.Resources, []string{"diskdeletions"}) ||
			slices.Equal(r.Resources, []string{"accounts"})
		if slices.ContainsFunc(r.Verbs, func(v string) bool { return v == "delete" && !asked || v == "deletecollection" || v == "*" }) {
			t.Errorf("may delete %v", r.Resources)
		}
	}
	for _, r := range rendered["r-kube-agent-workspaces-gateway"].Rules {
		if slices.Contains(r.Resources, "persistentvolumeclaims") || slices.Contains(r.Resources, "secrets") || slices.Contains(r.Resources, "*") {
			t.Errorf("the gateway may touch volumes or secrets: %v", r)
		}
		if slices.Contains(r.Resources, "diskdeletions") && !slices.Equal(r.Verbs, []string{"create"}) {
			t.Errorf("the gateway may do more than ask: %v", r.Verbs)
		}
	}
}

// The gateway is off by default and cannot be turned on half configured. Needs helm.
func TestChartGateway(t *testing.T) {
	out, err := renderChart(t)
	if err != nil || strings.Contains(out, "- gateway\n") || strings.Contains(out, "publicHost") {
		t.Fatal(err, out)
	}
	out, err = renderChart(t, gatewayValues...)
	for _, want := range []string{"--trusted-cidr=10.0.0.1/32", "publicHost: kaw.example.com", "image: patched:1"} {
		if err != nil || !strings.Contains(out, want) {
			t.Error(err, "misses", want)
		}
	}
	for missing, unset := range map[string]string{
		"gateway.publicHost": "gateway.publicHost=", "gateway.trustedProxyCIDRs": "gateway.trustedProxyCIDRs=null", "config.home.image": "config.home.image=",
	} {
		if out, err := renderChart(t, append(slices.Clone(gatewayValues), "--set", unset)...); err == nil || !strings.Contains(out, missing) {
			t.Errorf("without %s: %v %s", missing, err, out)
		}
	}
}

// The chart ships a copy of the generated CRDs.
func TestChartCRD(t *testing.T) {
	for _, name := range []string{"workspaces.lhns.github.io_workspaces.yaml", "workspaces.lhns.github.io_users.yaml", "workspaces.lhns.github.io_diskdeletions.yaml", "workspaces.lhns.github.io_accounts.yaml", "workspaces.lhns.github.io_setups.yaml"} {
		a, err := os.ReadFile("../../config/crd/" + name)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(chart + "/crds/" + name)
		if err != nil || string(a) != string(b) {
			t.Error("run `make chart-crd`", err)
		}
	}
}

// Limits count on one gateway: the chart allows no second. Needs helm.
func TestChartUserLimits(t *testing.T) {
	limited := append(slices.Clone(gatewayValues), "--set", "config.userLimits.sandboxes=3", "--set", "config.userLimits.storage=50Gi")
	out, err := renderChart(t, limited...)
	for _, want := range []string{"sandboxes: 3", "storage: 50Gi", "rollingUpdate: {maxSurge: 0, maxUnavailable: 1}"} {
		if err != nil || !strings.Contains(out, want) {
			t.Error(err, "misses", want)
		}
	}
	if out, err := renderChart(t, append(limited, "--set", "gateway.replicas=2")...); err == nil || !strings.Contains(out, "gateway.replicas 1") {
		t.Error("two gateways with limits:", err)
	}
	// Without limits nothing changes.
	if out, err := renderChart(t, append(slices.Clone(gatewayValues), "--set", "gateway.replicas=2")...); err != nil || strings.Contains(out, "maxSurge") {
		t.Error(err)
	}
}

// The chart turns the deletion of kept disks on, and refuses a number it can't mean. Needs helm.
func TestChartKeptDisks(t *testing.T) {
	out, err := renderChart(t)
	if err != nil || !strings.Contains(out, "keptDisks:\n      days: 14\n") {
		t.Fatal(err, out)
	}
	if out, err := renderChart(t, "--set", "config.keptDisks.days=0"); err != nil || !strings.Contains(out, "days: 0") {
		t.Error(err, out)
	}
	for _, bad := range []string{"-1", "1.5", "3651", "soon"} {
		if out, err := renderChart(t, "--set", "config.keptDisks.days="+bad); err == nil || !strings.Contains(out, "keptDisks.days") {
			t.Errorf("%s: %v %s", bad, err, out)
		}
	}
}
