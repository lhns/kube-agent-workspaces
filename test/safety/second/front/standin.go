// SPDX-License-Identifier: Apache-2.0

// For test/second-ui-pages.sh: what stands behind the gateway's handler besides the cluster. A
// little of the controller (sandboxes start and stop, a deleted one leaves a disk), its intake, the
// sign-in service and the helper in the sandboxes (setup.go). The gateway is the real one, so every answer to the browser is its own.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

const (
	intakeAddress = "127.0.0.1:8082"
	keptDays      = 14
)

type standin struct {
	mu sync.Mutex
	c  client.Client
	// The sandboxes seen, to notice the deleted ones.
	seen    map[string]v1alpha1.Workspace
	counter int
	signIns map[string]*signIn
	// What the sandbox of an object name says about its projects.
	reports map[string]report
	// And what its helper says of the setup (setup.go), by name.
	helpers map[string]*helper
}

type report struct{ state, code, text string }

type signIn struct {
	accounts.SignInState
	user, provider, label, account string
	looks                          int
}

func (s *standin) run() {
	s.seen, s.signIns, s.reports = map[string]v1alpha1.Workspace{}, map[string]*signIn{}, map[string]report{}
	s.helpers = map[string]*helper{}
	go func() {
		for {
			time.Sleep(500 * time.Millisecond)
			s.reconcile(context.Background())
		}
	}()
	go func() {
		check((&http.Server{Addr: intakeAddress, Handler: s, ReadHeaderTimeout: time.Second}).ListenAndServe())
	}()
}

func (s *standin) user(ctx context.Context) *v1alpha1.User {
	u := &v1alpha1.User{}
	check(s.c.Get(ctx, client.ObjectKey{Namespace: ns, Name: names.User("alice")}, u))
	return u
}

func (s *standin) reconcile(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list v1alpha1.WorkspaceList
	check(s.c.List(ctx, &list))
	now := map[string]v1alpha1.Workspace{}
	u := s.user(ctx)
	disks := len(u.Status.Disks)
	for _, ws := range list.Items {
		if ws.Spec.Owner != "alice" {
			continue
		}
		before := ws.DeepCopy()
		if ws.UID == "" {
			// The server ID hangs on it, which the box names itself by.
			ws.UID = types.UID(names.Plain(ws.Name, "alice"))
		}
		// As the API server does.
		if ws.CreationTimestamp.IsZero() {
			ws.CreationTimestamp = metav1.Now()
		}
		// The CRD's default.
		if ws.Spec.PowerState == "" {
			ws.Spec.PowerState = v1alpha1.PowerOn
		}
		switch {
		case ws.Spec.PowerState == v1alpha1.PowerOff:
			ws.Status.Phase = v1alpha1.PhaseOff
			// Its pod is gone, and the next one has the second interface.
			meta.RemoveStatusCondition(&ws.Status.Conditions, v1alpha1.ConditionSecondUI)
			meta.RemoveStatusCondition(&ws.Status.Conditions, v1alpha1.ConditionSetupFollowed)
		case ws.Status.Phase == "" || ws.Status.Phase == v1alpha1.PhaseOff:
			ws.Status.Phase = v1alpha1.PhaseStarting
		case ws.Status.Phase == v1alpha1.PhaseStarting && len(ws.Status.Conditions) == 0:
			ws.Status.Phase = v1alpha1.PhaseRunning
		}
		if ws.UID != before.UID || !ws.CreationTimestamp.Equal(&before.CreationTimestamp) || ws.Status.Phase != before.Status.Phase || ws.Spec.PowerState != before.Spec.PowerState {
			check(s.c.Update(ctx, &ws))
		}
		now[ws.Name] = ws
		u.Status.Disks = slices.DeleteFunc(u.Status.Disks, func(d v1alpha1.Disk) bool { return d.UID == ws.Spec.RestoreVolumeUID })
	}
	for name, ws := range s.seen {
		if _, there := now[name]; !there {
			at := metav1.NewTime(time.Now().Add(keptDays * 24 * time.Hour))
			s.counter++
			u.Status.Disks = append(u.Status.Disks, v1alpha1.Disk{Name: name, Storage: "2Gi", CreatedAt: metav1.Now(),
				UID: types.UID(fmt.Sprintf("disk-%d", s.counter)), DeletesAt: &at, Repository: ws.Spec.Repository, UseSetup: ws.Spec.UseSetup})
		}
	}
	s.seen = now
	var gone v1alpha1.DiskDeletionList
	check(s.c.List(ctx, &gone))
	for _, d := range gone.Items {
		u.Status.Disks = slices.DeleteFunc(u.Status.Disks, func(kept v1alpha1.Disk) bool { return kept.UID == d.Spec.VolumeUID })
		check(s.c.Delete(ctx, &d))
	}
	if len(gone.Items) > 0 || disks != len(u.Status.Disks) {
		check(s.c.Status().Update(ctx, u))
	}
}

