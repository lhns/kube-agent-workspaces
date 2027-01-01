// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
	"github.com/lhns/kube-agent-workspaces/internal/setup"
)

const (
	codeInvalid     = "invalid"
	codeNotFound    = "not_found"
	codeConflict    = "conflict"
	codeForbidden   = "forbidden"
	codeUnavailable = "unavailable"

	maxBody        = 16 << 10
	defaultProfile = "default" // as in the CRD
)

type apiError struct {
	status        int
	code, message string
}

func (e apiError) Error() string { return e.message }

// fieldError is an apiError about one field of the request.
type fieldError struct {
	apiError
	field string
}

func invalid(message string) apiError {
	return apiError{http.StatusBadRequest, codeInvalid, message}
}

var errNotFound = apiError{http.StatusNotFound, codeNotFound, "there is no such sandbox"}

func writeJSON(w http.ResponseWriter, status int, v any) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // the client went away
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

// Repository, Workspace and the request bodies are the wire format of docs/user-api.md.
type Repository struct {
	URL string `json:"url"`
	Ref string `json:"ref,omitempty"`
}

type Workspace struct {
	Name       string      `json:"name"`
	Repository *Repository `json:"repository"`
	Profile    string      `json:"profile"`
	Storage    string      `json:"storage"`
	Grants     []string    `json:"grants"`
	// GitServers are the hosts opened for reading with git (ADR 0035).
	GitServers []string `json:"gitServers"`
	// GitAccounts are the Git accounts the sandbox uses, one per server.
	GitAccounts []string            `json:"gitAccounts"`
	PowerState  v1alpha1.PowerState `json:"powerState"`
	Phase       v1alpha1.Phase      `json:"phase"`
	Message     string              `json:"message"`
	ServerID    string              `json:"serverID"`
	CreatedAt   time.Time           `json:"createdAt"`
	// Projects are those asked for and not taken off the list yet, without their state.
	Projects []AskedProject `json:"projects"`
	// RepositoryMissing: the last start could not clone the repository.
	RepositoryMissing bool `json:"repositoryMissing,omitempty"`
	// UseSetup: the owner's setup is in the home (ADR 0046).
	UseSetup bool `json:"useSetup"`
	// Setup is "restart" or "image" where the running sandbox is to have it and can't.
	Setup string `json:"setup,omitempty"`
	// RestartNeeded: the running sandbox gets the owner's accounts at its next start.
	RestartNeeded bool `json:"restartNeeded,omitempty"`
	// SecondUI is "restart" where the running sandbox gets the second interface at its next start.
	SecondUI string `json:"secondUI,omitempty"`
	// WaitsForRoom: a quota or the cluster has no room for it yet; the message says which.
	WaitsForRoom bool `json:"waitsForRoom,omitempty"`
	// Cost is shown, never taken: budgets are the administrator's, so requests have no field for one.
	Cost *v1alpha1.Cost `json:"cost,omitempty"`
}

type me struct {
	Name string `json:"name"`
	CSRF string `json:"csrf"`
	// Cost is the user's this month.
	Cost *v1alpha1.Cost `json:"cost,omitempty"`
}

type createRequest struct {
	Name        string      `json:"name"`
	Repository  *Repository `json:"repository"`
	Profile     string      `json:"profile"`
	Storage     string      `json:"storage"`
	Grants      []string    `json:"grants"`
	GitServers  []string    `json:"gitServers"`
	GitAccounts []string    `json:"gitAccounts"`
	// Project is made as soon as the sandbox runs.
	Project *newProject `json:"project"`
	// UseSetup left out is on, and what the disk last had with restore.
	UseSetup *bool `json:"useSetup"`
	// Restore takes over the user's kept disk of this name, with its repository and size.
	Restore bool `json:"restore"`
}

type patchRequest struct {
	PowerState  *v1alpha1.PowerState `json:"powerState"`
	Storage     *string              `json:"storage"`
	Grants      *[]string            `json:"grants"`
	GitServers  *[]string            `json:"gitServers"`
	GitAccounts *[]string            `json:"gitAccounts"`
	UseSetup    *bool                `json:"useSetup"`
}

