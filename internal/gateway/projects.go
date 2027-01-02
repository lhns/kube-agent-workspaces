// SPDX-License-Identifier: Apache-2.0

package gateway

// Projects asked for in a sandbox (ADR 0041, docs/research/projects-api.md). They are kept in the
// Workspace, and the sandbox makes them. What it says about them is untrusted: bounded, only known
// words count, and the rest of an answer comes from what was asked for.

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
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
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
	"github.com/lhns/kube-agent-workspaces/internal/render"
)

const (
	maxProjects      = 20 // as in the CRD
	maxProjectName   = 100
	projectsTimeout  = 5 * time.Second
	projectsMaxBytes = 64 << 10
	maxFailureText   = 300

	stateWaiting = "waiting"
	stateWorking = "working"
	stateDone    = "done"
	stateFailed  = "failed"
)

// Helm never updates CRDs. With old ones the cluster would drop a project without a word, unless
// told to refuse what it doesn't know.
const strictFields = client.FieldValidation(metav1.FieldValidationStrict)

var errOldDefinitions = apiError{http.StatusServiceUnavailable, codeUnavailable, "Projects can't be set up yet: the administrator has to update the platform's CRDs."}

// fromOldCRD reports whether that is why the cluster refused a write. It answers a creation and a
// change with different codes, but with the same text.
func fromOldCRD(err error) bool {
	return err != nil && strings.Contains(err.Error(), `unknown field "spec.projects"`)
}

// fromOldSetupCRD is fromOldCRD for the switch of the setup.
func fromOldSetupCRD(err error) bool {
	return err != nil && strings.Contains(err.Error(), `unknown field "spec.useSetup"`)
}

// newProject is what a user asks for.
type newProject struct {
	Kind   v1alpha1.ProjectKind `json:"kind"`
	Name   string               `json:"name"`
	URL    string               `json:"url"`
	Branch string               `json:"branch"`
}

type addProjectRequest struct {
	newProject
	GitServers  *[]string            `json:"gitServers"`
	GitAccounts *[]string            `json:"gitAccounts"`
	PowerState  *v1alpha1.PowerState `json:"powerState"`
}

type retryProjectRequest struct {
	Kind        v1alpha1.ProjectKind `json:"kind"`
	GitServers  *[]string            `json:"gitServers"`
	GitAccounts *[]string            `json:"gitAccounts"`
}

// AskedProject is a project that was asked for, and Project the same with its state: the wire
// format of docs/research/projects-api.md.
type AskedProject struct {
	ID        string               `json:"id"`
	Kind      v1alpha1.ProjectKind `json:"kind"`
	Name      string               `json:"name"`
	Folder    string               `json:"folder"`
	Path      string               `json:"path"`
	URL       string               `json:"url,omitempty"`
	Branch    string               `json:"branch,omitempty"`
	CreatedAt time.Time            `json:"createdAt"`
}

type Project struct {
	AskedProject
	State string `json:"state"`
	// NoBranch: it is there, but the branch wasn't.
	NoBranch bool            `json:"noBranch,omitempty"`
	Failure  *ProjectFailure `json:"failure,omitempty"`
}

type ProjectFailure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// Text comes from the sandbox.
	Text string `json:"text,omitempty"`
}

type projectList struct {
	Projects []Project `json:"projects"`
	Answered bool      `json:"answered"`
	Problem  string    `json:"problem,omitempty"`
}

func asked(projects []v1alpha1.Project) []AskedProject {
	out := []AskedProject{}
	for _, p := range projects {
		out = append(out, askedProject(p))
	}
	return out
}

func askedProject(p v1alpha1.Project) AskedProject {
	return AskedProject{
		ID: p.ID, Kind: p.Kind, Name: p.Name, Folder: p.Folder, Path: "/workspace/" + p.Folder,
		URL: p.URL, Branch: p.Branch, CreatedAt: p.CreatedAt.UTC(),
	}
}