// account creates one as the controller's intake does, already set up.
func (s *standin) account(ctx context.Context, provider, label, server string, signedIn bool, models, harnesses []string) string {
	u := s.user(ctx)
	s.counter++
	yes := true
	a := &v1alpha1.Account{
		ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("a%012x", s.counter), Namespace: ns, CreationTimestamp: metav1.Now(),
			Annotations:     map[string]string{},
			OwnerReferences: []metav1.OwnerReference{{APIVersion: v1alpha1.GroupVersion.String(), Kind: "User", Name: u.Name, UID: u.UID, Controller: &yes}}},
		Spec: v1alpha1.AccountSpec{User: u.Name, Provider: provider, Label: label, Models: models, Harnesses: harnesses, Server: server},
	}
	if signedIn {
		a.Annotations[v1alpha1.AnnotationSignedIn] = "true"
	}
	if !accounts.IsGit(provider) {
		a.Status = v1alpha1.AccountStatus{Phase: "Ready", Spend: "1.234"}
	}
	check(s.c.Create(ctx, a))
	return a.Name
}

func (s *standin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx := r.Context()
	// The helper in a sandbox, which the gateway asks about its projects.
	if name, ok := strings.CutPrefix(r.URL.Path, "/report/"); ok {
		if object, below, more := strings.Cut(name, "/"); more {
			s.serveSetup(w, r, object, below)
		} else {
			s.sayProjects(ctx, w, name)
		}
		return
	}
	reply := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	// As the intake and the service answer a refusal.
	refuse := func(status int, code, message, field string) {
		reply(status, accounts.Error{Code: code, Message: message, Field: field})
	}
	var body struct {
		User, Provider, Label, Account, Key, Server, Username, ID, Code string
		Models, Harnesses                                               []string
		URL, Query                                                      string
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		refuse(400, "invalid", "bad request body", "")
		return
	}
	log.Println("intake", r.URL.Path, body.Provider)
	switch r.URL.Path {
	case accounts.PathGitCheck:
		at, err := url.Parse(body.URL)
		if err != nil {
			refuse(400, "invalid", "bad request body", "")
			return
		}
		state := "open"
		if strings.Contains(at.Path, "secret") {
			state = "login"
		}
		reply(200, accounts.GitCheckResponse{Host: at.Host, State: state})
	case accounts.PathGitSearch:
		found := []accounts.Repository{}
		var list v1alpha1.AccountList
		check(s.c.List(ctx, &list))
		for _, a := range list.Items {
			if a.Spec.Provider == accounts.GitHub && len(found) == 0 {
				for i, name := range []string{"example/web-shop", "example/a-repository-with-a-rather-long-name"} {
					if strings.Contains(name, body.Query) {
						found = append(found, accounts.Repository{ID: fmt.Sprint(i), Account: a.Name, NameWithOwner: name,
							Description: "A repository of the stand-in", Visibility: "private", CloneURL: "https://github.com/" + name + ".git", CanPush: true})
					}
				}
			}
		}
		reply(200, accounts.GitSearchResponse{Repositories: found, Problems: []accounts.SearchProblem{}})
	case accounts.PathCreate:
		if accounts.IsGit(body.Provider) {
			server := "https://github.com"
			if body.Provider != accounts.GitHub {
				server = body.Server
				if !strings.Contains(server, "://") {
					server = "https://" + server
				}
				if strings.Contains(server, "needs-name") && body.Username == "" {
					refuse(400, "invalid", "enter the user name", "username")
					return
				}
			}
			if strings.HasPrefix(body.Key, "wrong") {
				refuse(400, "invalid", "the server does not accept this token", "key")
				return
			}
			login := body.Username
			if login == "" {
				login = "alice-dev"
			}
			reply(201, accounts.CreateResponse{ID: s.account(ctx, body.Provider, login, server, false, nil, nil)})
			return
		}
		reply(201, accounts.CreateResponse{ID: s.account(ctx, body.Provider, body.Label, "", false, body.Models, body.Harnesses)})
	case accounts.PathKey:
		reply(200, struct{}{})
	case accounts.PathTest:
		reply(200, accounts.TestResponse{Result: "ok"})
	case accounts.PathSignIn:
		s.counter++
		in := &signIn{user: body.User, provider: body.Provider, label: body.Label, account: body.Account}
		in.ID, in.State = fmt.Sprintf("s%d", s.counter), "starting"
		s.signIns[in.ID] = in
		reply(200, in.SignInState)
	case accounts.PathSignInState, accounts.PathSignInCode, accounts.PathSignInCancel:
		in := s.signIns[body.ID]
		if in == nil {
			refuse(404, "not_found", "there is no such sign-in", "")
			return
		}
		github := in.provider == accounts.GitHub
		switch {
		case r.URL.Path == accounts.PathSignInCancel:
			in.State, in.Link, in.UserCode = "failed", "", ""
			in.Message = "The sign-in was cancelled."
		case r.URL.Path == accounts.PathSignInCode && body.Code == "wrong":
			in.CodeRefused = true
		case r.URL.Path == accounts.PathSignInCode:
			in.State, in.Link, in.CodeRefused = "checking", "", false
		case in.State == "starting":
			in.State = "waiting"
			in.Link = "https://claude.ai/oauth/authorize?code=true"
			if github {
				in.Link, in.UserCode = "https://github.com/login/device", "WDJB-MJHT"
			}
		case in.State == "checking" || github && in.State == "waiting" && in.looks > 1:
			in.State, in.Link, in.UserCode = "done", "", ""
			switch {
			case in.account != "":
				in.Account = in.account
			case github:
				in.Account = s.account(ctx, in.provider, "alice-hub", "https://github.com", true, nil, nil)
			default:
				p, _ := accounts.ProviderByID(in.provider)
				in.Account = s.account(ctx, in.provider, in.label, "", true, p.ModelNames(), p.Defaults)
			}
		default:
			in.looks++
		}
		reply(200, in.SignInState)
	default:
		refuse(404, "not_found", "there is nothing here", "")
	}
}