func waitsForRoomReason(conditions []metav1.Condition) bool {
	c := meta.FindStatusCondition(conditions, v1alpha1.ConditionReady)
	// As internal/controller sets it.
	return c != nil && c.Reason == "NoRoom"
}

func (h *Handler) view(ws *v1alpha1.Workspace) Workspace {
	v := Workspace{
		Name: names.Plain(ws.Name, ws.Spec.Owner), Profile: ws.Spec.Profile, Storage: ws.Spec.Storage, Grants: ws.Spec.Grants,
		GitServers: ws.Spec.GitServers, GitAccounts: ws.Spec.GitAccounts,
		PowerState: ws.Spec.PowerState, Phase: ws.Status.Phase, Message: ws.Status.Message,
		// The controller's reason: there is no room for it yet.
		WaitsForRoom: waitsForRoomReason(ws.Status.Conditions),
		Projects:     asked(ws.Spec.Projects),
		UseSetup:     ws.Spec.UseSetup,
		Setup:        setupProblem(ws),
		// Not from the status, which is still empty in the answer to a creation.
		ServerID: names.ServerID(string(ws.UID)), CreatedAt: ws.CreationTimestamp.UTC(), Cost: ws.Status.Cost,
	}
	if r := ws.Spec.Repository; r != nil {
		v.Repository = &Repository{URL: r.URL, Ref: r.Ref}
		v.RepositoryMissing = meta.IsStatusConditionFalse(ws.Status.Conditions, v1alpha1.ConditionRepositoryCloned)
	}
	v.RestartNeeded = meta.IsStatusConditionFalse(ws.Status.Conditions, v1alpha1.ConditionAccountsApplied)
	if ws.Status.Phase == v1alpha1.PhaseRunning && meta.IsStatusConditionFalse(ws.Status.Conditions, v1alpha1.ConditionSecondUI) {
		v.SecondUI = "restart"
	}
	if v.Storage == "" {
		v.Storage = h.o.Config.Profiles[ws.Spec.Profile].Storage
	}
	if v.Grants == nil {
		v.Grants = []string{}
	}
	if v.GitServers == nil {
		v.GitServers = []string{}
	}
	if v.GitAccounts == nil {
		v.GitAccounts = []string{}
	}
	// Not yet seen by the controller.
	if v.Phase == "" {
		v.Phase = v1alpha1.PhaseStarting
		if v.PowerState == v1alpha1.PowerOff {
			v.Phase = v1alpha1.PhaseOff
		}
	}
	return v
}

