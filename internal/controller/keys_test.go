// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"errors"
	"slices"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/llm"
)

type probeLLM struct {
	llm.API
	filtered bool
	err      error
}

func (p *probeLLM) FiltersModelCalls(context.Context) (bool, error) { return p.filtered, p.err }

// keysOver is a KeyReconciler that sees these objects.
func keysOver(t *testing.T, api llm.API, objs ...client.Object) *KeyReconciler {
	c := fakeWith(t, objs...)
	return &KeyReconciler{applier: applier{Client: c, APIReader: c}, Namespace: "ns", Config: &config.LiteLLM{Service: "llm"}, LLM: api}
}

// The new LiteLLM answering the probe is not enough while the old one may answer too.
func TestKeyRoutesWaitForTheRollout(t *testing.T) {
	for name, c := range map[string]struct {
		replicas, updated int32
		open              bool
	}{
		"rolling":    {replicas: 2, updated: 1},
		"old only":   {replicas: 1},
		"rolled out": {replicas: 1, updated: 1, open: true},
	} {
		d := &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: "llm", Namespace: "ns"},
			Status:     appsv1.DeploymentStatus{Replicas: c.replicas, UpdatedReplicas: c.updated, AvailableReplicas: 1},
		}
		routes, err := keysOver(t, &probeLLM{filtered: true}, d).routes(t.Context())
		if err != nil || slices.Contains(routes, "/v1/messages") != c.open {
			t.Error(name, routes, err)
		}
	}
}

// The old LiteLLM of an upgrade must not get keys that reach the routes it doesn't check.
func TestKeyRoutesWaitForTheFilter(t *testing.T) {
	probe := &probeLLM{}
	r := keysOver(t, probe)
	want := func(routes []string, fails bool) {
		t.Helper()
		got, err := r.routes(t.Context())
		if (err != nil) != fails || !slices.Equal(got, routes) {
			t.Errorf("routes %v, %v", got, err)
		}
	}
	want(chatRoutes, false)
	probe.err = errors.New("down")
	want(chatRoutes, true)
	probe.filtered, probe.err = true, nil
	want(keyRoutes, false)
	// Once seen, not asked again: LiteLLM logs every refusal.
	probe.filtered = false
	want(keyRoutes, false)
	if slices.Contains(chatRoutes, "/v1/messages") || !slices.Contains(keyRoutes, "/v1/responses") {
		t.Error("the lists")
	}
}
