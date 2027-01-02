// SPDX-License-Identifier: Apache-2.0

package gateway

// The user's own setup (ADR 0046, docs/user-api.md). It is kept in a Setup object that only this
// writes, each entry by itself, and the sandbox's helper puts it in place
// (docs/research/setup-api.md). What that says is untrusted, as with projects.

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/render"
	"github.com/lhns/kube-agent-workspaces/internal/setup"
)

const (
	// maxSetupBody is the request for one file or the script; JSON makes some text longer.
	maxSetupBody = 2_000_000
	// helperMaxBytes holds the longest answer: 16 KB of output and the kept paths.
	helperMaxBytes = 512 << 10
	maxOutput      = 16 << 10
	maxKept        = 1000
	runWait        = 10 * time.Second
)

//go:embed setup-example.md
var setupExample string

var (
	errOldSetup      = apiError{http.StatusServiceUnavailable, codeUnavailable, "Your setup can't be saved yet: the administrator has to update the platform's CRDs."}
	errSetupUnsaved  = apiError{http.StatusServiceUnavailable, codeUnavailable, "Your setup can't be saved right now. Try again in a moment."}
	errFileChanged   = apiError{http.StatusConflict, codeConflict, "This file was changed in another window. Copy your text, then reload the page."}
	errScriptChanged = apiError{http.StatusConflict, codeConflict, "The script was changed in another window. Copy your text, then reload the page."}
	errNoFile        = apiError{http.StatusNotFound, codeNotFound, "there is no such file in your setup"}
	tooLargeRequest  = apiError{http.StatusRequestEntityTooLarge, codeInvalid, "Your setup is too large: 900 KB fit. Let the script download what is large."}
)

type setupFileView struct {
	Path       string     `json:"path"`
	Content    *string    `json:"content,omitempty"`
	Link       string     `json:"link,omitempty"`
	Executable bool       `json:"executable,omitempty"`
	Version    string     `json:"version"`
	ChangedAt  *time.Time `json:"changedAt,omitempty"`
}

type setupScriptView struct {
	Content   *string    `json:"content,omitempty"`
	Version   string     `json:"version"`
	ChangedAt *time.Time `json:"changedAt,omitempty"`
}

type setupView struct {
	Version string           `json:"version"`
	Size    int              `json:"size"`
	Limit   int              `json:"limit"`
	Example string           `json:"example"`
	Files   []setupFileView  `json:"files"`
	Script  *setupScriptView `json:"script,omitempty"`
}

// setupSaved answers a change.
type setupSaved struct {
	Version string           `json:"version"`
	Size    int              `json:"size"`
	File    *setupFileView   `json:"file,omitempty"`
	Script  *setupScriptView `json:"script,omitempty"`
}

type putFileRequest struct {
	Path       string  `json:"path"`
	From       string  `json:"from"`
	Version    string  `json:"version"`
	Content    *string `json:"content"`
	Link       *string `json:"link"`
	Executable bool    `json:"executable"`
}

type putScriptRequest struct {
	Content *string `json:"content"`
	Version string  `json:"version"`
}

func setupMethods(path string) []string {
	switch path {
	case "setup":
		return []string{http.MethodGet}
	case "setup/file":
		return []string{http.MethodPut, http.MethodDelete}
	case "setup/script":
		return []string{http.MethodPut}
	}
	return nil
}

// setupPath splits workspaces/{name}/setup[/…].
func setupPath(path string) (sandbox, rest string, ok bool) {
	path, ok = strings.CutPrefix(path, "workspaces/")
	sandbox, below, _ := strings.Cut(path, "/")
	collection, rest, more := strings.Cut(below, "/")
	return sandbox, rest, ok && sandbox != "" && collection == "setup" && more == (rest != "")
}

func sandboxSetupMethods(rest string) []string {
	switch rest {
	case "":
		return []string{http.MethodGet}
	case "run", "replace":
		return []string{http.MethodPost}
	}
	return nil
}

// decodeSetup reads a file or the script. The text must arrive as it was sent: the decoder would
// replace what isn't UTF-8 without a word.
func decodeSetup(r *http.Request, v any) error {
	b, err := io.ReadAll(r.Body)
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		return tooLargeRequest
	case err != nil:
		return invalid("bad request body")
	case !utf8.Valid(b):
		return setup.Problem{Field: "content", Message: setup.NotText}
	}
	r.Body = io.NopCloser(bytes.NewReader(b))
	// An error must not quote the content.
	return decodeSecret(r, v)
}

