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

// The chart's Role must be the generated one, and nothing may delete volumes. Needs helm.
func TestChartRBAC(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("no helm")
	}
	out, err := exec.Command("helm", "template", "r", chart, "--kube-version", "1.31.0", "--show-only", "templates/rbac.yaml").Output()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("../../config/rbac/role.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var generated, rendered rbacv1.Role
	if err := yaml.Unmarshal(b, &generated); err != nil {
		t.Fatal(err)
	}
	for _, doc := range strings.Split(string(out), "\n---") {
		var r rbacv1.Role
		if err := yaml.Unmarshal([]byte(doc), &r); err != nil {
			t.Fatal(err)
		}
		if r.Kind == "Role" {
			rendered = r
		}
	}
	if !reflect.DeepEqual(generated.Rules, rendered.Rules) {
		t.Errorf("chart and config/rbac differ:\n%v\n%v", rendered.Rules, generated.Rules)
	}
	for _, r := range rendered.Rules {
		if slices.ContainsFunc(r.Verbs, func(v string) bool { return v == "delete" || v == "deletecollection" || v == "*" }) {
			t.Errorf("may delete %v", r.Resources)
		}
	}
}

// The chart ships a copy of the generated CRD.
func TestChartCRD(t *testing.T) {
	const name = "workspaces.lhns.github.io_workspaces.yaml"
	a, err := os.ReadFile("../../config/crd/" + name)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(chart + "/crds/" + name)
	if err != nil || string(a) != string(b) {
		t.Error("run `make chart-crd`", err)
	}
}