// api serves one request below apiPrefix. No request names an owner: it is always user.
func (h *Handler) api(w http.ResponseWriter, r *http.Request, u *v1alpha1.User, path string) {
	user := u.Spec.Name
	collection, name, sub := strings.Cut(path, "/")
	sub = sub && name != "" && !strings.Contains(name, "/")
	var methods []string
	accountPath, isAccounts := strings.CutPrefix(path+"/", "accounts/")
	accountPath = strings.TrimSuffix(accountPath, "/")
	sandbox, projectPath, isProjects := projectsPath(path)
	setupSandbox, setupRest, isSetup := setupPath(path)
	switch {
	case isSetup && sandboxSetupMethods(setupRest) != nil:
		methods = sandboxSetupMethods(setupRest)
	case setupMethods(path) != nil:
		methods = setupMethods(path)
	case isProjects && projectMethods(projectPath) != nil:
		methods = projectMethods(projectPath)
	// Without this "accounts/" would read as "accounts".
	case isAccounts && !strings.HasSuffix(path, "/") && accountMethods(accountPath) != nil:
		methods = accountMethods(accountPath)
	case path == "git/check":
		methods = []string{http.MethodPost}
	case path == "me", path == "options", path == "disks":
		methods = []string{http.MethodGet}
	case path == "workspaces":
		methods = []string{http.MethodGet, http.MethodPost}
	case sub && collection == "disks":
		methods = []string{http.MethodDelete}
	case sub && collection == "workspaces":
		methods = []string{http.MethodGet, http.MethodPatch, http.MethodDelete}
	default:
		writeError(w, http.StatusNotFound, codeNotFound, "there is nothing here")
		return
	}
	if !slices.Contains(methods, r.Method) {
		w.Header().Set("Allow", strings.Join(methods, ", "))
		writeError(w, http.StatusMethodNotAllowed, codeInvalid, "method not allowed")
		return
	}
	if r.Method != http.MethodGet && !checkCSRF(r) {
		writeError(w, http.StatusForbidden, codeForbidden, "the request could not be verified: reload the page")
		return
	}
	limit := int64(maxBody)
	if r.Method == http.MethodPut && setupMethods(path) != nil {
		limit = maxSetupBody
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)

	var status int
	var body any
	var err error
	switch {
	case path == "me":
		token := csrfToken(r)
		http.SetCookie(w, &http.Cookie{
			Name: csrfCookie, Value: token, Path: "/" + reserved + "/",
			HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
		})
		status, body = http.StatusOK, me{Name: user, CSRF: token, Cost: u.Status.Cost}
	case isAccounts:
		status, body, err = h.accounts(r, u, accountPath)
	case path == "git/check":
		status, body, err = h.checkGit(r, u)
	case setupMethods(path) != nil:
		status, body, err = h.setup(r, u, path)
	case isSetup:
		status, body, err = h.sandboxSetup(r, u, setupSandbox, setupRest)
	case isProjects:
		status, body, err = h.projects(r, u, sandbox, projectPath)
	case path == "options":
		status, body = http.StatusOK, h.options(h.groups(r))
	case path == "workspaces" && r.Method == http.MethodGet:
		status, body, err = h.list(r, user)
	case path == "workspaces":
		status, body, err = h.create(r, u)
	case path == "disks":
		status, body = http.StatusOK, disks(u)
	case collection == "disks":
		status, body, err = h.deleteDisk(r, u, name)
	default:
		status, body, err = h.workspace(r, u, name)
	}
	var ae apiError
	var fe fieldError
	var sp setup.Problem
	// One about a setup, as every other about a field.
	if errors.As(err, &sp) {
		if err = invalid(sp.Message); sp.Field != "" {
			err = fieldError{invalid(sp.Message), sp.Field}
		}
	}
	switch {
	case errors.As(err, &fe):
		writeJSON(w, fe.status, map[string]any{"error": map[string]string{"code": fe.code, "message": fe.message, "field": fe.field}})
	case errors.As(err, &ae):
		writeError(w, ae.status, ae.code, ae.message)
	case apierrors.IsInvalid(err):
		// The cluster speaks of the object.
		writeError(w, http.StatusBadRequest, codeInvalid, strings.ReplaceAll(err.Error(), names.Suffix(user), ""))
	case apierrors.IsForbidden(err):
		slog.Warn("refused by the cluster", "error", err)
		writeError(w, http.StatusForbidden, codeForbidden, "the cluster refused this, for example because of a quota")
	case err != nil:
		slog.Error("api", "error", err)
		writeError(w, http.StatusServiceUnavailable, codeUnavailable, "try again in a moment")
	default:
		writeJSON(w, status, body)
	}
}

// projectsPath splits workspaces/{name}/projects[/…].
func projectsPath(path string) (sandbox, rest string, ok bool) {
	path, ok = strings.CutPrefix(path, "workspaces/")
	sandbox, below, _ := strings.Cut(path, "/")
	collection, rest, more := strings.Cut(below, "/")
	return sandbox, rest, ok && sandbox != "" && collection == "projects" && more == (rest != "")
}

