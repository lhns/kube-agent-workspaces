// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

// Disk is the wire format of docs/user-api.md.
type Disk struct {
	Name      string    `json:"name"`
	Storage   string    `json:"storage"`
	CreatedAt time.Time `json:"createdAt"`
	// DeletesAt is when it is deleted for good; absent if it stays.
	DeletesAt *time.Time `json:"deletesAt,omitempty"`
	// Repository is what was cloned onto it.
	Repository *Repository `json:"repository,omitempty"`
	// UseSetup is what a restore without useSetup gets.
	UseSetup bool `json:"useSetup"`
}

var (
	errNoDisk    = apiError{http.StatusNotFound, codeNotFound, "there is no such disk"}
	errDiskInUse = apiError{http.StatusConflict, codeConflict, "the disk is in use by its sandbox"}
)

// disks are the ones the controller listed on the user's User.
func disks(u *v1alpha1.User) any {
	out := []Disk{}
	for _, d := range u.Status.Disks {
		disk := Disk{Name: names.Plain(d.Name, u.Spec.Name), Storage: d.Storage, CreatedAt: d.CreatedAt.UTC(), UseSetup: d.UseSetup}
		if d.DeletesAt != nil {
			at := d.DeletesAt.UTC()
			disk.DeletesAt = &at
		}
		if r := d.Repository; r != nil {
			disk.Repository = &Repository{URL: r.URL, Ref: r.Ref}
		}
		out = append(out, disk)
	}
	// The list is in the order of the object names.
	slices.SortStableFunc(out, func(a, b Disk) int { return cmp.Compare(a.Name, b.Name) })
	return map[string]any{"disks": out}
}

// diskNamed is the index of the user's kept disk that they call name, or -1. Like find, it
// prefers the object name with their suffix. The list is the user's own.
func diskNamed(user string, disks []v1alpha1.Disk, name string) int {
	object := names.Object(name, user)
	if i := slices.IndexFunc(disks, func(d v1alpha1.Disk) bool { return d.Name == object }); i >= 0 {
		return i
	}
	return slices.IndexFunc(disks, func(d v1alpha1.Disk) bool { return d.Name == name && names.Plain(d.Name, user) == name })
}

// noDisk says why a name is not on the user's list.
func (h *Handler) noDisk(ctx context.Context, user, name string) error {
	ws, err := h.find(ctx, user, name)
	if err != nil {
		return err
	}
	if ws != nil {
		return errDiskInUse
	}
	return errNoDisk
}

// deleteDisk asks the controller to delete a disk of the user's list: the gateway has no rights
// on volumes (ADR 0020). Nothing of the request but the name is used.
func (h *Handler) deleteDisk(r *http.Request, u *v1alpha1.User, name string) (int, any, error) {
	if len(validation.IsDNS1123Label(name)) > 0 {
		return 0, nil, errNoDisk
	}
	i := diskNamed(u.Spec.Name, u.Status.Disks, name)
	if i < 0 {
		return 0, nil, h.noDisk(r.Context(), u.Spec.Name, name)
	}
	object, uid := u.Status.Disks[i].Name, u.Status.Disks[i].UID
	// The list may still have a disk that a restore is about to take over.
	ws := &v1alpha1.Workspace{}
	if err := h.o.Client.Get(r.Context(), client.ObjectKey{Namespace: h.o.Namespace, Name: object}, ws); client.IgnoreNotFound(err) != nil {
		return 0, nil, err
	} else if err == nil && ws.Spec.Owner == u.Spec.Name && ws.Spec.RestoreVolumeUID == uid {
		return 0, nil, errDiskInUse
	}
	err := h.o.Client.Create(r.Context(), &v1alpha1.DiskDeletion{
		ObjectMeta: metav1.ObjectMeta{Name: names.DiskDeletion(string(uid)), Namespace: h.o.Namespace},
		Spec:       v1alpha1.DiskDeletionSpec{User: u.Name, Workspace: object, VolumeUID: uid},
	})
	// Asked before.
	if apierrors.IsAlreadyExists(err) {
		err = nil
	}
	return http.StatusAccepted, map[string]string{}, err
}
