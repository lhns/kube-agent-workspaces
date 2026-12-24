// SPDX-License-Identifier: Apache-2.0

package llm

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestLive asks a real LiteLLM what the controller relies on for accounts, with test/litellm's
// mock as the vendor. It runs only with KAW_LIVE_LITELLM set to LiteLLM's URL, and needs the
// settings of test/litellm/accounts.yaml.
func TestLive(t *testing.T) {
	url := os.Getenv("KAW_LIVE_LITELLM")
	if url == "" {
		t.Skip("KAW_LIVE_LITELLM not set")
	}
	ctx := t.Context()
	c := New(url, "sk-throwaway-master")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	run := time.Now().Format("150405")
	user := "live-" + run + ".own"
	must(c.CreateUser(ctx, user, User{}))
	got, err := c.User(ctx, user)
	must(err)
	if got == nil || got.MaxBudget != 0 {
		t.Fatalf("user: %+v", got)
	}

	find := func(id string) *Deployment {
		t.Helper()
		all, err := c.Deployments(ctx)
		must(err)
		for _, d := range all {
			if d.ID == id {
				return &d
			}
		}
		return nil
	}
	for _, test := range []struct {
		model        string
		free, priced bool
	}{
		{"deepseek/deepseek-v4-pro", false, true},
		{"anthropic/claude-opus-5-5", false, true},
		{"openai/gpt-6.2-sol", false, true},
		{"openrouter/openai/gpt-6.2-sol", false, true},
		{"openrouter/never/heard-of-" + run, false, false},
		{"openrouter/never/heard-either-" + run, true, true},
		{"deepseek/never-heard-of-" + run, false, false},
	} {
		id := "live-" + run + "-" + strings.ReplaceAll(test.model, "/", "_")
		d := Deployment{ID: id, Name: "u/x/" + id, Model: test.model, APIBase: "http://kaw-llm-mock:8000/v1",
			APIKey: "sk-made-up-live", Free: test.free, Info: map[string]string{"kaw_version": "7"}}
		must(c.CreateDeployment(ctx, d))
		have := find(id)
		if have == nil || have.Name != d.Name || have.Info["kaw_version"] != "7" || have.Priced != test.priced || have.APIKey != "" {
			t.Errorf("%s (free %v): %+v", test.model, test.free, have)
		}
		if c.CreateDeployment(ctx, d) == nil {
			t.Error(test.model, "made twice")
		}
		must(c.DeleteDeployment(ctx, id))
		must(c.DeleteDeployment(ctx, id))
		if find(id) != nil {
			t.Error(test.model, "not deleted")
		}
	}

	k := Key{Alias: "live-" + run, UserID: user, Models: []string{"u/x/a"}, Aliases: map[string]string{"a": "u/x/a"},
		Routes: []string{"/v1/messages"}, Metadata: map[string]string{"kaw-account": "a1"}}
	value := "sk-live-made-up-" + run + run
	must(c.CreateKey(ctx, value, k))
	have, err := c.Key(ctx, value)
	must(err)
	if have == nil || have.Aliases["a"] != "u/x/a" || have.MaxBudget != 0 || have.UserID != user {
		t.Fatalf("key: %+v", have)
	}
	k.Models, k.Aliases = []string{"u/x/b"}, map[string]string{"b": "u/x/b"}
	must(c.UpdateKey(ctx, value, k))
	all, err := c.Keys(ctx)
	must(err)
	found := false
	for _, got := range all {
		if got.ID == have.ID {
			found = got.Aliases["b"] == "u/x/b" && len(got.Aliases) == 1 && got.Metadata["kaw-account"] == "a1"
		}
	}
	if !found {
		t.Error("the listed key lacks its aliases or metadata")
	}
	must(c.DeleteKey(ctx, have.ID))

	// What the intake's classification reads.
	for model, key := range map[string]string{"custom_openai/mock": "sk-fine-made-up", "openai/gone": "sk-fine-made-up", "anthropic/claude-opus-5-5": "sk-refused-made-up"} {
		said, err := c.TestDeployment(ctx, Deployment{Model: model, APIBase: "http://kaw-llm-mock:8000/v1", APIKey: key})
		must(err)
		kind, _, _ := strings.Cut(said, ":")
		t.Log(model, key, "->", kind)
		switch {
		case key == "sk-refused-made-up" && kind != "litellm.AuthenticationError",
			model == "openai/gone" && kind != "litellm.NotFoundError",
			model == "custom_openai/mock" && said != "":
			t.Error(model, key, kind)
		}
	}
}