var (
	// No "@" before the path: a token in an address would be kept and logged.
	projectURL = regexp.MustCompile(`^https://[^\s/?#@\\]+/[^\s?#\\]*[^\s?#/\\][^\s?#\\]*$`)
	// The folder a repository is cloned into.
	repositoryFolder = regexp.MustCompile(`^[A-Za-z0-9._+-]{1,100}$`)
	onlyDots         = regexp.MustCompile(`^\.{0,2}$`)
	notSlug          = regexp.MustCompile(`[^a-z0-9]+`)
	slugStart        = regexp.MustCompile(`^[^a-z]+`)
)

func wrong(field, message string) error { return fieldError{invalid(message), field} }

// repositoryName is the end of a repository's address, as Paseo names its folder.
func repositoryName(address string) string {
	path := strings.TrimRight(address, "/")
	return strings.TrimSuffix(path[strings.LastIndex(path, "/")+1:], ".git")
}

// slug is a name as a folder can have it; "" if nothing is left of it.
func slug(name string) string {
	s := slugStart.ReplaceAllString(notSlug.ReplaceAllString(strings.ToLower(name), "-"), "")
	return strings.TrimRight(s[:min(len(s), 25)], "-")
}

// checkProject trims p and refuses what can't be made, in the words of plugin/shared/projects.ts.
func checkProject(p *newProject) error {
	p.Name, p.URL, p.Branch = strings.TrimSpace(p.Name), strings.TrimSpace(p.URL), strings.TrimSpace(p.Branch)
	switch p.Kind {
	case v1alpha1.ProjectClone:
		folder := repositoryName(p.URL)
		if len(p.URL) > 2048 || !projectURL.MatchString(p.URL) || !repositoryFolder.MatchString(folder) || onlyDots.MatchString(folder) {
			return wrong("url", "Use the address you clone from, starting with https://")
		}
		if _, err := url.Parse(p.URL); err != nil {
			return wrong("url", "Use the address you clone from, starting with https://")
		}
		if strings.HasPrefix(p.Branch, "-") || len(p.Branch) > 255 || strings.ContainsFunc(p.Branch, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
			return wrong("branch", "This isn't a branch name.")
		}
	case v1alpha1.ProjectFolder, v1alpha1.ProjectExisting:
		if p.URL != "" || p.Branch != "" {
			return invalid("only a clone has a url and a branch")
		}
	default:
		return invalid("kind is folder, clone or existing")
	}
	switch {
	case p.Name == "" && p.Kind != v1alpha1.ProjectClone:
		return wrong("name", "Give the project a name.")
	case utf8.RuneCountInString(p.Name) > maxProjectName:
		return wrong("name", "Use a name of at most 100 characters.")
	case strings.ContainsFunc(p.Name, unicode.IsControl):
		return wrong("name", "Use a name without line breaks or other control characters.")
	case p.Kind == v1alpha1.ProjectExisting && (strings.ContainsAny(p.Name, `/\`) || strings.HasPrefix(p.Name, ".")):
		return wrong("name", `Use a name without / or \ that doesn't start with a dot.`)
	}
	return nil
}

// place decides what the project is called and its folder. held are the sandbox's projects that
// aren't done, and folders whatever else is taken there.
func place(sandbox string, p newProject, held []v1alpha1.Project, folders ...string) (v1alpha1.Project, error) {
	name := cmp.Or(p.Name, repositoryName(p.URL))
	taken := func(folder string) bool {
		// A folder that is there is what "existing" wants.
		return p.Kind != v1alpha1.ProjectExisting && slices.Contains(folders, folder) || slices.ContainsFunc(held, func(h v1alpha1.Project) bool { return h.Folder == folder })
	}
	refuse := func(name, help string) error {
		return fieldError{apiError{http.StatusConflict, codeConflict, fmt.Sprintf("%s already has a project named %s. %s", sandbox, name, help)}, "name"}
	}
	if slices.ContainsFunc(held, func(h v1alpha1.Project) bool { return h.Name == name }) {
		if p.Kind == v1alpha1.ProjectClone {
			return v1alpha1.Project{}, refuse(name, "Choose another sandbox.")
		}
		return v1alpha1.Project{}, refuse(name, "Choose another name or another sandbox.")
	}
	folder := name
	switch p.Kind {
	case v1alpha1.ProjectClone:
		folder = repositoryName(p.URL)
	case v1alpha1.ProjectFolder:
		wanted := cmp.Or(slug(name), "project")
		folder = wanted
		for n := 2; taken(folder); n++ {
			folder = fmt.Sprintf("%s-%d", wanted, n)
		}
	}
	if taken(folder) {
		return v1alpha1.Project{}, refuse(folder, "Choose another sandbox.")
	}
	id := make([]byte, 6)
	_, _ = rand.Read(id) // never fails
	return v1alpha1.Project{
		ID: "p" + hex.EncodeToString(id), Kind: p.Kind, Name: name, Folder: folder, URL: p.URL, Branch: p.Branch,
		Attempt: 1, CreatedAt: metav1.NewTime(time.Now().Truncate(time.Second)),
	}, nil
}

// opened are the servers with the one of address, unless profile or grants reach that: whoever
// asks for a copy has typed its address.
func (h *Handler) opened(p config.Profile, grants []config.Grant, address string, servers []string) ([]string, error) {
	u, err := url.Parse(address)
	if err != nil || address == "" {
		return servers, nil
	}
	server := strings.ToLower(u.Host)
	if config.AllowsRepository(p, grants, server) {
		return servers, nil
	}
	name, err := h.o.Config.GitServerName(server)
	if err != nil {
		return nil, wrong("url", err.Error())
	}
	if slices.Contains(servers, name) {
		return servers, nil
	}
	return append(slices.Clone(servers), name), nil
}

// repositoryDir is the folder of the repository a sandbox was created with.
func repositoryDir(ws *v1alpha1.Workspace) []string {
	if ws.Spec.Repository != nil {
		if _, dir, err := names.Repository(ws.Spec.Repository.URL); err == nil {
			return []string{dir}
		}
	}
	return nil
}

// projects serves /workspaces/{name}/projects and what is below it.
func (h *Handler) projects(r *http.Request, u *v1alpha1.User, name, rest string) (int, any, error) {
	ws, err := h.mine(r.Context(), u, name)
	if err != nil {
		return 0, nil, err
	}
	id, _, _ := strings.Cut(rest, "/")
	switch {
	case r.Method == http.MethodGet:
		return http.StatusOK, h.projectList(r.Context(), ws), nil
	case r.Method == http.MethodDelete:
		return h.forgetProject(r, u, name, id)
	case id == "":
		return h.addProject(r, u, ws, name)
	}
	return h.retryProject(r, u, ws, name, id)
}

// projectMethods are the methods of a path below /workspaces/{name}/projects, or nil.
func projectMethods(rest string) []string {
	id, retry, more := strings.Cut(rest, "/")
	switch {
	case rest == "":
		return []string{http.MethodGet, http.MethodPost}
	case id != "" && !more:
		return []string{http.MethodDelete}
	case id != "" && retry == "retry":
		return []string{http.MethodPost}
	}
	return nil
}

func (h *Handler) addProject(r *http.Request, u *v1alpha1.User, ws *v1alpha1.Workspace, name string) (int, any, error) {
	var req addProjectRequest
	// An address may hold a token by mistake: errors must not quote it.
	if err := decodeSecret(r, &req); err != nil {
		return 0, nil, err
	}
	if err := checkProject(&req.newProject); err != nil {
		return 0, nil, err
	}
	if req.PowerState != nil && *req.PowerState != v1alpha1.PowerOn {
		return 0, nil, invalid("powerState can only be On here")
	}
	// Before the lock: a sandbox may take its time.
	said, _ := h.askSandbox(r.Context(), ws)
	var added v1alpha1.Project
	err := h.changeProjects(r, u, name, func(ws *v1alpha1.Workspace) ([]v1alpha1.Project, patchRequest, error) {
		held := slices.DeleteFunc(slices.Clone(ws.Spec.Projects), func(p v1alpha1.Project) bool { return said.of(p).State == stateDone })
		var err error
		if added, err = place(name, req.newProject, held, repositoryDir(ws)...); err != nil {
			return nil, patchRequest{}, err
		}
		if len(held) >= maxProjects {
			return nil, patchRequest{}, apiError{http.StatusConflict, codeConflict, fmt.Sprintf("%s already has %d projects waiting: take one off the list first.", name, maxProjects)}
		}
		change, err := h.access(ws, added.URL, req.GitServers, req.GitAccounts)
		change.PowerState = req.PowerState
		return append(held, added), change, err
	})
	if err != nil {
		return 0, nil, err
	}
	return http.StatusCreated, Project{AskedProject: askedProject(added), State: stateWaiting}, nil
}

func (h *Handler) retryProject(r *http.Request, u *v1alpha1.User, ws *v1alpha1.Workspace, name, id string) (int, any, error) {
	var req retryProjectRequest
	if err := decodeSecret(r, &req); err != nil {
		return 0, nil, err
	}
	if req.Kind != "" && req.Kind != v1alpha1.ProjectExisting {
		return 0, nil, invalid("kind can only be existing here")
	}
	said, answered := h.askSandbox(r.Context(), ws)
	var again v1alpha1.Project
	err := h.changeProjects(r, u, name, func(ws *v1alpha1.Workspace) ([]v1alpha1.Project, patchRequest, error) {
		projects := slices.Clone(ws.Spec.Projects)
		i := slices.IndexFunc(projects, func(p v1alpha1.Project) bool { return p.ID == id })
		if i < 0 {
			return nil, patchRequest{}, errNoProject
		}
		if answered && said.of(projects[i]).State != stateFailed {
			return nil, patchRequest{}, apiError{http.StatusConflict, codeConflict, "This project hasn't failed."}
		}
		p := &projects[i]
		p.Attempt++
		p.Kind = cmp.Or(req.Kind, p.Kind)
		again = *p
		address := p.URL
		if p.Kind != v1alpha1.ProjectClone {
			address = ""
		}
		change, err := h.access(ws, address, req.GitServers, req.GitAccounts)
		return projects, change, err
	})
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, Project{AskedProject: askedProject(again), State: stateWaiting}, nil
}

var errNoProject = apiError{http.StatusNotFound, codeNotFound, "there is no such project"}

func (h *Handler) forgetProject(r *http.Request, u *v1alpha1.User, name, id string) (int, any, error) {
	err := h.changeProjects(r, u, name, func(ws *v1alpha1.Workspace) ([]v1alpha1.Project, patchRequest, error) {
		left := slices.DeleteFunc(slices.Clone(ws.Spec.Projects), func(p v1alpha1.Project) bool { return p.ID == id })
		if len(left) == len(ws.Spec.Projects) {
			return nil, patchRequest{}, errNoProject
		}
		return left, patchRequest{}, nil
	})
	return http.StatusOK, map[string]any{}, err
}

// access is the change of what the sandbox may reach that goes with a project from address.
func (h *Handler) access(ws *v1alpha1.Workspace, address string, servers, accounts *[]string) (patchRequest, error) {
	wanted := ws.Spec.GitServers
	if servers != nil {
		wanted = *servers
	}
	p, grants, _ := h.o.Config.Resolve(ws.Spec.Profile, ws.Spec.Grants)
	wanted, err := h.opened(p, grants, address, wanted)
	change := patchRequest{GitAccounts: accounts}
	if servers != nil || len(wanted) != len(ws.Spec.GitServers) {
		change.GitServers = &wanted
	}
	return change, err
}

// changeProjects writes a new list of projects and what goes with it, in one step. Two tabs at
// once don't lose each other's: the write holds only for the list that was read.
func (h *Handler) changeProjects(r *http.Request, u *v1alpha1.User, name string,
	change func(*v1alpha1.Workspace) ([]v1alpha1.Project, patchRequest, error)) error {
	defer h.lock(u.Spec.Name)()
	var err error
	for range 3 {
		var ws *v1alpha1.Workspace
		if ws, err = h.mine(r.Context(), u, name); err != nil {
			return err
		}
		projects, with, err2 := change(ws)
		if err2 != nil {
			return err2
		}
		spec, err2 := h.changes(r, u, ws, with)
		if err2 != nil {
			return err2
		}
		// Only of the ones tried anew: the others don't wait for the proxy because of this.
		if differs(spec["gitServers"], ws.Spec.GitServers) || differs(spec["gitAccounts"], ws.Spec.GitAccounts) {
			markChanged(projects, ws.Spec.Projects)
		}
		spec["projects"] = append([]v1alpha1.Project{}, projects...)
		if err = h.write(r.Context(), ws, spec, ws.ResourceVersion); !apierrors.IsConflict(err) {
			return err
		}
	}
	return err
}

// differs reports whether a list that is to be written is another one than what is there.
func differs(written any, have []string) bool {
	list, ok := written.([]string)
	if !ok {
		return false
	}
	return !slices.Equal(slices.Sorted(slices.Values(list)), slices.Sorted(slices.Values(have)))
}

func markChanged(projects, before []v1alpha1.Project) {
	for i, p := range projects {
		if !slices.ContainsFunc(before, func(b v1alpha1.Project) bool { return b.ID == p.ID && b.Attempt == p.Attempt }) {
			projects[i].AccessChanged = true
		}
	}
}

// projectReport is what a sandbox says about its projects.
type projectReport struct {
	Projects []projectSaid `json:"projects"`
}

type projectSaid struct {
	ID       string `json:"id"`
	Attempt  int32  `json:"attempt"`
	State    string `json:"state"`
	Code     string `json:"code"`
	Text     string `json:"text"`
	NoBranch bool   `json:"noBranch"`
}

// of is what the report says about this attempt of the project: nothing is waiting.
func (r projectReport) of(p v1alpha1.Project) projectSaid {
	for _, s := range r.Projects {
		if s.ID != p.ID || s.Attempt != p.Attempt {
			continue
		}
		switch s.State {
		case stateWorking, stateDone, stateFailed:
			return s
		}
	}
	return projectSaid{State: stateWaiting}
}

func newProjectsClient() *http.Client {
	return &http.Client{
		Timeout: projectsTimeout,
		// In-cluster targets: never through a proxy from the environment, and nothing unpacked.
		Transport: &http.Transport{
			DialContext:            (&net.Dialer{Timeout: projectsTimeout}).DialContext,
			MaxResponseHeaderBytes: 8 << 10,
			DisableCompression:     true,
			IdleConnTimeout:        30 * time.Second,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// askSandbox returns what the sandbox says about its projects, and whether it did.
func (h *Handler) askSandbox(ctx context.Context, ws *v1alpha1.Workspace) (projectReport, bool) {
	var out projectReport
	if len(ws.Spec.Projects) == 0 || ws.Status.Phase != v1alpha1.PhaseRunning || projectProblem(ws) != "" {
		return out, false
	}
	target := &url.URL{Scheme: "http", Host: fmt.Sprintf("%s.%s.svc:%d", ws.Name, ws.Namespace, render.ProjectsPort)}
	if h.o.Projects != nil {
		target = h.o.Projects(ws)
	}
	err := func() error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
		if err != nil {
			return err
		}
		res, err := h.projectsClient.Do(req)
		if err != nil {
			return err
		}
		defer func() { _ = res.Body.Close() }()
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("status %d", res.StatusCode)
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, projectsMaxBytes))
		if err != nil {
			return err
		}
		return json.Unmarshal(b, &out)
	}()
	if err != nil {
		slog.Debug("projects of a sandbox", "sandbox", ws.Name, "error", err)
		return projectReport{}, false
	}
	return out, true
}

// projectProblem is why waiting for the projects doesn't help, or "".
func projectProblem(ws *v1alpha1.Workspace) string {
	c := meta.FindStatusCondition(ws.Status.Conditions, v1alpha1.ConditionProjectsFollowed)
	switch {
	case c == nil || c.Status != metav1.ConditionFalse || len(ws.Spec.Projects) == 0:
		return ""
	case c.Reason == v1alpha1.ReasonRestartNeeded:
		return "restart"
	}
	return "image"
}

func (h *Handler) projectList(ctx context.Context, ws *v1alpha1.Workspace) projectList {
	said, answered := h.askSandbox(ctx, ws)
	out := projectList{Projects: []Project{}, Answered: answered, Problem: projectProblem(ws)}
	for _, p := range ws.Spec.Projects {
		s := said.of(p)
		v := Project{AskedProject: askedProject(p), State: s.State, NoBranch: s.State == stateDone && s.NoBranch}
		if s.State == stateFailed {
			v.Failure = h.failure(ctx, ws, p, s)
		}
		out.Projects = append(out.Projects, v)
	}
	return out
}

// failure says in our words why a project failed. The host is that of the address that was typed,
// never one the sandbox names.
func (h *Handler) failure(ctx context.Context, ws *v1alpha1.Workspace, p v1alpha1.Project, s projectSaid) *ProjectFailure {
	sandbox, host := names.Plain(ws.Name, ws.Spec.Owner), "the server"
	if u, err := url.Parse(p.URL); err == nil && u.Host != "" {
		host = strings.ToLower(u.Host)
	}
	code := s.Code
	// Open already: the refusal came from the server itself, which wants a login.
	if code == "blocked" && h.reaches(ctx, ws, host) {
		code = "signin"
	}
	switch code {
	case "signin":
		return &ProjectFailure{Code: code, Message: fmt.Sprintf("The code couldn't be copied. If the repository is private, %s needs an account on %s.", sandbox, host)}
	case "blocked":
		return &ProjectFailure{Code: code, Message: fmt.Sprintf("%s may not connect to %s yet.", sandbox, host)}
	case "unreachable":
		return &ProjectFailure{Code: code, Message: host + " can't be reached."}
	case "notfound":
		return &ProjectFailure{Code: code, Message: "There is no repository at this address, or your account may not see it."}
	case "exists":
		return &ProjectFailure{Code: code, Message: fmt.Sprintf("%s already has a folder named %s, maybe from a project you removed.", sandbox, p.Folder)}
	case "timeout":
		return &ProjectFailure{Code: code, Message: "Copying took longer than 5 minutes and was stopped."}
	}
	return &ProjectFailure{Code: "other", Message: "The project couldn't be created.", Text: plainText(s.Text)}
}

// reaches reports whether the sandbox may connect to a server.
func (h *Handler) reaches(ctx context.Context, ws *v1alpha1.Workspace, server string) bool {
	p, grants, _ := h.o.Config.Resolve(ws.Spec.Profile, ws.Spec.Grants)
	if slices.Contains(ws.Spec.GitServers, server) || config.AllowsRepository(p, grants, server) {
		return true
	}
	for _, id := range ws.Spec.GitAccounts {
		acc := &v1alpha1.Account{}
		if h.o.Client.Get(ctx, client.ObjectKey{Namespace: ws.Namespace, Name: id}, acc) == nil && strings.TrimPrefix(acc.Spec.Server, "https://") == server {
			return true
		}
	}
	return false
}

// plainText is a sandbox's text cut down to one short line without anything that isn't shown,
// such as the marks that turn the direction of writing.
func plainText(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)), " ")
	if r := []rune(s); len(r) > maxFailureText {
		s = string(r[:maxFailureText])
	}
	return s
}
