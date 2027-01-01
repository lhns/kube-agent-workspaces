// SPDX-License-Identifier: Apache-2.0

// Package setup is what gateway and controller agree on about a user's setup (ADR 0046): which
// paths and content it may have, how large it may be and how a sandbox reads it
// (docs/research/setup-api.md).
package setup

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
)

const (
	// MaxSize is of setup.json. Its content as base64 and what the cluster keeps about each
	// path then fit the Setup object, and the file fits a ConfigMap.
	MaxSize = 900_000
	// MaxFiles, MaxPath and MaxPaths bound what paths add to the Setup object, where the cluster
	// writes some characters six times as long, and once more in managedFields.
	MaxFiles = 200
	MaxPath  = 200
	MaxPaths = 16 << 10
)

// Problem is why something can't be part of a setup, as a sentence for the user. Field is that of
// the request which is at fault, if one is.
type Problem struct{ Field, Message string }

func (p Problem) Error() string { return p.Message }

const (
	notHome = "Files can only be in the home folder. Start the path with ~/."
	noName  = "This isn't a file name."
	NotText = "This file isn't text. Let the script download it instead."
	tooMany = "Your setup has too many files: 200 fit, with paths of 16 KB together."
)

// platform are the folders of the platform's own servers and notes. The one list there is: it
// grows when we add a server, not when a user finds a new program.
var platform = []string{".paseo", ".t3", ".kaw"}

// Path returns a path below the home, without "~/", or why it can't be used. field names it.
func Path(field, path string) (string, error) {
	refuse := func(message string) (string, error) { return "", Problem{field, message} }
	if !utf8.ValidString(path) {
		return refuse(noName)
	}
	path = strings.TrimPrefix(path, "~/")
	parts := strings.Split(path, "/")
	if strings.HasPrefix(path, "/") || strings.HasPrefix(path, "~") || slices.Contains(parts, "..") {
		return refuse(notHome)
	}
	hidden := func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) }
	if slices.Contains(parts, "") || slices.Contains(parts, ".") || strings.ContainsFunc(path, hidden) {
		return refuse(noName)
	}
	if len(path) > MaxPath {
		return refuse("This path is too long: use at most 200 bytes.")
	}
	// Also another case or Unicode form, which some file system or program may read as ours.
	first, _, _ := strings.Cut(strings.ToLower(norm.NFKC.String(path)), "/")
	if slices.Contains(platform, first) {
		return refuse("~/" + first + " belongs to the platform, so it can't be part of your setup.")
	}
	return path, nil
}

// Text reports content that isn't text.
func Text(content []byte) error {
	if !utf8.Valid(content) || bytes.IndexByte(content, 0) >= 0 {
		return Problem{"content", NotText}
	}
	return nil
}

// Overlap reports a file or link at path that would be below another one of files, or above.
func Overlap(files map[string]v1alpha1.SetupFile, path string) error {
	for i := range len(path) {
		if path[i] != '/' {
			continue
		}
		if f, ok := files[path[:i]]; ok {
			what := "file"
			if f.Link != "" {
				what = "link"
			}
			return Problem{"path", fmt.Sprintf("~/%s is a %s here, so nothing can be put below it.", path[:i], what)}
		}
	}
	for other := range files {
		if strings.HasPrefix(other, path+"/") {
			return Problem{"path", fmt.Sprintf("Your setup has files below ~/%s, so it can't be a file or a link.", path)}
		}
	}
	return nil
}

// Fits reports a setup that is too large for its objects.
func Fits(spec v1alpha1.SetupSpec) error {
	paths := 0
	for path, f := range spec.Files {
		paths += len(path) + len(f.Link)
	}
	if len(spec.Files) > MaxFiles || paths > MaxPaths {
		return Problem{"", tooMany}
	}
	if size := Size(spec); size > MaxSize {
		// Rounded up, so that it never reads as fitting.
		mb := strconv.FormatFloat(math.Ceil(float64(size)/1e5)/10, 'f', 1, 64)
		return Problem{"", "Your setup is too large: " + mb + " MB, and 900 KB fit. Let the script download what is large."}
	}
	return nil
}

// Check reports why a stored setup can't be shown to a sandbox: whoever writes it past the user
// API is checked here.
func Check(spec v1alpha1.SetupSpec) error {
	for _, path := range slices.Sorted(maps.Keys(spec.Files)) {
		f := spec.Files[path]
		if clean, err := Path("path", path); err != nil || clean != path {
			return fmt.Errorf("the path %q can't be used", path)
		}
		if f.Link != "" {
			if clean, err := Path("link", f.Link); err != nil || clean != f.Link || len(f.Content) > 0 || f.Executable {
				return fmt.Errorf("the link %q can't be used", path)
			}
		}
		if err := Text(f.Content); err != nil {
			return fmt.Errorf("%q isn't text", path)
		}
		if err := Overlap(spec.Files, path); err != nil {
			return err
		}
	}
	if s := spec.Script; s != nil && Text(s.Content) != nil {
		return fmt.Errorf("the script isn't text")
	}
	return Fits(spec)
}

type file struct {
	Content    *string `json:"content,omitempty"`
	Link       string  `json:"link,omitempty"`
	Executable bool    `json:"executable,omitempty"`
}

type document struct {
	Version string          `json:"version"`
	Files   map[string]file `json:"files"`
	Script  string          `json:"script,omitempty"`
}

// encode writes text as it is: Go would make each <, > and & six bytes long.
func encode(v any) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		panic(err) // strings and booleans always marshal
	}
	return b.Bytes()
}

func hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:16])
}

// Render is setup.json and its version. The zero spec is a setup that is off.
func Render(spec v1alpha1.SetupSpec) (data []byte, version string) {
	d := document{Files: map[string]file{}}
	for path, f := range spec.Files {
		out := file{Link: f.Link, Executable: f.Executable}
		if f.Link == "" {
			out.Content = new(string(f.Content))
		}
		d.Files[path] = out
	}
	if spec.Script != nil {
		d.Script = string(spec.Script.Content)
	}
	d.Version = hash(encode(d))
	return encode(d), d.Version
}

// Size is that of setup.json, which is what counts.
func Size(spec v1alpha1.SetupSpec) int {
	data, _ := Render(spec)
	return len(data)
}

// FileVersion stands for the content of one file or link, so that two windows that change it
// don't overwrite each other.
func FileVersion(f v1alpha1.SetupFile) string {
	// As text: an empty file is read back as none.
	return hash(encode([]any{f.Link, f.Executable, string(f.Content)}))
}

// ScriptVersion is FileVersion for the script; "" without one.
func ScriptVersion(s *v1alpha1.SetupScript) string {
	if s == nil || len(s.Content) == 0 {
		return ""
	}
	return hash(encode(s.Content))
}
