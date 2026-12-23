// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// DiskDeletionSpec names one kept volume of one user.
type DiskDeletionSpec struct {
	// User is the name of the User object whose disk it is.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=29
	User string `json:"user"`
	// Workspace is the name of the deleted workspace.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=32
	Workspace string `json:"workspace"`
	// VolumeUID is the UID of the volume, so that a later volume of that name stays.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:Type=string
	VolumeUID types.UID `json:"volumeUID"`
}

// DiskDeletion asks the controller to delete a kept volume. The gateway, which may only create
// these, has no rights on volumes. The controller checks everything again, and removes the
// request when the volume is gone or must stay.
//
// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="User",type=string,JSONPath=`.spec.user`
// +kubebuilder:printcolumn:name="Workspace",type=string,JSONPath=`.spec.workspace`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
type DiskDeletion struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +required
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec is immutable"
	Spec DiskDeletionSpec `json:"spec"`
}

// +kubebuilder:object:root=true

// DiskDeletionList is a list of DiskDeletions.
type DiskDeletionList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []DiskDeletion `json:"items"`
}

func init() {
	SchemeBuilder.Register(&DiskDeletion{}, &DiskDeletionList{})
}
