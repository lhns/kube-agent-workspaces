// SPDX-License-Identifier: Apache-2.0

package setup

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
)

func TestPath(t *testing.T) {
	for in, want := range map[string]string{
		"~/.claude/CLAUDE.md": ".claude/CLAUDE.md",
		".local/bin/today":    ".local/bin/today",
		"a b/<c> & d":         "a b/<c> & d",
		".paseos":             ".paseos",
		"x/.paseo":            "x/.paseo",
	} {
		if got, err := Path("path", in); err != nil || got != want {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
	for in, want := range map[string]string{
		"/etc/passwd": notHome, "~root/x": notHome, "~": notHome, "..": notHome, "a/../b": notHome, "~/../x": notHome,
		"": noName, "~/": noName, ".": noName, "a//b": noName, "a/": noName, "./a": noName, "a/./b": noName,
		"a\nb": noName, "a\x00": noName, "a\x7f": noName, "a\u0085": noName, "a\u200bb": noName, "\u202ea": noName, "a\u2028": noName,
		"a\xff":                          noName,
		".paseo":                         "~/.paseo belongs",
		"~/.paseo/config.json":           "~/.paseo belongs",
		".Paseo/x":                       "~/.paseo belongs",
		".T3":                            "~/.t3 belongs",
		".KAW/setup":                     "~/.kaw belongs",
		"\uff0epaseo":                    "~/.paseo belongs", // fullwidth full stop
		".\uff50aseo":                    "~/.paseo belongs",
		".pa\u017feo":                    "~/.paseo belongs", // long s
		".\u212aaw":                      "~/.kaw belongs",   // kelvin sign
		".t\uff13\uff0fx":                "~/.t3 belongs",
		strings.Repeat("a", 201):         "too long",
		"b/" + strings.Repeat("c/", 100): noName,
	} {
		if _, err := Path("path", in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", in, err, want)
		}
	}
}

func files(paths ...string) map[string]v1alpha1.SetupFile {
	out := map[string]v1alpha1.SetupFile{}
	for _, p := range paths {
		out[p] = v1alpha1.SetupFile{}
	}
	return out
}

func TestOverlap(t *testing.T) {
	have := files("a/b")
	have[".agents/skills"] = v1alpha1.SetupFile{Link: ".claude/skills"}
	for path, want := range map[string]string{
		".agents/skills/x": "~/.agents/skills is a link here, so nothing can be put below it.",
		"a/b/c/d":          "~/a/b is a file here",
		"a":                "has files below ~/a,",
		"a/bc":             "",
		"a/b":              "",
	} {
		err := Overlap(have, path)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: %v", path, err)
		}
	}
}

func TestRender(t *testing.T) {
	spec := v1alpha1.SetupSpec{
		Files: map[string]v1alpha1.SetupFile{
			"a":     {Content: []byte("<b> & c"), Executable: true},
			"empty": {},
			"l":     {Link: "a"},
		},
		Script: &v1alpha1.SetupScript{Content: []byte("mise install\n")},
	}
	data, version := Render(spec)
	want := `{"version":"` + version + `","files":{"a":{"content":"<b> & c","executable":true},"empty":{"content":""},"l":{"link":"a"}},"script":"mise install\n"}` + "\n"
	if string(data) != want || len(version) != 32 || Size(spec) != len(data) {
		t.Errorf("%s", data)
	}
	off, offVersion := Render(v1alpha1.SetupSpec{})
	if string(off) != `{"version":"`+offVersion+`","files":{}}`+"\n" || offVersion == version {
		t.Errorf("%s", off)
	}
	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
}

func TestVersions(t *testing.T) {
	seen := map[string]bool{}
	for _, f := range []v1alpha1.SetupFile{{}, {Content: []byte("a")}, {Content: []byte("a"), Executable: true}, {Link: "a"}} {
		seen[FileVersion(f)] = true
	}
	if len(seen) != 4 || ScriptVersion(nil) != "" || ScriptVersion(&v1alpha1.SetupScript{Content: []byte("a")}) == "" {
		t.Error(seen)
	}
}

func TestFits(t *testing.T) {
	// What JSON must escape counts as long as it is written.
	for _, c := range []string{"a", "<", "\"", "\\", "\x01", "\u2028"} {
		one := len(encode(c)) - 3 // quotes and newline
		base := Size(v1alpha1.SetupSpec{Files: files("f")})
		n := (MaxSize - base) / one
		spec := v1alpha1.SetupSpec{Files: map[string]v1alpha1.SetupFile{"f": {Content: []byte(strings.Repeat(c, n))}}}
		if err := Fits(spec); err != nil {
			t.Errorf("%q: %v", c, err)
		}
		spec.Files["f"] = v1alpha1.SetupFile{Content: []byte(strings.Repeat(c, n+MaxSize/one))}
		if err := Fits(spec); err == nil || !strings.Contains(err.Error(), "MB, and 900 KB fit. Let the script download what is large.") {
			t.Errorf("%q: %v", c, err)
		}
	}
	if err := Fits(v1alpha1.SetupSpec{Script: &v1alpha1.SetupScript{Content: []byte(strings.Repeat("x", 1_050_000))}}); err == nil || !strings.Contains(err.Error(), "1.1 MB") {
		t.Error(err)
	}
}

func TestCheck(t *testing.T) {
	ok := v1alpha1.SetupSpec{Files: map[string]v1alpha1.SetupFile{"a": {Content: []byte("x")}, "b": {Link: "c"}}}
	if err := Check(ok); err != nil {
		t.Fatal(err)
	}
	for name, spec := range map[string]v1alpha1.SetupSpec{
		"path":    {Files: files(".paseo/x")},
		"tilde":   {Files: files("~/x")},
		"link":    {Files: map[string]v1alpha1.SetupFile{"a": {Link: "../x"}}},
		"both":    {Files: map[string]v1alpha1.SetupFile{"a": {Link: "b", Content: []byte("x")}}},
		"overlap": {Files: files("a", "a/b")},
		"binary":  {Files: map[string]v1alpha1.SetupFile{"a": {Content: []byte{0}}}},
		"script":  {Script: &v1alpha1.SetupScript{Content: []byte{0xff}}},
	} {
		if Check(spec) == nil {
			t.Error(name, "passed")
		}
	}
}
