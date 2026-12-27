// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/llm"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

// Intake takes secrets from the gateway, which has no rights on Secrets (ADR 0031). Nothing it
// logs or answers holds a secret or a part of one.
type Intake struct {
	applier
	Namespace string
	LLM       llm.API
	// Config says which private Git servers are listed, and the platform's own name.
	Config *config.Config
	// Token is what the gateway must send; without one every request is refused.
	Token string
	// Addr to listen on.
	Addr string
	// lock lets one request at a time count a user's accounts and then add one.
	lock sync.Mutex
	// gitClient, if set, stands in for guard.Client; tests have no public server.
	gitClient func(config.GitServer) *http.Client
}

// NeedLeaderElection: every replica behind the Service answers.
func (in *Intake) NeedLeaderElection() bool { return false }

// Start serves until ctx ends.
func (in *Intake) Start(ctx context.Context) error {
	l, err := net.Listen("tcp", in.Addr)
	if err != nil {
		return err
	}
	s := &http.Server{Handler: in, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: time.Minute}
	stopped := context.AfterFunc(ctx, func() {
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.Shutdown(stop)
	})
	defer stopped()
	if err := s.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// refusal is the intake's answer to what it does not carry out.
type refusal struct {
	status        int
	code, message string
	// field names what of the request is wrong, where one thing is.
	field string
}

func (r refusal) Error() string { return r.message }

func badRequest(message string) refusal {
	return refusal{status: http.StatusBadRequest, code: "invalid", message: message}
}

var errNoAccount = refusal{status: http.StatusNotFound, code: "not_found", message: "there is no such account"}

func (in *Intake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	given, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	a, b := sha256.Sum256([]byte(given)), sha256.Sum256([]byte(in.Token))
	if in.Token == "" || subtle.ConstantTimeCompare(a[:], b[:]) != 1 {
		reply(w, http.StatusUnauthorized, accounts.Error{Code: "forbidden", Message: "not allowed"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	status, body, err := http.StatusNotFound, any(nil), error(refusal{status: http.StatusNotFound, code: "not_found", message: "there is nothing here"})
	switch {
	case r.Method != http.MethodPost:
	case r.URL.Path == accounts.PathCreate:
		status, body, err = in.create(r)
	case r.URL.Path == accounts.PathKey:
		status, body, err = in.replaceKey(r)
	case r.URL.Path == accounts.PathTest:
		status, body, err = in.test(r)
	case r.URL.Path == accounts.PathGitCheck:
		status, body, err = in.checkGit(r)
	case r.URL.Path == accounts.PathGitSearch:
		status, body, err = in.searchGit(r)
	}
	var ref refusal
	switch {
	case errors.As(err, &ref):
		reply(w, ref.status, accounts.Error{Code: ref.code, Message: ref.message, Field: ref.field})
	case err != nil:
		// The reason only: an error of the cluster could quote the object it refused.
		slog.Error("intake", "path", r.URL.Path, "reason", apierrors.ReasonForError(err))
		reply(w, http.StatusServiceUnavailable, accounts.Error{Code: "unavailable", Message: "try again in a moment"})
	default:
		reply(w, status, body)
	}
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // the client went away
}

// read decodes one JSON object. Its error is fixed: a parser's quotes the body.
func read(r *http.Request, v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return badRequest("bad request body")
	}
	if _, more := d.Token(); more != io.EOF {
		return badRequest("bad request body")
	}
	return nil
}

// provider resolves the provider and checks a key of it.
func provider(id, key string) (accounts.Provider, error) {
	p, ok := accounts.ProviderByID(id)
	if !ok {
		return p, badRequest("unknown provider")
	}
	if err := accounts.CheckKey(p, key); err != nil {
		return p, badRequest(err.Error())
	}
	return p, nil
}

// user is the User of that name.
func (in *Intake) user(ctx context.Context, name string) (*v1alpha1.User, error) {
	user := &v1alpha1.User{}
	err := in.APIReader.Get(ctx, client.ObjectKey{Namespace: in.Namespace, Name: name}, user)
	if apierrors.IsNotFound(err) || name == "" {
		return nil, errNoAccount
	}
	return user, err
}

// account is that account of that user; anyone else's is a missing one.
func (in *Intake) account(ctx context.Context, userName, id string) (*v1alpha1.Account, error) {
	user, err := in.user(ctx, userName)
	if err != nil {
		return nil, err
	}
	acc := &v1alpha1.Account{}
	err = in.APIReader.Get(ctx, client.ObjectKey{Namespace: in.Namespace, Name: id}, acc)
	if apierrors.IsNotFound(err) || id == "" || err == nil && !usersAccount(acc, user) {
		return nil, errNoAccount
	}
	return acc, err
}

func newAccountID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b) // never fails
	return "a" + hex.EncodeToString(b)
}

func (in *Intake) create(r *http.Request) (int, any, error) {
	var req accounts.CreateRequest
	if err := read(r, &req); err != nil {
		return 0, nil, err
	}
	if accounts.IsGit(req.Provider) {
		return in.createGit(r.Context(), req)
	}
	if req.Server != "" || req.Username != "" || req.SignedIn {
		return 0, nil, badRequest("bad request body")
	}
	p, err := provider(req.Provider, req.Key)
	if err != nil {
		return 0, nil, err
	}
	if req.Models == nil {
		req.Models = p.ModelNames()
	}
	if req.Harnesses == nil {
		req.Harnesses = p.Defaults
	}
	for _, err := range []error{accounts.CheckLabel(req.Label), accounts.CheckModels(req.Models), accounts.CheckHarnesses(p, req.Harnesses)} {
		if err != nil {
			return 0, nil, badRequest(err.Error())
		}
	}
	spec := v1alpha1.AccountSpec{Provider: p.ID, Label: req.Label, Models: req.Models, Harnesses: req.Harnesses}
	return in.store(r.Context(), req.User, spec, false, map[string][]byte{accountSecretKey: []byte(req.Key)})
}

// store adds an account of the user with its secret, within what one user may have.
func (in *Intake) store(ctx context.Context, userName string, spec v1alpha1.AccountSpec, signedIn bool, data map[string][]byte) (int, any, error) {
	in.lock.Lock()
	defer in.lock.Unlock()
	user, err := in.user(ctx, userName)
	if err != nil {
		return 0, nil, err
	}
	var list v1alpha1.AccountList
	if err := in.APIReader.List(ctx, &list, client.InNamespace(in.Namespace)); err != nil {
		return 0, nil, err
	}
	n := 0
	for _, acc := range list.Items {
		if acc.Spec.User != user.Name {
			continue
		}
		n++
		if accounts.IsGit(spec.Provider) && acc.DeletionTimestamp.IsZero() && acc.Spec.Server == spec.Server && acc.Spec.Label == spec.Label {
			return 0, nil, refusal{status: http.StatusConflict, code: "conflict", message: "you have this account already"}
		}
	}
	if n >= accounts.MaxPerUser {
		return 0, nil, refusal{status: http.StatusForbidden, code: "forbidden", message: "you have as many accounts as one user may have: delete one first"}
	}
	spec.User = user.Name
	acc := &v1alpha1.Account{ObjectMeta: metav1.ObjectMeta{Name: newAccountID(), Namespace: in.Namespace}, Spec: spec}
	if !accounts.IsGit(spec.Provider) {
		acc.Annotations = map[string]string{v1alpha1.AnnotationOmp: "true"}
	}
	if signedIn {
		setSignedIn(acc, true)
	}
	if err := in.own(user, acc); err != nil {
		return 0, nil, err
	}
	err = in.Create(ctx, acc)
	if apierrors.IsInvalid(err) && accounts.TakesOmp(&acc.Spec.Harnesses) {
		// The CRD is still the one from before omp. Without the mark it gets omp once that is
		// updated (offerInOmp).
		slog.Info("account not offered in omp: apply the chart's CRDs")
		delete(acc.Annotations, v1alpha1.AnnotationOmp)
		err = in.Create(ctx, acc)
	}
	if err != nil {
		return 0, nil, err
	}
	if err := in.writeSecret(ctx, acc, data); err != nil {
		// Not an account without a key; its Secret goes with it.
		if derr := in.Delete(context.WithoutCancel(ctx), acc); derr != nil {
			slog.Warn("an account without a key was left", "account", acc.Name, "reason", apierrors.ReasonForError(derr))
		}
		return 0, nil, err
	}
	return http.StatusCreated, accounts.CreateResponse{ID: acc.Name}, nil
}

// writeSecret makes or replaces the Secret of an account and records on it that it changed. The
// Secret goes when the account does.
func (in *Intake) writeSecret(ctx context.Context, acc *v1alpha1.Account, data map[string][]byte) error {
	secret, err := in.accountSecret(ctx, acc)
	if err != nil {
		return err
	}
	if secret == nil {
		// Also an account that lost its key: a new one is what its status asks for.
		secret = &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: names.AccountSecret(acc.Name), Namespace: in.Namespace},
			Type:       corev1.SecretTypeOpaque,
			Data:       data,
		}
		if err := in.own(acc, secret); err != nil {
			return err
		}
		err = in.Create(ctx, secret)
	} else {
		orig := secret.DeepCopy()
		secret.Data = data
		err = in.Patch(ctx, secret, client.MergeFrom(orig))
	}
	if err != nil {
		return err
	}
	return in.stamp(ctx, acc, secret.ResourceVersion)
}

