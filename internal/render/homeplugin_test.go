// SPDX-License-Identifier: Apache-2.0

package render

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

// TestHomePlugin runs the script that lists the plugin in the home server's config. It needs node.
func TestHomePlugin(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	shipped := t.TempDir()
	if err := os.WriteFile(filepath.Join(shipped, "paseo-plugin.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	none := filepath.Join(t.TempDir(), "none")
	entry := func(extra map[string]any) map[string]any {
		e := map[string]any{"source": "directory", "path": shipped}
		for k, v := range extra {
			e[k] = v
		}
		return e
	}
	run := func(t *testing.T, before, dir string) (after string) {
		t.Helper()
		home := filepath.Join(t.TempDir(), "home") // not there yet, as on a new volume
		file := filepath.Join(home, "config.json")
		if before != "" {
			if err := os.MkdirAll(home, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(before), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command(node, "homeplugin.js", dir)
		cmd.Env = append(os.Environ(), "PASEO_HOME="+home)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		b, err := os.ReadFile(file)
		if os.IsNotExist(err) {
			return ""
		}
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	decode := func(t *testing.T, s string) (m map[string]any) {
		t.Helper()
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			t.Fatal(err, s)
		}
		return m
	}

	t.Run("new volume", func(t *testing.T) {
		got := decode(t, run(t, "", shipped))
		// The rest is what Paseo would have written itself.
		if got["pluginsEnabled"] != true || got["version"] != 1.0 || got["daemon"].(map[string]any)["relay"].(map[string]any)["enabled"] != false {
			t.Error(got)
		}
		if !reflect.DeepEqual(got["plugins"], map[string]any{"kube-agent-workspaces": entry(nil)}) {
			t.Error(got["plugins"])
		}
	})
	t.Run("the user's settings stay", func(t *testing.T) {
		got := decode(t, run(t, `{"version":1,"agents":{"x":1},"pluginsEnabled":false,"plugins":{"mine":{"source":"directory","path":"/m"},"kube-agent-workspaces":{"source":"directory","path":"/old","enabled":false}}}`, shipped))
		want := map[string]any{"mine": map[string]any{"source": "directory", "path": "/m"}, "kube-agent-workspaces": entry(map[string]any{"enabled": false})}
		if got["pluginsEnabled"] != true || !reflect.DeepEqual(got["plugins"], want) || !reflect.DeepEqual(got["agents"], map[string]any{"x": 1.0}) {
			t.Error(got)
		}
	})
	t.Run("nothing to do", func(t *testing.T) {
		before := `{"pluginsEnabled":true,"plugins":{"kube-agent-workspaces":` + string(must(json.Marshal(entry(nil)))) + `}}`
		if after := run(t, before, shipped); after != before {
			t.Error("rewritten:", after)
		}
	})
	t.Run("an image without the plugin", func(t *testing.T) {
		if after := run(t, "", none); after != "" {
			t.Error("created:", after)
		}
		before := `{"version":1}`
		if after := run(t, before, none); after != before {
			t.Error("changed:", after)
		}
		got := decode(t, run(t, `{"pluginsEnabled":true,"plugins":{"kube-agent-workspaces":{"source":"directory","path":"/x"}}}`, none))
		if !reflect.DeepEqual(got["plugins"], map[string]any{}) || got["pluginsEnabled"] != true {
			t.Error(got)
		}
	})
	t.Run("a file that is no JSON is left alone", func(t *testing.T) {
		if after := run(t, "{ // mine", shipped); after != "{ // mine" {
			t.Error(after)
		}
	})
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}
