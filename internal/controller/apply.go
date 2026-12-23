// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"fmt"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
)

// applier writes the children of a Workspace or User, and only those.
type applier struct {
	client.Client
	// APIReader reads past the cache, for objects that are not ours and for Secrets and
	// claims, which the Role does not allow to list.
	APIReader client.Reader
}

// existing returns the object in obj's place, or nil. One that is not owner's blocks it.
func (a applier) existing(ctx context.Context, owner client.Object, gvk schema.GroupVersionKind, name string) (*unstructured.Unstructured, error) {
	cur := &unstructured.Unstructured{}
	cur.SetGroupVersionKind(gvk)
	err := a.APIReader.Get(ctx, client.ObjectKey{Namespace: owner.GetNamespace(), Name: name}, cur)
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !metav1.IsControlledBy(cur, owner) {
		kind, err := apiutil.GVKForObject(owner, a.Scheme())
		if err != nil {
			return nil, err
		}
		// Users read this, and know a Workspace as a sandbox (ADR 0022).
		noun := strings.ToLower(kind.Kind)
		if noun == "workspace" {
			noun = "sandbox"
		}
		return nil, blockedf("%s %s exists and does not belong to this %s", gvk.Kind, name, noun)
	}
	return cur, nil
}

// own makes owner the controller of obj. Blocking the owner's deletion would need a finalizers permission.
func (a applier) own(owner, obj client.Object) error {
	gvk, err := apiutil.GVKForObject(owner, a.Scheme())
	if err != nil {
		return err
	}
	obj.SetOwnerReferences([]metav1.OwnerReference{{
		APIVersion: gvk.GroupVersion().String(), Kind: gvk.Kind, Name: owner.GetName(), UID: owner.GetUID(), Controller: new(true),
	}})
	return nil
}

// apply creates or updates a child with server-side apply, so dropped fields are removed too.
func (a applier) apply(ctx context.Context, owner, obj client.Object) (*unstructured.Unstructured, error) {
	gvk, err := apiutil.GVKForObject(obj, a.Scheme())
	if err != nil {
		return nil, err
	}
	if _, err := a.existing(ctx, owner, gvk, obj.GetName()); err != nil {
		return nil, err
	}
	if err := a.own(owner, obj); err != nil {
		return nil, err
	}
	content, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return nil, err
	}
	delete(content, "status")
	u := &unstructured.Unstructured{Object: content}
	u.SetGroupVersionKind(gvk)
	err = a.Apply(ctx, client.ApplyConfigurationFromUnstructured(u), client.FieldOwner(fieldOwner), client.ForceOwnership)
	if err != nil {
		return nil, fmt.Errorf("apply %s %s: %w", gvk.Kind, obj.GetName(), err)
	}
	return u, nil
}