// ownSetup is the user's Setup, or nil with a new one of theirs that isn't stored yet.
func (h *Handler) ownSetup(ctx context.Context, u *v1alpha1.User) (*v1alpha1.Setup, bool, error) {
	s := &v1alpha1.Setup{}
	err := h.o.Client.Get(ctx, client.ObjectKeyFromObject(u), s)
	switch {
	case apierrors.IsNotFound(err):
		return &v1alpha1.Setup{ObjectMeta: metav1.ObjectMeta{
			Name: u.Name, Namespace: u.Namespace,
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: v1alpha1.GroupVersion.String(), Kind: "User", Name: u.Name, UID: u.UID, Controller: new(true),
			}},
		}}, false, nil
	case meta.IsNoMatchError(err):
		return nil, false, errOldSetup
	case err != nil:
		return nil, false, err
	}
	// One that an earlier User of this name left is about to go with it.
	if ref := metav1.GetControllerOf(s); ref == nil || ref.Kind != "User" || ref.UID != u.UID {
		return nil, false, errSetupUnsaved
	}
	return s, true, nil
}

func changedAt(t *metav1.Time) *time.Time {
	if t == nil {
		return nil
	}
	return new(t.UTC())
}

func fileView(path string, f v1alpha1.SetupFile, content bool) *setupFileView {
	v := &setupFileView{Path: path, Version: setup.FileVersion(f), ChangedAt: changedAt(f.ChangedAt)}
	if content {
		v.Link, v.Executable = f.Link, f.Executable
		if f.Link == "" {
			v.Content = new(string(f.Content))
		}
	}
	return v
}

func scriptView(s *v1alpha1.SetupScript, content bool) *setupScriptView {
	if setup.ScriptVersion(s) == "" {
		return nil
	}
	v := &setupScriptView{Version: setup.ScriptVersion(s), ChangedAt: changedAt(s.ChangedAt)}
	if content {
		v.Content = new(string(s.Content))
	}
	return v
}

// setup serves the paths of setupMethods.
func (h *Handler) setup(r *http.Request, u *v1alpha1.User, path string) (int, any, error) {
	switch {
	case path == "setup":
		s, _, err := h.ownSetup(r.Context(), u)
		if err != nil {
			return 0, nil, err
		}
		data, version := setup.Render(s.Spec)
		out := setupView{Version: version, Size: len(data), Limit: setup.MaxSize, Example: setupExample, Files: []setupFileView{}, Script: scriptView(s.Spec.Script, true)}
		for _, p := range slices.Sorted(maps.Keys(s.Spec.Files)) {
			out.Files = append(out.Files, *fileView(p, s.Spec.Files[p], true))
		}
		return http.StatusOK, out, nil
	case path == "setup/script":
		return h.putScript(r, u)
	case r.Method == http.MethodDelete:
		return h.deleteFile(r, u)
	}
	return h.putFile(r, u)
}

