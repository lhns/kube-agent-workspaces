// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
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

func invalid(message string) apiError {
	return apiError{http.StatusBadRequest, codeInvalid, message}
}

var errRepositoryHost = invalid("the repository's host is not allowed by the profile or a grant")

var errNotFound = apiError{http.StatusNotFound, codeNotFound, "there is no such workspace"}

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
	Name       string              `json:"name"`
	Repository *Repository         `json:"repository"`
	Profile    string              `json:"profile"`
	Storage    string              `json:"storage"`
	Grants     []string            `json:"grants"`
	PowerState v1alpha1.PowerState `json:"powerState"`
	Phase      v1alpha1.Phase      `json:"phase"`
	Message    string              `json:"message"`
	ServerID   string              `json:"serverID"`
	CreatedAt  time.Time           `json:"createdAt"`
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
	Name       string      `json:"name"`
	Repository *Repository `json:"repository"`
	Profile    string      `json:"profile"`
	Storage    string      `json:"storage"`
	Grants     []string    `json:"grants"`
}

type patchRequest struct {
	PowerState *v1alpha1.PowerState `json:"powerState"`
	Storage    *string              `json:"storage"`
	Grants     *[]string            `json:"grants"`
}

func (h *Handler) view(ws *v1alpha1.Workspace) Workspace {
	v := Workspace{
		Name: ws.Name, Profile: ws.Spec.Profile, Storage: ws.Spec.Storage, Grants: ws.Spec.Grants,
		PowerState: ws.Spec.PowerState, Phase: ws.Status.Phase, Message: ws.Status.Message,
		ServerID: ws.Status.ServerID, CreatedAt: ws.CreationTimestamp.UTC(), Cost: ws.Status.Cost,
	}
	if r := ws.Spec.Repository; r != nil {
		v.Repository = &Repository{URL: r.URL, Ref: r.Ref}
	}
	if v.Storage == "" {
		v.Storage = h.o.Config.Profiles[ws.Spec.Profile].Storage
	}
	if v.Grants == nil {
		v.Grants = []string{}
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
	switch {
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
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)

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
	case path == "options":
		status, body = http.StatusOK, h.options()
	case path == "workspaces" && r.Method == http.MethodGet:
		status, body, err = h.list(r, user)
	case path == "workspaces":
		status, body, err = h.create(r, user)
	case path == "disks":
		status, body = http.StatusOK, disks(u)
	case collection == "disks":
		status, body, err = h.deleteDisk(r, u, name)
	default:
		status, body, err = h.workspace(r, user, name)
	}
	var ae apiError
	switch {
	case errors.As(err, &ae):
		writeError(w, ae.status, ae.code, ae.message)
	case apierrors.IsInvalid(err):
		writeError(w, http.StatusBadRequest, codeInvalid, err.Error())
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

func (h *Handler) options() any {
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
		profiles = append(profiles, profile{name, h.o.Config.Profiles[name].Storage})
	}
	for _, g := range h.o.Config.Grants {
		grants = append(grants, grant{g.Name, g.Hosts})
	}
	return map[string]any{"profiles": profiles, "grants": grants}
}

func (h *Handler) list(r *http.Request, user string) (int, any, error) {
	var all v1alpha1.WorkspaceList
	if err := h.o.Client.List(r.Context(), &all, client.InNamespace(h.o.Namespace)); err != nil {
		return 0, nil, err
	}
	out := []Workspace{}
	for _, ws := range all.Items {
		if ws.Spec.Owner == user {
			out = append(out, h.view(&ws))
		}
	}
	slices.SortFunc(out, func(a, b Workspace) int { return cmp.Compare(a.Name, b.Name) })
	return http.StatusOK, map[string]any{"workspaces": out}, nil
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

func (h *Handler) create(r *http.Request, user string) (int, any, error) {
	var req createRequest
	if err := decode(r, &req); err != nil {
		return 0, nil, err
	}
	if err := names.CheckWorkspace(h.o.Namespace, req.Name); err != nil {
		return 0, nil, invalid(err.Error())
	}
	profile := cmp.Or(req.Profile, defaultProfile)
	p, grants, err := h.o.Config.Resolve(profile, req.Grants)
	if err != nil {
		return 0, nil, invalid(err.Error())
	}
	if req.Storage != "" {
		if err := checkStorage(req.Storage); err != nil {
			return 0, nil, err
		}
	}
	ws := &v1alpha1.Workspace{
		ObjectMeta: metav1.ObjectMeta{Name: req.Name, Namespace: h.o.Namespace},
		Spec:       v1alpha1.WorkspaceSpec{Owner: user, Profile: profile, Storage: req.Storage, Grants: req.Grants},
	}
	if repo := req.Repository; repo != nil {
		host, _, err := names.Repository(repo.URL)
		if err != nil {
			return 0, nil, invalid(err.Error())
		}
		if !config.AllowsRepository(p, grants, host) {
			return 0, nil, errRepositoryHost
		}
		ws.Spec.Repository = &v1alpha1.Repository{URL: repo.URL, Ref: repo.Ref}
	}
	err = h.o.Client.Create(r.Context(), ws)
	if apierrors.IsAlreadyExists(err) {
		return 0, nil, apiError{http.StatusConflict, codeConflict, "this name is taken"}
	}
	if err != nil {
		return 0, nil, err
	}
	return http.StatusCreated, h.view(ws), nil
}

// workspace serves one of the user's workspaces. Anybody else's is a missing one, whatever
// the request says, so ownership comes before looking at the body.
func (h *Handler) workspace(r *http.Request, user, name string) (int, any, error) {
	if len(validation.IsDNS1123Label(name)) > 0 {
		return 0, nil, errNotFound
	}
	ws := &v1alpha1.Workspace{}
	err := h.o.Client.Get(r.Context(), client.ObjectKey{Namespace: h.o.Namespace, Name: name}, ws)
	if apierrors.IsNotFound(err) {
		return 0, nil, errNotFound
	}
	if err != nil {
		return 0, nil, err
	}
	if ws.Spec.Owner != user {
		return 0, nil, errNotFound
	}
	// The writes name the UID: the name may belong to another user by then.
	switch r.Method {
	case http.MethodDelete:
		uid := ws.UID
		err = h.o.Client.Delete(r.Context(), ws, client.Preconditions{UID: &uid})
		if apierrors.IsNotFound(err) || apierrors.IsConflict(err) {
			return 0, nil, errNotFound
		}
		return http.StatusAccepted, map[string]string{"volume": names.Volume(name)}, err
	case http.MethodPatch:
		return h.patch(r, ws)
	}
	return http.StatusOK, h.view(ws), nil
}

func (h *Handler) patch(r *http.Request, ws *v1alpha1.Workspace) (int, any, error) {
	var req patchRequest
	if err := decode(r, &req); err != nil {
		return 0, nil, err
	}
	spec := map[string]any{}
	if p := req.PowerState; p != nil {
		if *p != v1alpha1.PowerOn && *p != v1alpha1.PowerOff {
			return 0, nil, invalid("powerState is On or Off")
		}
		spec["powerState"] = *p
	}
	if s := req.Storage; s != nil {
		if err := checkStorage(*s); err != nil {
			return 0, nil, err
		}
		// The CRD refuses it too, in words for administrators.
		if cur, err := resource.ParseQuantity(h.view(ws).Storage); err == nil && cur.Cmp(resource.MustParse(*s)) > 0 {
			return 0, nil, invalid("storage can only grow")
		}
		spec["storage"] = *s
	}
	if g := req.Grants; g != nil {
		p, grants, err := h.o.Config.Resolve(ws.Spec.Profile, *g)
		if err != nil {
			return 0, nil, invalid(err.Error())
		}
		if repo := ws.Spec.Repository; repo != nil {
			// The controller checks this on every change, long after the clone.
			host, _, err := names.Repository(repo.URL)
			if err != nil || !config.AllowsRepository(p, grants, host) {
				return 0, nil, errRepositoryHost
			}
		}
		spec["grants"] = *g
	}
	if len(spec) == 0 {
		return http.StatusOK, h.view(ws), nil
	}
	b, err := json.Marshal(map[string]any{"metadata": map[string]any{"uid": ws.UID}, "spec": spec})
	if err != nil {
		return 0, nil, err
	}
	uid, key := ws.UID, client.ObjectKeyFromObject(ws)
	if err := h.o.Client.Patch(r.Context(), ws, client.RawPatch(types.MergePatchType, b)); err != nil {
		// Another UID is refused as an invalid change of an immutable field.
		cur := &v1alpha1.Workspace{}
		if got := h.o.Client.Get(r.Context(), key, cur); apierrors.IsNotFound(got) || got == nil && cur.UID != uid {
			return 0, nil, errNotFound
		}
		return 0, nil, err
	}
	return http.StatusOK, h.view(ws), nil
}
