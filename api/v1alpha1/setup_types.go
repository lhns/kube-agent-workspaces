// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// SetupFile is a file, program or link of a user's setup.
type SetupFile struct {
	// Content of a file, possibly empty. Bytes, because text takes up to six times its size as
	// JSON in the cluster's store.
	// +optional
	Content []byte `json:"content,omitempty"`
	// Link is the other place of the home that this one leads to, instead of content.
	// +kubebuilder:validation:MaxLength=200
	// +optional
	Link string `json:"link,omitempty"`
	// +optional
	Executable bool `json:"executable,omitempty"`
	// +optional
	ChangedAt *metav1.Time `json:"changedAt,omitempty"`
}

// SetupScript installs programs and sets what a program keeps in a file of its own.
type SetupScript struct {
	// +optional
	Content []byte `json:"content,omitempty"`
	// +optional
	ChangedAt *metav1.Time `json:"changedAt,omitempty"`
}

// SetupSpec is what a user wants in the home of their sandboxes.
type SetupSpec struct {
	// Files by their path below the home.
	// +kubebuilder:validation:MaxProperties=200
	// +optional
	Files map[string]SetupFile `json:"files,omitempty"`
	// +optional
	Script *SetupScript `json:"script,omitempty"`
}

// Setup is a user's own files and script (ADR 0046). It has its User's name and is owned by it.
// Only the user API writes it. An object of its own, because a User is written with every change
// of the costs, and also holds the budget.
//
// +kubebuilder:object:root=true
// +kubebuilder:resource:scope=Namespaced
type Setup struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +required
	Spec SetupSpec `json:"spec"`
}

// +kubebuilder:object:root=true

// SetupList is a list of Setups.
type SetupList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Setup `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Setup{}, &SetupList{})
}