func (s *standin) sayProjects(ctx context.Context, w http.ResponseWriter, object string) {
	ws := &v1alpha1.Workspace{}
	if err := s.c.Get(ctx, client.ObjectKey{Namespace: ns, Name: object}, ws); err != nil {
		http.Error(w, "gone", http.StatusNotFound)
		return
	}
	said := []map[string]any{}
	if r, ok := s.reports[names.Plain(object, "alice")]; ok {
		for _, p := range ws.Spec.Projects {
			said = append(said, map[string]any{"id": p.ID, "attempt": p.Attempt, "state": r.state, "code": r.code, "text": r.text})
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"projects": said})
}

// say sets what a sandbox says about its projects; no state: waiting.
func (s *standin) say(name, state, code, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.reports, name)
	if state == "restart" {
		// As the controller says of a pod from before projects.
		ws := &v1alpha1.Workspace{}
		check(s.c.Get(context.Background(), client.ObjectKey{Namespace: ns, Name: names.Object(name, "alice")}, ws))
		meta.SetStatusCondition(&ws.Status.Conditions, metav1.Condition{Type: v1alpha1.ConditionProjectsFollowed, Status: metav1.ConditionFalse, Reason: v1alpha1.ReasonRestartNeeded})
		check(s.c.Update(context.Background(), ws))
		return
	}
	if state != "" {
		s.reports[name] = report{state, code, text}
	}
}

