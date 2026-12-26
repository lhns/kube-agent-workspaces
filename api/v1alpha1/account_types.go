// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// ConditionRegistered says whether LiteLLM has an account's models.
const ConditionRegistered = "Registered"

// ConditionAccountsApplied says whether a running sandbox has the entries of its owner's
// accounts. False means it gets them at its next start.
const ConditionAccountsApplied = "AccountsApplied"

// AnnotationSecretVersion is the resource version of an account's Secret. The controller sets it
// when it writes the secret, since Secrets are not watched.
const AnnotationSecretVersion = "workspaces.lhns.github.io/secret-version"

// AnnotationSignedIn marks a Git account whose token came from signing in, not from pasting.
const AnnotationSignedIn = "workspaces.lhns.github.io/signed-in"

// AnnotationOmp marks an account made or changed since accounts can be offered in omp, so that a
// harness its user took away stays away. Accounts from before get omp where they have OpenCode.
const AnnotationOmp = "workspaces.lhns.github.io/omp"

// ConditionTokenRefused is set on a Git account while its server refuses the token.
const ConditionTokenRefused = "TokenRefused"

// AccountSpec is one subscription or API key of a user (ADR 0031), or an account on a Git server
// (ADR 0035). The secret is not in it: it is in the Secret "account-<name>".
// +kubebuilder:validation:XValidation:rule="self.provider in ['github', 'forgejo', 'git'] ? has(self.server) && !has(self.models) && !has(self.harnesses) : !has(self.server) && !has(self.commit) && has(self.models) && size(self.models) > 0",message="a Git account has a server and no models; another has models and no server"
type AccountSpec struct {
	// User is the name of the User object of the owner.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=63
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="user is immutable"
	User string `json:"user"`
	// +kubebuilder:validation:Enum=claude;anthropic;openai;deepseek;openrouter;github;forgejo;git
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="provider is immutable"
	Provider string `json:"provider"`
	// Label is what the user calls it.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	Label string `json:"label"`
	// Models are the vendor's names.
	// +kubebuilder:validation:MaxItems=10
	// +kubebuilder:validation:items:MaxLength=128
	// +kubebuilder:validation:items:Pattern=`^[A-Za-z0-9][A-Za-z0-9._:/-]*$`
	// +listType=set
	// +optional
	Models []string `json:"models,omitempty"`
	// Harnesses offer the account. With none it is stored and not offered.
	// +kubebuilder:validation:MaxItems=4
	// +kubebuilder:validation:items:Enum=claude;codex;opencode;omp
	// +listType=set
	// +optional
	Harnesses []string `json:"harnesses,omitempty"`
	// Server is where a Git account is: "https://HOST[:PORT]".
	// +kubebuilder:validation:MaxLength=261
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="server is immutable"
	// +optional
	Server string `json:"server,omitempty"`
	// Commit is the name and address commits get where the user set none.
	// +optional
	Commit *CommitIdentity `json:"commit,omitempty"`
}

// CommitIdentity is git's user.name and user.email.
type CommitIdentity struct {
	// +kubebuilder:validation:MaxLength=200
	Name string `json:"name"`
	// +kubebuilder:validation:MaxLength=320
	Email string `json:"email"`
}

// AccountStatus is what the controller observed.
type AccountStatus struct {
	// Phase is Pending until LiteLLM has the models, then Ready; Failed needs a person.
	// +kubebuilder:validation:Enum=Pending;Ready;Failed
	// +optional
	Phase string `json:"phase,omitempty"`
	// +optional
	Message string `json:"message,omitempty"`
	// Spend is what the account's calls cost since it was added, in dollars at the vendor's
	// list prices, across all sandboxes including deleted ones.
	// +optional
	Spend string `json:"spend,omitempty"`
	// DeletedSpend is the part of Spend from sandboxes whose key is gone.
	// +optional
	DeletedSpend string `json:"deletedSpend,omitempty"`
	// DeletedKeys marks the keys added to DeletedSpend that LiteLLM may still list, so that none
	// is added twice.
	// +listType=set
	// +optional
	DeletedKeys []string `json:"deletedKeys,omitempty"`
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// Phases of an account.
const (
	AccountPending = "Pending"
	AccountReady   = "Ready"
	AccountFailed  = "Failed"
)

// Account is a subscription or API key that all of a user's sandboxes may use through LiteLLM.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="User",type=string,JSONPath=`.spec.user`
// +kubebuilder:printcolumn:name="Provider",type=string,JSONPath=`.spec.provider`
// +kubebuilder:printcolumn:name="Label",type=string,JSONPath=`.spec.label`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
// +kubebuilder:validation:XValidation:rule="self.metadata.name.matches('^a[0-9a-f]{12}$')",message="name must be \"a\" and 12 hex digits"
type Account struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +required
	Spec   AccountSpec   `json:"spec"`
	Status AccountStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AccountList is a list of Accounts.
type AccountList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Account `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Account{}, &AccountList{})
}