// options are what a member of the groups may use.
func (h *Handler) options(groups []string) any {
	type profile struct {
		Name    string `json:"name"`
		Storage string `json:"storage"`
	}
	type grant struct {
		Name  string   `json:"name"`
		Hosts []string `json:"hosts"`
	}
	profiles, grants := []profile{}, []grant{}
	for _, name := range slices.Sorted(maps.Keys(h.o.Config.Profiles)) {
		if p := h.o.Config.Profiles[name]; config.Admits(p.Groups, groups) {
			profiles = append(profiles, profile{name, p.Storage})
		}
	}
	for _, g := range h.o.Config.Grants {
		if config.Admits(g.Groups, groups) {
			grants = append(grants, grant{g.Name, g.Hosts})
		}
	}
	out := map[string]any{"profiles": profiles, "grants": grants, "maxNameLength": names.MaxName(h.o.Namespace)}
	// Absent: disks are kept for ever.
	if days := h.o.Config.KeptDisks.Days; days > 0 {
		out["keptDiskDays"] = days
	}
	return out
}

func (h *Handler) list(r *http.Request, user string) (int, any, error) {
	mine, err := h.owned(r.Context(), user)
	if err != nil {
		return 0, nil, err
	}
	out := []Workspace{}
	var shown []*Workspace
	for _, ws := range mine {
		out = append(out, h.view(&ws))
	}
	for i := range out {
		shown = append(shown, &out[i])
	}
	if err := h.presentAccounts(r.Context(), shown...); err != nil {
		return 0, nil, err
	}
	slices.SortFunc(out, func(a, b Workspace) int { return cmp.Compare(a.Name, b.Name) })
	answer := map[string]any{"workspaces": out}
	// Only its web app asks on its host.
	if h.second != nil && h.second.isApp(r) {
		answer["boxes"] = h.second.boxesURL()
		for i := range out {
			if h.o.Config.Profiles[out[i].Profile].SecondUIImage == "" {
				out[i].Message = noSecondUI
			}
		}
	}
	return http.StatusOK, answer, nil
}

// decode reads exactly one JSON object with known fields.
func decode(r *http.Request, v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	err := d.Decode(v)
	if err == nil {
		if _, more := d.Token(); more != io.EOF {
			err = cmp.Or(more, errors.New("data after the object"))
		}
	}
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		return apiError{http.StatusRequestEntityTooLarge, codeInvalid, "the request is too large"}
	case err != nil:
		return invalid("bad request body: " + err.Error())
	}
	return nil
}

func checkStorage(s string) error {
	if q, err := resource.ParseQuantity(s); err != nil || q.Sign() <= 0 {
		return invalid("storage is not a size")
	}
	return nil
}

// restoreFrom fills what a restored workspace takes from its disk.
func restoreFrom(req *createRequest, d v1alpha1.Disk) error {
	if repo := d.Repository; repo != nil {
		if asked := req.Repository; asked != nil && (asked.URL != repo.URL || asked.Ref != "" && asked.Ref != repo.Ref) {
			return invalid("the disk has another repository: leave it out to restore")
		}
		req.Repository = &Repository{URL: repo.URL, Ref: repo.Ref}
	}
	if req.Storage == "" {
		req.Storage = d.Storage
		return nil
	}
	if err := checkStorage(req.Storage); err != nil {
		return err
	}
	if have, err := resource.ParseQuantity(d.Storage); err == nil && have.Cmp(resource.MustParse(req.Storage)) > 0 {
		return invalid("storage cannot be smaller than the disk's " + d.Storage)
	}
	return nil
}

