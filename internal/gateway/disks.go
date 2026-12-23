// SPDX-License-Identifier: Apache-2.0

package gateway

import (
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
	// Repository is what was cloned onto it.
	Repository *Repository `json:"repository,omitempty"`
}

var errNoDisk = apiError{http.StatusNotFound, codeNotFound, "there is no such disk"}

// disks are the ones the controller listed on the user's User.
func disks(u *v1alpha1.User) any {
	out := []Disk{}
	for _, d := range u.Status.Disks {
		disk := Disk{Name: d.Name, Storage: d.Storage, CreatedAt: d.CreatedAt.UTC()}
		if r := d.Repository; r != nil {
			disk.Repository = &Repository{URL: r.URL, Ref: r.Ref}
		}
		out = append(out, disk)
	}
	return map[string]any{"disks": out}
}

// noDisk says why a name is not on the user's list.
func (h *Handler) noDisk(ctx context.Context, user, name string) error {
	ws := &v1alpha1.Workspace{}
	err := h.o.Client.Get(ctx, client.ObjectKey{Namespace: h.o.Namespace, Name: name}, ws)
	if err == nil && ws.Spec.Owner == user {
		return apiError{http.StatusConflict, codeConflict, "the disk is in use by its sandbox"}
	}
	if err != nil && !apierrors.IsNotFound(err) {
		return err
	}
	return errNoDisk
}

// deleteDisk asks the controller to delete a disk of the user's list: the gateway has no rights
// on volumes (ADR 0020). Nothing of the request but the name is used.
func (h *Handler) deleteDisk(r *http.Request, u *v1alpha1.User, name string) (int, any, error) {
	if len(validation.IsDNS1123Label(name)) > 0 {
		return 0, nil, errNoDisk
	}
	i := slices.IndexFunc(u.Status.Disks, func(d v1alpha1.Disk) bool { return d.Name == name })
	if i < 0 {
		return 0, nil, h.noDisk(r.Context(), u.Spec.Name, name)
	}
	uid := u.Status.Disks[i].UID
	err := h.o.Client.Create(r.Context(), &v1alpha1.DiskDeletion{
		ObjectMeta: metav1.ObjectMeta{Name: names.DiskDeletion(string(uid)), Namespace: h.o.Namespace},
		Spec:       v1alpha1.DiskDeletionSpec{User: u.Name, Workspace: name, VolumeUID: uid},
	})
	// Asked before.
	if apierrors.IsAlreadyExists(err) {
		err = nil
	}
	return http.StatusAccepted, map[string]string{}, err
}