// changeSetup writes what change makes of the user's setup, and only if it was made of what is
// stored: two windows that change different entries don't lose each other's. change alters the
// spec and returns the merge patch that does the same, or nil where nothing is to be written.
func (h *Handler) changeSetup(ctx context.Context, u *v1alpha1.User, change func(*v1alpha1.SetupSpec) (map[string]any, error)) (*v1alpha1.SetupSpec, error) {
	defer h.lock(u.Spec.Name)()
	var err error
	for range 4 {
		s, exists, err2 := h.ownSetup(ctx, u)
		if err2 != nil {
			return nil, err2
		}
		before := *s.Spec.DeepCopy()
		patch, err2 := change(&s.Spec)
		if err2 != nil || patch == nil {
			return &s.Spec, err2
		}
		// What is too large already, written past this API, may still shrink.
		if err := setup.Fits(s.Spec); err != nil && (setup.Size(s.Spec) > setup.Size(before) || len(s.Spec.Files) > len(before.Files)) {
			return nil, err
		}
		if !exists {
			err = h.o.Client.Create(ctx, s, strictFields)
		} else {
			var b []byte
			b, err = json.Marshal(map[string]any{"metadata": map[string]any{"uid": s.UID, "resourceVersion": s.ResourceVersion}, "spec": patch})
			if err == nil {
				err = h.o.Client.Patch(ctx, &v1alpha1.Setup{ObjectMeta: metav1.ObjectMeta{Name: s.Name, Namespace: s.Namespace}},
					client.RawPatch(types.MergePatchType, b), strictFields)
			}
		}
		switch {
		case err == nil:
			return &s.Spec, nil
		case apierrors.IsConflict(err), apierrors.IsAlreadyExists(err), exists && apierrors.IsNotFound(err):
			continue
		// A new object that isn't found is of a kind that the cluster doesn't have.
		case apierrors.IsNotFound(err), meta.IsNoMatchError(err), strings.Contains(err.Error(), `unknown field "spec.`):
			return nil, errOldSetup
		}
		break
	}
	// Never the cluster's words.
	slog.Warn("setup not saved", "user", u.Name, "error", err)
	return nil, errSetupUnsaved
}

func saved(spec *v1alpha1.SetupSpec) setupSaved {
	data, version := setup.Render(*spec)
	return setupSaved{Version: version, Size: len(data)}
}

func (h *Handler) putFile(r *http.Request, u *v1alpha1.User) (int, any, error) {
	var req putFileRequest
	if err := decodeSetup(r, &req); err != nil {
		return 0, nil, err
	}
	path, err := setup.Path("path", req.Path)
	if err != nil {
		return 0, nil, err
	}
	f := v1alpha1.SetupFile{ChangedAt: new(metav1.NewTime(time.Now().Truncate(time.Second))), Executable: req.Executable}
	switch {
	case (req.Content == nil) == (req.Link == nil):
		return 0, nil, invalid("give content or link")
	case req.Link != nil && req.Executable:
		return 0, nil, invalid("a link has no executable")
	case req.From != "" && req.Version == "":
		return 0, nil, invalid("from needs the version of that file")
	case req.Link != nil:
		if f.Link, err = setup.Path("link", *req.Link); err != nil {
			return 0, nil, err
		}
		if f.Link == path {
			return 0, nil, setup.Problem{Field: "link", Message: "A link can't lead to itself."}
		}
	default:
		f.Content = []byte(*req.Content)
		if err := setup.Text(f.Content); err != nil {
			return 0, nil, err
		}
	}
	// As it is; one stored past this API can be moved to a good name too.
	from := strings.TrimPrefix(req.From, "~/")
	if from == "" {
		from = path
	}
	taken := fieldError{apiError{http.StatusConflict, codeConflict, fmt.Sprintf("Your setup already has ~/%s.", path)}, "path"}
	spec, err := h.changeSetup(r.Context(), u, func(spec *v1alpha1.SetupSpec) (map[string]any, error) {
		old, there := spec.Files[from]
		_, used := spec.Files[path]
		switch {
		case req.Version == "" && used:
			return nil, taken
		case req.Version != "" && (!there || setup.FileVersion(old) != req.Version):
			return nil, errFileChanged
		case from != path && used:
			return nil, taken
		}
		// A merge patch keeps what it doesn't name: name all of it.
		entry := map[string]any{"content": nil, "link": nil, "executable": nil, "changedAt": f.ChangedAt}
		if f.Link != "" {
			entry["link"] = f.Link
		} else if len(f.Content) > 0 {
			entry["content"] = f.Content
		}
		if f.Executable {
			entry["executable"] = true
		}
		files := map[string]any{path: entry}
		if from != path {
			delete(spec.Files, from)
			files[from] = nil
		}
		if err := setup.Overlap(spec.Files, path); err != nil {
			return nil, err
		}
		if spec.Files == nil {
			spec.Files = map[string]v1alpha1.SetupFile{}
		}
		spec.Files[path] = f
		return map[string]any{"files": files}, nil
	})
	if err != nil {
		return 0, nil, err
	}
	out := saved(spec)
	out.File = fileView(path, f, false)
	return http.StatusOK, out, nil
}

