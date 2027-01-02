// SPDX-License-Identifier: Apache-2.0

package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

// PowerState says whether a workspace should run.
// +kubebuilder:validation:Enum=On;Off
type PowerState string

const (
	PowerOn  PowerState = "On"
	PowerOff PowerState = "Off"
)

// Phase summarizes what a workspace is doing.
// +kubebuilder:validation:Enum=Off;Starting;Running;Stopping;Error
type Phase string

const (
	PhaseOff      Phase = "Off"
	PhaseStarting Phase = "Starting"
	PhaseRunning  Phase = "Running"
	PhaseStopping Phase = "Stopping"
	PhaseError    Phase = "Error"
)

// ConditionReady is true while the session server and its proxy are ready.
const ConditionReady = "Ready"

// ConditionModelsReady is true while the workspace's model key is registered. It exists only
// with LiteLLM, and the workspace runs without it.
const ConditionModelsReady = "ModelsReady"

// ConditionRepositoryCloned says whether the last start found or made the repository's folder.
// It exists only for a workspace with a repository.
const ConditionRepositoryCloned = "RepositoryCloned"

// ConditionProjectsFollowed is False while projects are asked for and the running sandbox can't
// make them: it is from before they could be (reason RestartNeeded), or its image can't
// (ImageUnable). Otherwise it is absent.
const ConditionProjectsFollowed = "ProjectsFollowed"

// ConditionSecondUI is False (reason RestartNeeded) while the running sandbox is from before the
// second interface was on for it. Otherwise it is absent.
const ConditionSecondUI = "SecondUI"

// ConditionSetupFollowed is False while the sandbox is to have the setup and the running one
// can't: it is from before (reason RestartNeeded), or its image can't (ImageUnable).
const ConditionSetupFollowed = "SetupFollowed"

// ConditionMemoryRestart is True while the sandbox's pod says that its last end was for lack of
// memory. It changed last when that happened.
const ConditionMemoryRestart = "MemoryRestart"

const (
	ReasonRestartNeeded = "RestartNeeded"
	ReasonImageUnable   = "ImageUnable"
)

// Cost is what has been spent on models and may be spent, in dollars.
type Cost struct {
	Spend  string `json:"spend"`
	Budget string `json:"budget"`
}

// Repository is cloned once into /workspace.
type Repository struct {
	// URL of the repository, https only, without credentials.
	// +kubebuilder:validation:MaxLength=2048
	// +kubebuilder:validation:Pattern=`^https://[^\s@?#]+$`
	URL string `json:"url"`
	// Ref is a branch, tag or commit. Empty means the default branch.
	// +kubebuilder:validation:MaxLength=255
	// +kubebuilder:validation:Pattern=`^[^-\s][^\s]*$`
	// +optional
	Ref string `json:"ref,omitempty"`
}

// ProjectKind says where a project's folder comes from.
// +kubebuilder:validation:Enum=folder;clone;existing
type ProjectKind string

const (
	ProjectFolder   ProjectKind = "folder"
	ProjectClone    ProjectKind = "clone"
	ProjectExisting ProjectKind = "existing"
)

// Project is a project asked for in the sandbox, which makes it once and adds it to every
// session server it runs (ADR 0041). The gateway writes it; it goes when the user takes it off
// the list, and the project itself stays then.
// +kubebuilder:validation:XValidation:rule="self.kind != 'clone' || has(self.url)",message="a clone needs a url"
type Project struct {
	// +kubebuilder:validation:Pattern=`^p[0-9a-f]{12}$`
	ID   string      `json:"id"`
	Kind ProjectKind `json:"kind"`
	// Name is what the project is called.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=100
	Name string `json:"name"`
	// Folder is its folder directly below /workspace.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=100
	// +kubebuilder:validation:Pattern=`^[^/\\\x00-\x1f\x7f]+$`
	// +kubebuilder:validation:XValidation:rule="self != '.' && self != '..'",message="folder must be below /workspace"
	Folder string `json:"folder"`
	// URL is cloned, https only, without credentials. It stays with a clone that failed and then
	// took the folder that was there.
	// +kubebuilder:validation:MaxLength=2048
	// +kubebuilder:validation:Pattern=`^https://[^\s@?#]+$`
	// +optional
	URL string `json:"url,omitempty"`
	// Branch to switch to; empty means the repository's default one.
	// +kubebuilder:validation:MaxLength=255
	// +kubebuilder:validation:Pattern=`^[^-\s][^\s]*$`
	// +optional
	Branch string `json:"branch,omitempty"`
	// Attempt counts up with every retry.
	// +kubebuilder:validation:Minimum=1
	Attempt int32 `json:"attempt"`
	// AccessChanged: what the sandbox may reach was changed with it, so its new proxy may not be
	// there yet when it is tried.
	// +optional
	AccessChanged bool        `json:"accessChanged,omitempty"`
	CreatedAt     metav1.Time `json:"createdAt"`
}

