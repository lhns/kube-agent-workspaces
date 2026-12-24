// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/lhns/kube-agent-workspaces/internal/llm"
)

type probeLLM struct {
	llm.API
	filtered bool
	err      error
}

func (p *probeLLM) FiltersModelCalls(context.Context) (bool, error) { return p.filtered, p.err }

// The old LiteLLM of an upgrade must not get keys that reach the routes it doesn't check.
func TestKeyRoutesWaitForTheFilter(t *testing.T) {
	probe := &probeLLM{}
	r := &KeyReconciler{LLM: probe}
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