func (h *Handler) deleteFile(r *http.Request, u *v1alpha1.User) (int, any, error) {
	q := r.URL.Query()
	path, version := strings.TrimPrefix(q.Get("path"), "~/"), q.Get("version")
	if path == "" || version == "" {
		return 0, nil, invalid("give path and version")
	}
	spec, err := h.changeSetup(r.Context(), u, func(spec *v1alpha1.SetupSpec) (map[string]any, error) {
		old, there := spec.Files[path]
		switch {
		case !there:
			return nil, nil
		case setup.FileVersion(old) != version:
			return nil, errFileChanged
		}
		delete(spec.Files, path)
		return map[string]any{"files": map[string]any{path: nil}}, nil
	})
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, saved(spec), nil
}

func (h *Handler) putScript(r *http.Request, u *v1alpha1.User) (int, any, error) {
	var req putScriptRequest
	if err := decodeSetup(r, &req); err != nil {
		return 0, nil, err
	}
	if req.Content == nil {
		return 0, nil, invalid("give content")
	}
	content := []byte(*req.Content)
	if err := setup.Text(content); err != nil {
		return 0, nil, err
	}
	spec, err := h.changeSetup(r.Context(), u, func(spec *v1alpha1.SetupSpec) (map[string]any, error) {
		if setup.ScriptVersion(spec.Script) != req.Version {
			return nil, errScriptChanged
		}
		if len(content) == 0 {
			spec.Script = nil
			return map[string]any{"script": nil}, nil
		}
		spec.Script = &v1alpha1.SetupScript{Content: content, ChangedAt: new(metav1.NewTime(time.Now().Truncate(time.Second)))}
		return map[string]any{"script": spec.Script}, nil
	})
	if err != nil {
		return 0, nil, err
	}
	out := saved(spec)
	out.Script = scriptView(spec.Script, false)
	return http.StatusOK, out, nil
}

// helperReport is the answer of docs/research/setup-api.md.
type helperReport struct {
	Version *string      `json:"version"`
	Full    bool         `json:"full"`
	Kept    []keptFile   `json:"kept"`
	Script  *scriptState `json:"script"`
}

type keptFile struct {
	Path string `json:"path"`
	Why  string `json:"why"`
	Seen string `json:"seen"`
}

type scriptState struct {
	State   string `json:"state"`
	Since   string `json:"since,omitempty"`
	Seconds int64  `json:"seconds"`
	Output  string `json:"output"`
}

// sandboxSetup is what a client gets of it.
type sandboxSetup struct {
	Answered bool         `json:"answered"`
	Version  string       `json:"version"`
	Full     bool         `json:"full"`
	Kept     []keptFile   `json:"kept"`
	Script   *scriptState `json:"script,omitempty"`
	Problem  string       `json:"problem,omitempty"`
}

var (
	hexWord      = regexp.MustCompile(`^[0-9a-f]{0,64}$`)
	keptWhy      = []string{"there", "changed", "deleted", "blocked"}
	scriptStates = []string{"running", "done", "failed", "killed", "interrupted"}
	// Colours and the like of a terminal, which would be left as rubbish without their first byte.
	escapes = regexp.MustCompile("\x1b(\\[[0-?]*[ -/]*[@-~]|\\][^\x07\x1b]*(\x07|\x1b\\\\)|.)")
)

// output is the end of a script's output as plain text.
func output(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || unicode.IsPrint(r) {
			return r
		}
		return -1
	}, escapes.ReplaceAllString(s, ""))
	if len(s) > maxOutput {
		s = s[len(s)-maxOutput:]
		for len(s) > 0 && !utf8.RuneStart(s[0]) {
			s = s[1:]
		}
	}
	return s
}

// checked keeps of an answer only what is known, and whether it is one.
func checked(in helperReport) (sandboxSetup, bool) {
	out := sandboxSetup{Kept: []keptFile{}}
	// Anything else that listens there, such as the helper of the projects, has no version.
	if in.Version == nil || !hexWord.MatchString(*in.Version) {
		return out, false
	}
	out.Answered, out.Version, out.Full = true, *in.Version, in.Full
	seen := map[string]bool{}
	for _, k := range in.Kept {
		path, err := setup.Path("path", k.Path)
		if err != nil || path != k.Path || seen[path] || !slices.Contains(keptWhy, k.Why) || !hexWord.MatchString(k.Seen) || len(out.Kept) >= maxKept {
			continue
		}
		seen[path] = true
		out.Kept = append(out.Kept, k)
	}
	if s := in.Script; s != nil && slices.Contains(scriptStates, s.State) {
		script := scriptState{State: s.State, Seconds: max(s.Seconds, 0), Output: output(s.Output)}
		if at, err := time.Parse(time.RFC3339, s.Since); err == nil {
			script.Since = at.UTC().Format(time.RFC3339)
		}
		out.Script = &script
	}
	return out, true
}

