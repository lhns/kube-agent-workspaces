// SPDX-License-Identifier: Apache-2.0

package llm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// LiteLLM counts a web search only at a price sent with the tokens' prices.
func TestDeploymentPrice(t *testing.T) {
	var got struct {
		Params struct {
			Input  float64            `json:"input_cost_per_token"`
			Search map[string]float64 `json:"search_context_cost_per_query"`
		} `json:"litellm_params"`
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
	}))
	defer s.Close()
	if err := New(s.URL, "sk-x").CreateDeployment(t.Context(), Deployment{Price: &Price{Input: 4, WebSearch: 10}}); err != nil {
		t.Fatal(err)
	}
	if got.Params.Input != 4e-6 || len(got.Params.Search) != 3 || got.Params.Search["search_context_size_medium"] != 0.01 {
		t.Errorf("%+v", got.Params)
	}
}