// limits gives a sandbox a cost and keeps another from starting, as the controller says it
// (internal/controller/quota.go).
func (s *standin) limits(ctx context.Context) {
	change := func(name string, how func(*v1alpha1.Workspace)) {
		ws := &v1alpha1.Workspace{}
		if s.c.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, ws) == nil {
			how(ws)
			check(s.c.Update(ctx, ws))
		}
	}
	change("a", func(ws *v1alpha1.Workspace) { ws.Status.Cost = &v1alpha1.Cost{Spend: "0.42", Budget: "10"} })
	change("off", func(ws *v1alpha1.Workspace) {
		ws.Spec.PowerState, ws.Status.Phase = v1alpha1.PowerOn, v1alpha1.PhaseStarting
		ws.Status.Message = "There is no memory left to start this sandbox: 14 GB of 16 GB are in use, and it needs 4 GB. Stop another sandbox, or ask the administrator for more."
		meta.SetStatusCondition(&ws.Status.Conditions, metav1.Condition{Type: v1alpha1.ConditionReady, Status: metav1.ConditionFalse, Reason: "NoRoom"})
	})
}

// seed puts alice's accounts and sandboxes besides the running boxes into a state: "none" has no
// account and no deleted sandbox, "one" one of each kind, "several" several.
func (s *standin) seed(ctx context.Context, scenario string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var list v1alpha1.AccountList
	check(s.c.List(ctx, &list))
	for _, a := range list.Items {
		check(s.c.Delete(ctx, &a))
	}
	u := s.user(ctx)
	u.Status.Disks, u.Status.Cost = nil, nil
	s.reports = map[string]report{}
	if scenario != "none" {
		claude, _ := accounts.ProviderByID("claude")
		s.account(ctx, "claude", "Claude", "", true, claude.ModelNames(), claude.Defaults)
		s.account(ctx, accounts.GitHub, "alice-hub", "https://github.com", true, nil, nil)
		u.Status.Cost = &v1alpha1.Cost{Spend: "3.5", Budget: "50"}
		at := metav1.NewTime(time.Now().Add(2 * 24 * time.Hour))
		u.Status.Disks = []v1alpha1.Disk{{Name: names.Object("old-notes", "alice"), Storage: "2Gi", CreatedAt: metav1.Now(), UID: "disk-old", DeletesAt: &at,
			Repository: &v1alpha1.Repository{URL: "https://github.com/example/notes.git"}}}
	}
	if scenario == "several" {
		key, _ := accounts.ProviderByID("anthropic")
		s.account(ctx, "anthropic", "Work API key", "", false, key.ModelNames(), key.Defaults)
		s.account(ctx, "claude", "A second subscription with a rather long name", "", true, []string{"claude-sonnet-5-6"}, []string{"claude"})
		s.account(ctx, accounts.PlainGit, "alice", "https://git.example.org", false, nil, nil)
		s.account(ctx, accounts.GitHub, "alice-work", "https://github.com", false, nil, nil)
		s.limits(ctx)
		u.Status.Disks = append(u.Status.Disks, v1alpha1.Disk{Name: names.Object("a-very-long-sandbox-name", "alice"), Storage: "10Gi", CreatedAt: metav1.Now(), UID: "disk-long"})
	}
	check(s.c.Status().Update(ctx, u))
}