// askHelper sends one request to the sandbox's helper. The status is 0 where nothing answered.
func (h *Handler) askHelper(ctx context.Context, ws *v1alpha1.Workspace, method, path string, body any) (int, sandboxSetup) {
	out := sandboxSetup{Kept: []keptFile{}}
	target := &url.URL{Scheme: "http", Host: fmt.Sprintf("%s.%s.svc:%d", ws.Name, ws.Namespace, render.ProjectsPort)}
	if h.o.Projects != nil {
		target = h.o.Projects(ws)
	}
	status := 0
	err := func() error {
		var sent io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				return err
			}
			sent = bytes.NewReader(b)
		}
		req, err := http.NewRequestWithContext(ctx, method, target.JoinPath(path).String(), sent)
		if err != nil {
			return err
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		res, err := h.projectsClient.Do(req)
		if err != nil {
			return err
		}
		defer func() { _ = res.Body.Close() }()
		status = res.StatusCode
		if status != http.StatusOK {
			return nil
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, helperMaxBytes+1))
		if err != nil {
			return err
		}
		if len(b) > helperMaxBytes {
			return errors.New("the answer is too long")
		}
		var report helperReport
		if err := json.Unmarshal(b, &report); err != nil {
			return errors.New("not an answer") // not the sandbox's bytes in a log
		}
		if clean, ok := checked(report); ok {
			out = clean
		}
		return nil
	}()
	if err != nil {
		slog.Debug("setup of a sandbox", "sandbox", ws.Name, "error", err)
	}
	return status, out
}

// setupProblem is why the running sandbox can't get the setup, or "".
func setupProblem(ws *v1alpha1.Workspace) string {
	c := meta.FindStatusCondition(ws.Status.Conditions, v1alpha1.ConditionSetupFollowed)
	switch {
	case c == nil || c.Status != metav1.ConditionFalse || !ws.Spec.UseSetup || ws.Status.Phase != v1alpha1.PhaseRunning:
		return ""
	case c.Reason == v1alpha1.ReasonRestartNeeded:
		return "restart"
	}
	return "image"
}

// ofSandbox adds to the helper's answer what only the platform knows.
func ofSandbox(ws *v1alpha1.Workspace, s sandboxSetup) sandboxSetup {
	at := meta.FindStatusCondition(ws.Status.Conditions, v1alpha1.ConditionMemoryRestart)
	if at != nil && s.Script != nil && s.Script.State == "interrupted" {
		// The restart that ended it came after its start, give or take a clock.
		if since, err := time.Parse(time.RFC3339, s.Script.Since); err == nil && !at.LastTransitionTime.Time.Before(since.Add(-5*time.Second)) {
			s.Script.State = "killed"
		}
	}
	return s
}

// sandboxSetup serves /workspaces/{name}/setup and what is below it.
func (h *Handler) sandboxSetup(r *http.Request, u *v1alpha1.User, name, rest string) (int, any, error) {
	ws, err := h.mine(r.Context(), u, name)
	if err != nil {
		return 0, nil, err
	}
	switch rest {
	case "run":
		return h.runSetup(r, u, ws, name)
	case "replace":
		return h.replaceFile(r, u, ws, name)
	}
	out := sandboxSetup{Kept: []keptFile{}, Problem: setupProblem(ws)}
	if ws.Status.Phase == v1alpha1.PhaseRunning && out.Problem == "" {
		_, out = h.askHelper(r.Context(), ws, http.MethodGet, "setup", nil)
	}
	return http.StatusOK, ofSandbox(ws, out), nil
}

func conflict(format string, args ...any) apiError {
	return apiError{http.StatusConflict, codeConflict, fmt.Sprintf(format, args...)}
}