func (h *Handler) create(r *http.Request, u *v1alpha1.User) (int, any, error) {
	user := u.Spec.Name
	var req createRequest
	if err := decode(r, &req); err != nil {
		return 0, nil, err
	}
	// A restore takes over what exists, under a name that a new sandbox might not get.
	if req.Restore {
		if len(validation.IsDNS1123Label(req.Name)) > 0 {
			return 0, nil, errNoDisk
		}
	} else if err := names.CheckName(h.o.Namespace, req.Name); err != nil {
		return 0, nil, invalid(err.Error())
	}
	if req.Project != nil {
		if err := checkProject(req.Project); err != nil {
			return 0, nil, err
		}
	}
	defer h.lock(user)()
	// Past the cache: the kept disks decide what the name means and count for the limits.
	u, err := h.freshUser(r.Context(), u)
	if err != nil {
		return 0, nil, err
	}
	i := diskNamed(user, u.Status.Disks, req.Name)
	// Such a workspace would never start: the disk blocks the name.
	if i >= 0 && !req.Restore {
		return 0, nil, apiError{http.StatusConflict, codeConflict, "you have a deleted sandbox of this name: restore it, delete it for good, or use another name"}
	}
	object := names.Object(req.Name, user)
	var restore types.UID
	useSetup := true
	if req.Restore {
		if i < 0 {
			return 0, nil, h.noDisk(r.Context(), user, req.Name)
		}
		// The volume is named after its sandbox, which therefore gets the old object name.
		object = u.Status.Disks[i].Name
		if err := names.CheckWorkspace(h.o.Namespace, object); err != nil {
			return 0, nil, invalid(err.Error())
		}
		if err := restoreFrom(&req, u.Status.Disks[i]); err != nil {
			return 0, nil, err
		}
		restore = u.Status.Disks[i].UID
		useSetup = u.Status.Disks[i].UseSetup
	}
	profile := cmp.Or(req.Profile, defaultProfile)
	p, grants, err := h.o.Config.Resolve(profile, req.Grants)
	if err != nil {
		return 0, nil, invalid(err.Error())
	}
	groups := h.groups(r)
	if !config.Admits(p.Groups, groups) {
		return 0, nil, forbidden("you may not use the profile %q", profile)
	}
	for _, g := range grants {
		if !config.Admits(g.Groups, groups) {
			return 0, nil, forbidden("you may not use the grant %q", g.Name)
		}
	}
	if req.Storage != "" {
		if err := checkStorage(req.Storage); err != nil {
			return 0, nil, err
		}
	}
	if req.UseSetup != nil {
		useSetup = *req.UseSetup
	}
	// Two objects of one name would hide each other.
	if mine, err := h.find(r.Context(), user, req.Name); err != nil {
		return 0, nil, err
	} else if mine != nil {
		return 0, nil, apiError{http.StatusConflict, codeConflict, "you have a sandbox of this name"}
	}
	ws := &v1alpha1.Workspace{
		ObjectMeta: metav1.ObjectMeta{Name: object, Namespace: h.o.Namespace},
		Spec: v1alpha1.WorkspaceSpec{
			Owner: user, Profile: profile, Storage: req.Storage, Grants: req.Grants, RestoreVolumeUID: restore,
			UseSetup: useSetup,
		},
	}
	servers := req.GitServers
	if repo := req.Repository; repo != nil {
		host, _, err := names.Repository(repo.URL)
		if err != nil {
			return 0, nil, invalid(err.Error())
		}
		// Whoever creates a sandbox with a repository has typed its address.
		if u, err := url.Parse(repo.URL); err == nil && !config.AllowsRepository(p, grants, host) {
			servers = append(slices.Clone(servers), u.Host)
		}
		ws.Spec.Repository = &v1alpha1.Repository{URL: repo.URL, Ref: repo.Ref}
	}
	if req.Project != nil {
		project, err := place(req.Name, *req.Project, nil, repositoryDir(ws)...)
		if err != nil {
			return 0, nil, err
		}
		if servers, err = h.opened(p, grants, project.URL, servers); err != nil {
			return 0, nil, err
		}
		ws.Spec.Projects = []v1alpha1.Project{project}
	}
	if ws.Spec.GitServers, err = h.openServers(p, grants, nil, servers); err != nil {
		return 0, nil, err
	}
	if ws.Spec.GitAccounts, err = h.chosenAccounts(r.Context(), u, grants, req.GitAccounts); err != nil {
		return 0, nil, err
	}
	if err := h.checkNew(r.Context(), u, ws); err != nil {
		return 0, nil, err
	}
	var strict []client.CreateOption
	if req.Project != nil || req.UseSetup != nil {
		strict = append(strict, strictFields)
	}
	err = h.o.Client.Create(r.Context(), ws, strict...)
	// Nobody asked for the setup: an old CRD doesn't keep a sandbox from being made.
	if fromOldSetupCRD(err) && req.UseSetup == nil {
		ws.Spec.UseSetup = false
		err = h.o.Client.Create(r.Context(), ws, strict...)
	}
	if fromOldSetupCRD(err) {
		return 0, nil, errOldSetup
	}
	if apierrors.IsAlreadyExists(err) {
		return 0, nil, apiError{http.StatusConflict, codeConflict, "this name is taken"}
	}
	if fromOldCRD(err) {
		return 0, nil, errOldDefinitions
	}
	if err != nil {
		return 0, nil, err
	}
	return http.StatusCreated, h.view(ws), nil
}

