// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// UserSpec names a signed-in user.
type UserSpec struct {
	// Name is the user name from the sign-in.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="name is immutable"
	Name string `json:"name"`
	// Budget is the most the user's models may cost per month, in dollars, across all their
	// workspaces. Empty means the installation's default.
	// +kubebuilder:validation:MaxLength=16
	// +kubebuilder:validation:Pattern=`^(0|[1-9][0-9]{0,8})(\.[0-9]{1,6})?$`
	// +kubebuilder:validation:XValidation:rule="self.matches('[1-9]')",message="budget must be positive"
	// +optional
	Budget string `json:"budget,omitempty"`
}

// UserStatus is what the controller observed about the home server.
type UserStatus struct {
	// +optional
	Phase Phase `json:"phase,omitempty"`
	// +optional
	Message string `json:"message,omitempty"`
	// Cost is this month's, across all the user's workspaces, as LiteLLM counts it.
	// +optional
	Cost *Cost `json:"cost,omitempty"`
	// Disks are kept from the user's deleted workspaces. The first 100 by name.
	// +kubebuilder:validation:MaxItems=100
	// +listType=atomic
	// +optional
	Disks []Disk `json:"disks,omitempty"`
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// Disk is a volume that stayed when its workspace was deleted.
type Disk struct {
	// Name is the workspace's.
	Name    string `json:"name"`
	Storage string `json:"storage"`
	// CreatedAt is the volume's.
	CreatedAt metav1.Time `json:"createdAt"`
	// UID is the volume's: a DiskDeletion names it.
	UID types.UID `json:"uid"`
	// DeletesAt is when it is deleted for good; absent if disks are kept for ever. For display
	// only: the controller goes by the volume's annotations.
	// +optional
	DeletesAt *metav1.Time `json:"deletesAt,omitempty"`
	// Repository is what its workspace had cloned, for a restore.
	// +optional
	Repository *Repository `json:"repository,omitempty"`
	// UseSetup is what its workspace last had, for a restore.
	// +optional
	UseSetup bool `json:"useSetup,omitempty"`
}

// User has a home server with its own network.
//
// The object's name is derived from spec.name, which CEL cannot check: the controller
// refuses any other. It is short enough for kube-vnet's pod label "net.<namespace>.home-<name>".
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="User",type=string,JSONPath=`.spec.name`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
// +kubebuilder:validation:XValidation:rule="self.metadata.name.matches('^[a-z0-9]([-a-z0-9]*[a-z0-9])?$') && size(self.metadata.name) <= 29",message="name must be a DNS label of at most 29 characters"
type User struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +required
	Spec   UserSpec   `json:"spec"`
	Status UserStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// UserList is a list of Users.
type UserList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []User `json:"items"`
}

func init() {
	SchemeBuilder.Register(&User{}, &UserList{})
}