const (
	silent    = "%s doesn't answer right now, so nothing was changed. Try again in a moment."
	oldImage  = "The image of %s is too old for this. Ask your administrator to update it."
	stoppedWS = "%s is stopped. It gets your setup when it starts."
)

func noAnswer(name string) apiError {
	return apiError{http.StatusServiceUnavailable, codeUnavailable, fmt.Sprintf(silent, name)}
}

// reachable refuses a request to a sandbox that can't take it.
func reachable(ws *v1alpha1.Workspace, name string) error {
	switch {
	case ws.Spec.PowerState == v1alpha1.PowerOff:
		return conflict(stoppedWS, name)
	case setupProblem(ws) == "restart":
		return conflict("%s gets your setup after a restart.", name)
	case setupProblem(ws) == "image":
		return conflict(oldImage, name)
	case ws.Status.Phase != v1alpha1.PhaseRunning:
		return noAnswer(name)
	}
	return nil
}

// helperRefusal is what another status than 200 and 409 means.
func helperRefusal(status int, name string) error {
	if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
		return conflict(oldImage, name)
	}
	return noAnswer(name)
}

// runSetup asks the sandbox once to run the script. A file saved a moment ago must be there
// first, so it asks again for as long as the sandbox says that it hasn't that version.
func (h *Handler) runSetup(r *http.Request, u *v1alpha1.User, ws *v1alpha1.Workspace, name string) (int, any, error) {
	var req struct {
		Version string `json:"version"`
	}
	if err := decodeSecret(r, &req); err != nil {
		return 0, nil, err
	}
	if !ws.Spec.UseSetup {
		return 0, nil, conflict("Use my setup is off in %s.", name)
	}
	if err := reachable(ws, name); err != nil {
		return 0, nil, err
	}
	s, _, err := h.ownSetup(r.Context(), u)
	if err != nil {
		return 0, nil, err
	}
	if _, version := setup.Render(s.Spec); version != req.Version {
		return 0, nil, conflict("Your setup was changed in another window. Reload the page.")
	}
	for deadline := time.Now().Add(h.runWait); ; {
		status, said := h.askHelper(r.Context(), ws, http.MethodPost, "setup/run", req)
		switch {
		case status == http.StatusOK:
			return http.StatusOK, ofSandbox(ws, said), nil
		case status != http.StatusConflict:
			return 0, nil, helperRefusal(status, name)
		case time.Now().After(deadline):
			return 0, nil, conflict("%s doesn't have your latest change yet, so the script wasn't run. Try again in a moment.", name)
		}
		select {
		case <-r.Context().Done():
			return 0, nil, r.Context().Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// replaceFile asks the sandbox once to put the user's file in place of its own.
func (h *Handler) replaceFile(r *http.Request, u *v1alpha1.User, ws *v1alpha1.Workspace, name string) (int, any, error) {
	var req struct {
		Path string `json:"path"`
		Seen string `json:"seen"`
	}
	if err := decodeSecret(r, &req); err != nil {
		return 0, nil, err
	}
	path, err := setup.Path("path", req.Path)
	if err != nil || !hexWord.MatchString(req.Seen) {
		return 0, nil, errNoFile
	}
	req.Path = path
	if err := reachable(ws, name); err != nil {
		return 0, nil, err
	}
	s, _, err := h.ownSetup(r.Context(), u)
	if err != nil {
		return 0, nil, err
	}
	if _, ok := s.Spec.Files[path]; !ok {
		status, said := h.askHelper(r.Context(), ws, http.MethodGet, "setup", nil)
		if !said.Answered {
			return 0, nil, helperRefusal(status, name)
		}
		if !slices.ContainsFunc(said.Kept, func(k keptFile) bool { return k.Path == path }) {
			return 0, nil, errNoFile
		}
	}
	status, said := h.askHelper(r.Context(), ws, http.MethodPost, "setup/replace", req)
	switch status {
	case http.StatusOK:
		return http.StatusOK, ofSandbox(ws, said), nil
	case http.StatusConflict:
		return 0, nil, conflict("It changed again in %s, so nothing was done. Look again.", name)
	}
	return 0, nil, helperRefusal(status, name)
}
