// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
)

func TestBudget(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(&v1alpha1.Workspace{
		ObjectMeta: metav1.ObjectMeta{Name: "spent", Namespace: "ns"},
		Status:     v1alpha1.WorkspaceStatus{Cost: &v1alpha1.Cost{Spend: "0.25", Budget: "5"}},
	}).Build()
	run := func(args ...string) string {
		cmd := command(func(kubeFlags) (client.Client, string, error) { return c, "ns", nil })
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs(args)
		if err := cmd.ExecuteContext(context.Background()); err != nil {
			t.Fatal(args, err)
		}
		return out.String()
	}
	run("create", "demo", "--owner", "a", "--budget", "2.5")
	ws := v1alpha1.Workspace{}
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "demo"}, &ws); err != nil || ws.Spec.Budget != "2.5" {
		t.Error(err, ws.Spec.Budget)
	}
	if out := run("list"); !strings.Contains(out, "$0.25/$5") {
		t.Error(out)
	}
}