// find returns the user's sandbox that they call name, or nil. Its object is name with their
// suffix or, from before there were suffixes, name itself; either must be theirs.
func (h *Handler) find(ctx context.Context, user, name string) (*v1alpha1.Workspace, error) {
	for _, object := range []string{names.Object(name, user), name} {
		ws := &v1alpha1.Workspace{}
		err := h.o.Client.Get(ctx, client.ObjectKey{Namespace: h.o.Namespace, Name: object}, ws)
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		// The second test: an object name is not a second name of its sandbox.
		if ws.Spec.Owner == user && names.Plain(ws.Name, user) == name {
			return ws, nil
		}
	}
	return nil, nil
}

// mine is find for a name from a request. Anybody else's sandbox is a missing one, whatever the
// request says, so this comes before looking at the body.
func (h *Handler) mine(ctx context.Context, u *v1alpha1.User, name string) (*v1alpha1.Workspace, error) {
	if len(validation.IsDNS1123Label(name)) > 0 {
		return nil, errNotFound
	}
	ws, err := h.find(ctx, u.Spec.Name, name)
	if err == nil && ws == nil {
		err = errNotFound
	}
	return ws, err
}

// workspace serves one of the user's workspaces.
func (h *Handler) workspace(r *http.Request, u *v1alpha1.User, name string) (int, any, error) {
	ws, err := h.mine(r.Context(), u, name)
	if err != nil {
		return 0, nil, err
	}
	// The writes name the UID: the name may belong to another user by then.
	switch r.Method {
	case http.MethodDelete:
		uid := ws.UID
		err = h.o.Client.Delete(r.Context(), ws, client.Preconditions{UID: &uid})
		if apierrors.IsNotFound(err) || apierrors.IsConflict(err) {
			return 0, nil, errNotFound
		}
		return http.StatusAccepted, map[string]string{"volume": names.Volume(ws.Name)}, err
	case http.MethodPatch:
		return h.patch(r, u, ws)
	}
	return h.shown(r.Context(), ws)
}

// shown answers one sandbox.
func (h *Handler) shown(ctx context.Context, ws *v1alpha1.Workspace) (int, any, error) {
	v := h.view(ws)
	return http.StatusOK, v, h.presentAccounts(ctx, &v)
}

func (h *Handler) patch(r *http.Request, u *v1alpha1.User, ws *v1alpha1.Workspace) (int, any, error) {
	var req patchRequest
	if err := decode(r, &req); err != nil {
		return 0, nil, err
	}
	if req.Storage != nil && h.o.Config.UserLimits.Storage != "" {
		// Held until the change is written.
		defer h.lock(u.Spec.Name)()
	}
	spec, err := h.changes(r, u, ws, req)
	if err != nil {
		return 0, nil, err
	}
	if len(spec) == 0 {
		return h.shown(r.Context(), ws)
	}
	if err := h.write(r.Context(), ws, spec, ""); err != nil {
		return 0, nil, err
	}
	return h.shown(r.Context(), ws)
}

