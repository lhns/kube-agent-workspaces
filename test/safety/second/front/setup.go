// SPDX-License-Identifier: Apache-2.0

// The helper in a sandbox, as docs/research/setup-api.md says it answers on port 3775. What the
// real one would find in the home (kept files, the script's run) the test says at /_setup.
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/names"
	"github.com/lhns/kube-agent-workspaces/internal/setup"
)

// A change reaches a sandbox after a moment, as the kubelet brings it.
const arrives = 1500 * time.Millisecond

type helper struct {
	Kept   []kept     `json:"kept"`
	Script *scriptRun `json:"script"`
	Full   bool       `json:"full"`
	// Nothing answers; the change doesn't come; the next "replace" finds another file.
	Silent, Late, Refuse bool
	// "restart" or "image": what the controller says of the pod.
	Problem string

	current, applied string
	since            time.Time
}

type kept struct {
	Path string `json:"path"`
	Why  string `json:"why"`
	Seen string `json:"seen"`
}

type scriptRun struct {
	State   string `json:"state"`
	Since   string `json:"since"`
	Seconds int64  `json:"seconds"`
	Output  string `json:"output"`
}

func (s *standin) helper(name string) *helper {
	if s.helpers[name] == nil {
		s.helpers[name] = &helper{}
	}
	return s.helpers[name]
}

// helperSays sets what the helper of a sandbox has; fields left out stay.
func (s *standin) helperSays(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := r.URL.Query().Get("name")
	h := s.helper(name)
	// Not decoded over what is there, which would mix the entries of lists.
	var body map[string]json.RawMessage
	check(json.NewDecoder(r.Body).Decode(&body))
	for key, into := range map[string]any{"kept": &h.Kept, "script": &h.Script, "full": &h.Full, "silent": &h.Silent, "late": &h.Late, "refuse": &h.Refuse, "problem": &h.Problem} {
		if raw, ok := body[key]; ok {
			switch v := into.(type) {
			case *[]kept:
				*v = nil
			case **scriptRun:
				*v = nil
			}
			check(json.Unmarshal(raw, into))
		}
	}
	if _, ok := body["problem"]; ok {
		s.condition(r.Context(), name, h.Problem)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *standin) condition(ctx context.Context, name, problem string) {
	ws := &v1alpha1.Workspace{}
	if s.c.Get(ctx, client.ObjectKey{Namespace: ns, Name: names.Object(name, "alice")}, ws) != nil {
		check(s.c.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, ws))
	}
	meta.RemoveStatusCondition(&ws.Status.Conditions, v1alpha1.ConditionSetupFollowed)
	if problem != "" {
		reason := v1alpha1.ReasonImageUnable
		if problem == "restart" {
			reason = v1alpha1.ReasonRestartNeeded
		}
		meta.SetStatusCondition(&ws.Status.Conditions, metav1.Condition{Type: v1alpha1.ConditionSetupFollowed, Status: metav1.ConditionFalse, Reason: reason})
	}
	check(s.c.Update(ctx, ws))
}

// version is that of the setup.json the sandbox has in its volume now.
func (s *standin) version(ctx context.Context, ws *v1alpha1.Workspace) string {
	var spec v1alpha1.SetupSpec
	if ws.Spec.UseSetup {
		stored := &v1alpha1.Setup{}
		if s.c.Get(ctx, client.ObjectKey{Namespace: ns, Name: names.User("alice")}, stored) == nil {
			spec = stored.Spec
		}
	}
	_, version := setup.Render(spec)
	return version
}

func (s *standin) serveSetup(w http.ResponseWriter, r *http.Request, object, below string) {
	ws := &v1alpha1.Workspace{}
	if err := s.c.Get(r.Context(), client.ObjectKey{Namespace: ns, Name: object}, ws); err != nil {
		http.Error(w, "gone", http.StatusNotFound)
		return
	}
	h := s.helper(names.Plain(object, "alice"))
	// With the switch off and nothing left, nothing listens.
	if h.Silent || !ws.Spec.UseSetup && len(h.Kept) == 0 {
		http.Error(w, "silent", http.StatusServiceUnavailable)
		return
	}
	version := s.version(r.Context(), ws)
	if version != h.current {
		h.current, h.since = version, time.Now()
	}
	if !h.Late && time.Since(h.since) >= arrives {
		h.applied = version
	}
	var body struct{ Version, Path, Seen string }
	if r.Method == http.MethodPost {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
	}
	switch below {
	case "setup":
	case "setup/run":
		if body.Version != version {
			http.Error(w, "not that version", http.StatusConflict)
			return
		}
		h.applied = version
		h.Script = &scriptRun{State: "running", Since: time.Now().UTC().Format(time.RFC3339), Seconds: 1, Output: "mise installing\n"}
	case "setup/replace":
		i := slices.IndexFunc(h.Kept, func(k kept) bool { return k.Path == body.Path })
		if i >= 0 && h.Refuse {
			h.Refuse, h.Kept[i].Seen = false, "feed"
		}
		if i < 0 || h.Kept[i].Seen != body.Seen {
			http.Error(w, "changed", http.StatusConflict)
			return
		}
		h.Kept = slices.Delete(h.Kept, i, i+1)
	default:
		http.Error(w, "no", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	answer := map[string]any{"version": h.applied, "full": h.Full, "kept": h.Kept}
	if h.Script != nil {
		answer["script"] = h.Script
	}
	_ = json.NewEncoder(w).Encode(answer)
}
