// SPDX-License-Identifier: Apache-2.0

// The field of a sandbox from before the second interface, which the gateway doesn't have yet
// (secondUI: "restart", of a running one): added to its answer, until the sandbox is stopped or started.
package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
)

type oldOnes struct {
	mu    sync.Mutex
	names map[string]bool
}

func newBefore(list string) *oldOnes {
	o := &oldOnes{names: map[string]bool{}}
	for _, name := range strings.Split(list, ",") {
		o.names[name] = name != ""
	}
	return o
}

func (o *oldOnes) restarted(name string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.names, name)
}

func (o *oldOnes) say(h http.Handler, w http.ResponseWriter, r *http.Request) {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	var body map[string]any
	if rec.Code == http.StatusOK && json.Unmarshal(rec.Body.Bytes(), &body) == nil {
		list, _ := body["workspaces"].([]any)
		o.mu.Lock()
		for _, entry := range list {
			if ws, ok := entry.(map[string]any); ok && o.names[ws["name"].(string)] && ws["phase"] == "Running" {
				ws["secondUI"] = "restart"
			}
		}
		o.mu.Unlock()
		rec.Body.Reset()
		_ = json.NewEncoder(rec.Body).Encode(body)
	}
	maps.Copy(w.Header(), rec.Header())
	w.Header().Del("Content-Length")
	w.WriteHeader(rec.Code)
	_, _ = w.Write(rec.Body.Bytes())
}