// changes are what a request makes of the spec.
func (h *Handler) changes(r *http.Request, u *v1alpha1.User, ws *v1alpha1.Workspace, req patchRequest) (map[string]any, error) {
	spec := map[string]any{}
	if s := req.UseSetup; s != nil {
		spec["useSetup"] = *s
	}
	if p := req.PowerState; p != nil {
		if *p != v1alpha1.PowerOn && *p != v1alpha1.PowerOff {
			return nil, invalid("powerState is On or Off")
		}
		spec["powerState"] = *p
	}
	if s := req.Storage; s != nil {
		if err := checkStorage(*s); err != nil {
			return nil, err
		}
		// The CRD refuses it too, in words for administrators.
		if cur, err := resource.ParseQuantity(h.view(ws).Storage); err == nil && cur.Cmp(resource.MustParse(*s)) > 0 {
			return nil, invalid("storage can only grow")
		}
		if h.o.Config.UserLimits.Storage != "" {
			if err := h.checkGrowth(r.Context(), u, ws.Name, *s); err != nil {
				return nil, err
			}
		}
		spec["storage"] = *s
	}
	if g := req.Grants; g != nil {
		_, grants, err := h.o.Config.Resolve(ws.Spec.Profile, *g)
		if err != nil {
			return nil, invalid(err.Error())
		}
		// What the workspace has stays usable; only what is added needs the group.
		groups := h.groups(r)
		for _, gr := range grants {
			if !slices.Contains(ws.Spec.Grants, gr.Name) && !config.Admits(gr.Groups, groups) {
				return nil, forbidden("you may not use the grant %q", gr.Name)
			}
		}
		spec["grants"] = *g
	}
	if s := req.GitServers; s != nil {
		names := ws.Spec.Grants
		if req.Grants != nil {
			names = *req.Grants
		}
		// A grant that is gone covers nothing: what was opened can still be closed.
		p, grants, _ := h.o.Config.Resolve(ws.Spec.Profile, names)
		open, err := h.openServers(p, grants, ws.Spec.GitServers, *s)
		if err != nil {
			return nil, err
		}
		// Not null, which a merge patch reads as "leave it out".
		spec["gitServers"] = append([]string{}, open...)
	}
	// Also a new grant is checked against the accounts held, where accounts are on.
	if req.GitAccounts != nil || req.Grants != nil && len(ws.Spec.GitAccounts) > 0 && h.o.Config.Accounts != nil {
		names := ws.Spec.Grants
		if req.Grants != nil {
			names = *req.Grants
		}
		_, grants, _ := h.o.Config.Resolve(ws.Spec.Profile, names)
		var ids []string
		if a := req.GitAccounts; a != nil {
			ids = *a
		} else {
			// Those that are gone don't stand in a new grant's way.
			held := h.view(ws)
			if err := h.presentAccounts(r.Context(), &held); err != nil {
				return nil, err
			}
			ids = held.GitAccounts
		}
		chosen, err := h.chosenAccounts(r.Context(), u, grants, ids)
		if err != nil {
			return nil, err
		}
		if req.GitAccounts != nil {
			spec["gitAccounts"] = chosen
		}
	}
	return spec, nil
}

// write changes the spec of the sandbox, and only of that version of it if one is named.
func (h *Handler) write(ctx context.Context, ws *v1alpha1.Workspace, spec map[string]any, version string) error {
	metadata := map[string]any{"uid": ws.UID}
	if version != "" {
		metadata["resourceVersion"] = version
	}
	b, err := json.Marshal(map[string]any{"metadata": metadata, "spec": spec})
	if err != nil {
		return err
	}
	uid, key := ws.UID, client.ObjectKeyFromObject(ws)
	var strict []client.PatchOption
	_, projects := spec["projects"]
	_, useSetup := spec["useSetup"]
	if projects || useSetup {
		strict = append(strict, strictFields)
	}
	if err := h.o.Client.Patch(ctx, ws, client.RawPatch(types.MergePatchType, b), strict...); err != nil {
		if fromOldCRD(err) {
			return errOldDefinitions
		}
		if fromOldSetupCRD(err) {
			return errOldSetup
		}
		// Another UID is refused as an invalid change of an immutable field.
		cur := &v1alpha1.Workspace{}
		if got := h.o.Client.Get(ctx, key, cur); apierrors.IsNotFound(got) || got == nil && cur.UID != uid {
			return errNotFound
		}
		return err
	}
	return nil
}
