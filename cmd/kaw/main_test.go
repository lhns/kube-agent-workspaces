// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
)

func TestCommands(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	run := func(args ...string) (string, error) {
		cmd := command(func(kubeFlags) (client.Client, string, error) { return c, "ns", nil })
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		err := cmd.ExecuteContext(context.Background())
		return out.String(), err
	}
	must := func(args ...string) string {
		out, err := run(args...)
		if err != nil {
			t.Fatal(args, err, out)
		}
		return out
	}
	get := func() (ws v1alpha1.Workspace) {
		if err := c.Get(context.Background(), types.NamespacedName{Namespace: "ns", Name: "demo"}, &ws); err != nil {
			t.Fatal(err)
		}
		return ws
	}

	if _, err := run("create", "demo"); err == nil {
		t.Error("created without owner")
	}
	if _, err := run("create", "demo", "--owner", "a", "--ref", "main"); err == nil {
		t.Error("ref without repo")
	}
	must("create", "demo", "--owner", "alice", "--repo", "https://github.com/a/b", "--ref", "main", "--size", "3Gi",
		"--profile", "big", "--grant", "x", "--grant", "y")
	ws := get()
	if ws.Spec.Owner != "alice" || ws.Spec.Repository.Ref != "main" || ws.Spec.Storage != "3Gi" || ws.Spec.Profile != "big" || len(ws.Spec.Grants) != 2 {
		t.Errorf("%+v", ws.Spec)
	}
	must("stop", "demo")
	if get().Spec.PowerState != v1alpha1.PowerOff {
		t.Error("not stopped")
	}
	must("start", "demo")
	if get().Spec.PowerState != v1alpha1.PowerOn {
		t.Error("not started")
	}
	if out := must("list"); !strings.Contains(out, "demo") || !strings.Contains(out, "alice") {
		t.Error(out)
	}
	if out := must("delete", "demo"); !strings.Contains(out, "demo-home") {
		t.Error(out)
	}
}