// stamp records on the account that its secret changed: this is what wakes the controllers.
func (in *Intake) stamp(ctx context.Context, acc *v1alpha1.Account, version string) error {
	orig := acc.DeepCopy()
	if acc.Annotations == nil {
		acc.Annotations = map[string]string{}
	}
	acc.Annotations[v1alpha1.AnnotationSecretVersion] = version
	return in.Patch(ctx, acc, client.MergeFrom(orig))
}

func (in *Intake) replaceKey(r *http.Request) (int, any, error) {
	var req accounts.KeyRequest
	if err := read(r, &req); err != nil {
		return 0, nil, err
	}
	ctx := r.Context()
	acc, err := in.account(ctx, req.User, req.Account)
	if err != nil {
		return 0, nil, err
	}
	if accounts.IsGit(acc.Spec.Provider) {
		return in.replaceGitKey(ctx, acc, req)
	}
	if req.SignedIn && acc.Spec.Provider != "claude" {
		return 0, nil, badRequest("bad request body")
	}
	if _, err := provider(acc.Spec.Provider, req.Key); err != nil {
		return 0, nil, err
	}
	return http.StatusOK, struct{}{}, in.writeSecret(ctx, acc, map[string][]byte{accountSecretKey: []byte(req.Key)})
}

// test sends one tiny call through LiteLLM, with the key given or the account's own.
func (in *Intake) test(r *http.Request) (int, any, error) {
	var req accounts.TestRequest
	if err := read(r, &req); err != nil {
		return 0, nil, err
	}
	ctx := r.Context()
	if req.Account != "" {
		if req.Key != "" || req.Provider != "" {
			return 0, nil, badRequest("test an account or a key, not both")
		}
		acc, err := in.account(ctx, req.User, req.Account)
		if err != nil {
			return 0, nil, err
		}
		if accounts.IsGit(acc.Spec.Provider) {
			return 0, nil, badRequest("a Git account is checked when its token is stored")
		}
		secret, err := in.accountSecret(ctx, acc)
		if err != nil {
			return 0, nil, err
		}
		if secret == nil {
			return 0, nil, refusal{status: http.StatusConflict, code: "conflict", message: "this account lost its key: delete it and add it again"}
		}
		req.Provider, req.Key = acc.Spec.Provider, string(secret.Data[accountSecretKey])
	}
	p, err := provider(req.Provider, req.Key)
	if err != nil {
		return 0, nil, err
	}
	if req.Model == "" {
		req.Model = p.Test
	}
	if err := accounts.CheckModel(req.Model); err != nil {
		return 0, nil, badRequest(err.Error())
	}
	said, err := in.LLM.TestDeployment(ctx, llm.Deployment{Model: p.Prefix + "/" + req.Model, APIBase: p.APIBase, APIKey: req.Key})
	if err != nil {
		slog.Info("account not tested", "error", err)
		return 0, nil, refusal{status: http.StatusServiceUnavailable, code: "unavailable", message: "the account could not be tested: try again in a moment"}
	}
	return http.StatusOK, accounts.TestResponse{Result: testResult(said)}, nil
}

// testResult reads the kind of LiteLLM's error, which is all that leaves here: the rest can
// quote the key.
func testResult(said string) string {
	starts := func(kind string) bool { return strings.HasPrefix(said, "litellm."+kind) }
	switch {
	case said == "":
		return accounts.TestOK
	case starts("AuthenticationError"), starts("PermissionDeniedError"):
		return accounts.TestRefused
	case starts("NotFoundError"):
		return accounts.TestUnknownModel
	case starts("APIConnectionError"), starts("Timeout"), strings.Contains(said, "Connection error"):
		return accounts.TestUnreachable
	}
	return accounts.TestFailed
}
