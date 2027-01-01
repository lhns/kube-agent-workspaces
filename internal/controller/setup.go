// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/names"
	"github.com/lhns/kube-agent-workspaces/internal/render"
	"github.com/lhns/kube-agent-workspaces/internal/setup"
)

// setupStays begins the warning of a sandbox whose setup could not be brought up to date.
const setupStays = "your setup could not be updated here, so the sandbox keeps the last one"

// setupWorkspaces are those that show a changed Setup, which has the name of its User.
func setupWorkspaces(c client.Reader) handler.EventHandler {
	return handler.EnqueueRequestsFromMapFunc(func(ctx context.Context, o client.Object) []reconcile.Request {
		var list v1alpha1.WorkspaceList
		if c.List(ctx, &list, client.InNamespace(o.GetNamespace())) != nil {
			return nil // the resync brings it
		}
		var out []reconcile.Request
		for _, ws := range list.Items {
			if ws.Spec.UseSetup && names.User(ws.Spec.Owner) == o.GetName() {
				out = append(out, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&ws)})
			}
		}
		return out
	})
}

// wantedSetup is what the sandbox is to show: nothing with the switch off.
func (r *Reconciler) wantedSetup(ctx context.Context, ws *v1alpha1.Workspace) (v1alpha1.SetupSpec, error) {
	var none v1alpha1.SetupSpec
	if !ws.Spec.UseSetup {
		return none, nil
	}
	user, err := r.owner(ctx, ws)
	if user == nil || err != nil {
		return none, err
	}
	s := &v1alpha1.Setup{}
	if err := r.Get(ctx, client.ObjectKey{Namespace: ws.Namespace, Name: user.Name}, s); err != nil {
		return none, client.IgnoreNotFound(err)
	}
	if ref := metav1.GetControllerOf(s); ref == nil || ref.Kind != "User" || ref.UID != user.UID {
		return none, unusable{fmt.Errorf("the Setup %s is not its user's", s.Name)}
	}
	if err := setup.Check(s.Spec); err != nil {
		return none, unusable{err}
	}
	return s.Spec, nil
}

// unusable is why a stored setup is refused, in our own words.
type unusable struct{ error }

// ensureSetup writes the sandbox's ConfigMap where its version isn't the wanted one. It returns
// the version that is there and why that isn't the wanted one: a setup must never keep a sandbox
// from starting or stopping, so there is no error.
func (r *Reconciler) ensureSetup(ctx context.Context, ws *v1alpha1.Workspace) (version, warning string) {
	fail := func(err error) (string, string) {
		slog.Warn("setup not updated", "sandbox", ws.Name, "error", err)
		// The user reads it: never the cluster's words, which the log has.
		if why := (unusable{}); errors.As(err, &why) {
			return version, setupStays + ": " + why.Error()
		}
		return version, setupStays
	}
	// The metadata only: the cache must not hold the contents.
	have := &metav1.PartialObjectMetadata{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"}}
	key := client.ObjectKey{Namespace: ws.Namespace, Name: names.Setup(ws.Name)}
	err := r.Get(ctx, key, have)
	if apierrors.IsNotFound(err) {
		// One made a moment ago may not be in the cache yet.
		err = r.APIReader.Get(ctx, key, have)
	}
	exists := err == nil
	if err != nil && !apierrors.IsNotFound(err) {
		return fail(err)
	}
	if exists && !metav1.IsControlledBy(have, ws) {
		return fail(unusable{fmt.Errorf("ConfigMap %s exists and does not belong to this sandbox", key.Name)})
	}
	version = have.Annotations[names.AnnotationSetup]
	spec, err := r.wantedSetup(ctx, ws)
	if err != nil {
		return fail(err)
	}
	data, want := setup.Render(spec)
	if exists && version == want {
		return version, ""
	}
	cm := render.Workspace{Name: ws.Name, Namespace: ws.Namespace}.SetupConfigMap(data, want)
	if !exists {
		if err := r.own(ws, cm); err != nil {
			return fail(err)
		}
		err = r.Create(ctx, cm)
	} else {
		var patch []byte
		patch, err = json.Marshal(map[string]any{
			"metadata":   map[string]any{"uid": have.UID, "annotations": cm.Annotations},
			"binaryData": cm.BinaryData,
		})
		if err == nil {
			err = r.Patch(ctx, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: key.Name, Namespace: key.Namespace}},
				client.RawPatch(types.MergePatchType, patch))
		}
	}
	if err != nil {
		return fail(err)
	}
	return want, ""
}
