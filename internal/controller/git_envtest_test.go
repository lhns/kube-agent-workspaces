// SPDX-License-Identifier: Apache-2.0

// controller-runtime's envtest does not build on Windows.
//go:build !windows

package controller

import (
	"reflect"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

func TestOpeningAServerReplacesTheProxyOnly(t *testing.T) {
	ctx := need(t)
	check(suite.c.Create(ctx, newWS("opens")))
	cm, dep := &corev1.ConfigMap{}, &appsv1.Deployment{}
	eventually(t, "the proxy", func() bool {
		return suite.c.Get(ctx, key("opens-proxy"), cm) == nil && suite.c.Get(ctx, key("opens-proxy"), dep) == nil
	})
	hash := dep.Spec.Template.Annotations[names.AnnotationConfigHash]
	before := sandbox()
	eventually(t, "the sandbox", func() bool { return suite.c.Get(ctx, key("opens"), before) == nil })

	check(update(t, "opens", func(w *v1alpha1.Workspace) { w.Spec.GitServers = []string{"codeberg.org", "kubernetes.default.svc"} }))
	eventually(t, "the server is opened", func() bool {
		get(t, "opens-proxy", cm)
		get(t, "opens-proxy", dep)
		return strings.Contains(cm.Data["tls.yaml"], "codeberg.org") && dep.Spec.Template.Annotations[names.AnnotationConfigHash] != hash
	})
	// A name of the cluster's own is left out, also when written past the gateway.
	if strings.Contains(cm.Data["tls.yaml"], "kubernetes.default") {
		t.Error("a Service's name was opened")
	}
	after := sandbox()
	get(t, "opens", after)
	if !reflect.DeepEqual(before.Object["spec"], after.Object["spec"]) {
		t.Error("the sandbox changed")
	}

	check(update(t, "opens", func(w *v1alpha1.Workspace) { w.Spec.GitServers = nil }))
	eventually(t, "closed", func() bool {
		get(t, "opens-proxy", dep)
		return dep.Spec.Template.Annotations[names.AnnotationConfigHash] == hash
	})
}

// What an API server refuses, whoever writes: wildcards, addresses and the like.
func TestGitServersAreNames(t *testing.T) {
	ctx := need(t)
	for i, server := range []string{"*", "*.example.org", "10.0.0.1", "::1", "localhost", "a.example.org.", "A.example.org",
		"a.example.org/x", "a.example.org, b.example.org", "0x7f.0.0.0x1", "user@example.org"} {
		ws := newWS("badserver-"+string(rune('a'+i)), func(w *v1alpha1.Workspace) { w.Spec.GitServers = []string{server} })
		if err := suite.c.Create(ctx, ws); !apierrors.IsInvalid(err) {
			t.Errorf("%q: %v", server, err)
		}
	}
	many := newWS("many", func(w *v1alpha1.Workspace) {
		for i := range 21 {
			w.Spec.GitServers = append(w.Spec.GitServers, "s"+string(rune('a'+i))+".example.org")
		}
	})
	if err := suite.c.Create(ctx, many); !apierrors.IsInvalid(err) {
		t.Error(err)
	}
}

// A sandbox whose repository's host nothing opens starts all the same: its clone says so.
func TestRepositoryOfAHostThatIsClosed(t *testing.T) {
	ctx := need(t)
	check(suite.c.Create(ctx, newWS("closed", func(w *v1alpha1.Workspace) {
		w.Spec.Repository = &v1alpha1.Repository{URL: "https://gitlab.com/a/b"}
	})))
	waitPhase(t, "closed", v1alpha1.PhaseStarting, "")
}
