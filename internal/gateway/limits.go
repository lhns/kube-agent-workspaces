// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sync"

	"k8s.io/apimachinery/pkg/api/resource"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
)

// listedDisks is the CRD's limit of status.disks: with that many, there may be more.
const listedDisks = 100

func forbidden(format string, args ...any) apiError {
	return apiError{http.StatusForbidden, codeForbidden, fmt.Sprintf(format, args...)}
}

// lock lets one request of a user at a time count and then add. The gateway has one replica:
// the chart refuses limits with more.
func (h *Handler) lock(user string) (unlock func()) {
	l, _ := h.locks.LoadOrStore(user, &sync.Mutex{})
	mu := l.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// freshUser reads the User past the cache, for its disks.
func (h *Handler) freshUser(ctx context.Context, u *v1alpha1.User) (*v1alpha1.User, error) {
	cur := &v1alpha1.User{}
	return cur, h.o.Client.Get(ctx, client.ObjectKeyFromObject(u), cur)
}

// owned are the user's workspaces.
func (h *Handler) owned(ctx context.Context, user string) ([]v1alpha1.Workspace, error) {
	var all v1alpha1.WorkspaceList
	if err := h.o.Client.List(ctx, &all, client.InNamespace(h.o.Namespace)); err != nil {
		return nil, err
	}
	if h.second != nil {
		h.second.forget(all.Items)
	}
	return slices.DeleteFunc(all.Items, func(ws v1alpha1.Workspace) bool { return ws.Spec.Owner != user }), nil
}

// storageUsed is the size of all the user's volumes: those of the workspaces, and the kept
// disks that none of them takes over.
func (h *Handler) storageUsed(workspaces []v1alpha1.Workspace, disks []v1alpha1.Disk) resource.Quantity {
	var total resource.Quantity
	add := func(size string) {
		// Only a profile that is gone leaves a workspace without a size.
		if q, err := resource.ParseQuantity(size); err == nil {
			total.Add(q)
		}
	}
	for _, ws := range workspaces {
		add(h.view(&ws).Storage)
	}
	for _, d := range disks {
		if !slices.ContainsFunc(workspaces, func(ws v1alpha1.Workspace) bool { return ws.Spec.RestoreVolumeUID == d.UID }) {
			add(d.Storage)
		}
	}
	return total
}

// checkTotal refuses a change from before to after that needs more storage than the limit
// leaves. Who is over it already, because it was lowered, may still do what needs no more.
func (h *Handler) checkTotal(u *v1alpha1.User, before, after []v1alpha1.Workspace) error {
	most := h.o.Config.UserLimits.Storage
	if most == "" {
		return nil
	}
	limit := resource.MustParse(most) // the configuration was checked
	had, has := h.storageUsed(before, u.Status.Disks), h.storageUsed(after, u.Status.Disks)
	switch {
	case has.Cmp(had) <= 0:
		return nil
	case len(u.Status.Disks) >= listedDisks:
		return forbidden("you have too many deleted sandboxes to count: delete some first")
	case has.Cmp(limit) > 0:
		return forbidden("your sandboxes, deleted ones included, would have %s of storage, more than the %s one user may have: delete some first", has.String(), most)
	}
	return nil
}

// checkNew refuses a sandbox that would take the user over a limit.
func (h *Handler) checkNew(ctx context.Context, u *v1alpha1.User, ws *v1alpha1.Workspace) error {
	limits := h.o.Config.UserLimits
	if limits.Sandboxes == nil && limits.Storage == "" {
		return nil
	}
	mine, err := h.owned(ctx, u.Spec.Name)
	if err != nil {
		return err
	}
	if n := limits.Sandboxes; n != nil && len(mine) >= *n {
		return forbidden("you have %d sandboxes, and one user may have %d: delete one first", len(mine), *n)
	}
	return h.checkTotal(u, mine, append(slices.Clone(mine), *ws))
}

// checkGrowth refuses a larger volume that would take the user over the limit.
func (h *Handler) checkGrowth(ctx context.Context, u *v1alpha1.User, name, storage string) error {
	u, err := h.freshUser(ctx, u)
	if err != nil {
		return err
	}
	mine, err := h.owned(ctx, u.Spec.Name)
	if err != nil {
		return err
	}
	grown := slices.Clone(mine)
	for i := range grown {
		if grown[i].Name == name {
			grown[i].Spec.Storage = storage
		}
	}
	return h.checkTotal(u, mine, grown)
}