// WorkspaceSpec is what a user asks for.
type WorkspaceSpec struct {
	// Owner is the user the workspace belongs to.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="owner is immutable"
	Owner string `json:"owner"`
	// Profile names an entry in the controller's configuration.
	// +kubebuilder:default=default
	// +kubebuilder:validation:MinLength=1
	Profile string `json:"profile,omitempty"`
	// Repository is optional and immutable.
	// +optional
	Repository *Repository `json:"repository,omitempty"`
	// RestoreVolumeUID is the UID of a kept volume of this name that the workspace takes over
	// instead of getting an empty one. Immutable.
	// +kubebuilder:validation:Type=string
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	// +optional
	RestoreVolumeUID types.UID `json:"restoreVolumeUID,omitempty"`
	// Storage is the volume size, for example 10Gi. It can only grow. Empty means the profile's default.
	// +kubebuilder:validation:MaxLength=32
	// +kubebuilder:validation:Pattern=`^[0-9]+(\.[0-9]+)?(Ki|Mi|Gi|Ti|Pi|Ei|k|M|G|T|P|E)?$`
	// +optional
	Storage string `json:"storage,omitempty"`
	// Grants are names of entries in the controller's configuration.
	// +listType=set
	// +kubebuilder:validation:MaxItems=32
	// +optional
	Grants []string `json:"grants,omitempty"`
	// GitServers are hosts opened for reading with git, on port 443, such as codeberg.org; one
	// that the administrator lists on another port has that port. Only the user API sets it
	// (ADR 0035).
	// +listType=set
	// +kubebuilder:validation:MaxItems=20
	// +kubebuilder:validation:items:MaxLength=259
	// +kubebuilder:validation:items:Pattern=`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]([a-z0-9-]*[a-z0-9])?(:[0-9]{1,5})?$`
	// +optional
	GitServers []string `json:"gitServers,omitempty"`
	// GitAccounts are the Git accounts of the owner that the sandbox uses, at most one per
	// server (ADR 0035).
	// +kubebuilder:validation:MaxItems=8
	// +kubebuilder:validation:items:Pattern=`^a[0-9a-f]{12}$`
	// +listType=set
	// +optional
	GitAccounts []string `json:"gitAccounts,omitempty"`
	// Projects are those asked for and not yet taken off the list, in the order they are made.
	// Only the user API sets it (ADR 0041).
	// +listType=map
	// +listMapKey=id
	// +kubebuilder:validation:MaxItems=20
	// +optional
	Projects []Project `json:"projects,omitempty"`
	// Budget is the most the workspace's models may cost over its life, in dollars. Empty means
	// the installation's default.
	// +kubebuilder:validation:MaxLength=16
	// +kubebuilder:validation:Pattern=`^(0|[1-9][0-9]{0,8})(\.[0-9]{1,6})?$`
	// +kubebuilder:validation:XValidation:rule="self.matches('[1-9]')",message="budget must be positive"
	// +optional
	Budget string `json:"budget,omitempty"`
	// UseSetup puts the owner's setup into the home (ADR 0046). Absent means off, so that
	// sandboxes from before stay as they are: there is no default, which would reach them.
	// +optional
	UseSetup bool `json:"useSetup,omitempty"`
	// +kubebuilder:default=On
	PowerState PowerState `json:"powerState,omitempty"`
}

// WorkspaceStatus is what the controller observed.
type WorkspaceStatus struct {
	// +optional
	Phase Phase `json:"phase,omitempty"`
	// +optional
	Message string `json:"message,omitempty"`
	// URL of the session server inside the cluster.
	// +optional
	URL string `json:"url,omitempty"`
	// ServerID is the session server's stable identity.
	// +optional
	ServerID string `json:"serverID,omitempty"`
	// +optional
	PodName string `json:"podName,omitempty"`
	// +optional
	Cost *Cost `json:"cost,omitempty"`
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// Workspace is a long-lived sandbox with its own proxy and volume.
//
// The length limit keeps derived names and labels valid, among them kube-vnet's pod label
// "net.<namespace>.<name>-proxy" for namespaces of up to 20 characters; the controller
// checks the exact limit. "-proxy" names would collide with another workspace's Service,
// "home-" names with a user's home server.
//
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:shortName=ws,scope=Namespaced
// +kubebuilder:printcolumn:name="Owner",type=string,JSONPath=`.spec.owner`
// +kubebuilder:printcolumn:name="Profile",type=string,JSONPath=`.spec.profile`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`
// +kubebuilder:validation:XValidation:rule="self.metadata.name.matches('^[a-z]([-a-z0-9]*[a-z0-9])?$') && size(self.metadata.name) <= 32",message="name must be a DNS label starting with a letter, at most 32 characters"
// +kubebuilder:validation:XValidation:rule="!self.metadata.name.endsWith('-proxy')",message="name must not end in -proxy"
// +kubebuilder:validation:XValidation:rule="!self.metadata.name.startsWith('home-')",message="name must not start with home-"
// +kubebuilder:validation:XValidation:rule="has(self.spec.repository) == has(oldSelf.spec.repository) && (!has(self.spec.repository) || self.spec.repository == oldSelf.spec.repository)",message="repository is immutable"
// +kubebuilder:validation:XValidation:rule="has(self.spec.restoreVolumeUID) == has(oldSelf.spec.restoreVolumeUID) && (!has(self.spec.restoreVolumeUID) || self.spec.restoreVolumeUID == oldSelf.spec.restoreVolumeUID)",message="restoreVolumeUID is immutable"
// +kubebuilder:validation:XValidation:rule="!has(oldSelf.spec.storage) || (has(self.spec.storage) && quantity(self.spec.storage).compareTo(quantity(oldSelf.spec.storage)) >= 0)",message="storage can only grow"
type Workspace struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	// +required
	Spec   WorkspaceSpec   `json:"spec"`
	Status WorkspaceStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// WorkspaceList is a list of Workspaces.
type WorkspaceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Workspace `json:"items"`
}

func init() {
	SchemeBuilder.Register(&Workspace{}, &WorkspaceList{})
}
