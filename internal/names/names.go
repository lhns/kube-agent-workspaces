// SPDX-License-Identifier: Apache-2.0

// Package names derives object names and labels from workspaces and users.
package names

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

const (
	prefix = "workspaces.lhns.github.io/"

	// LabelName and LabelRole are on every object; the chart's network policies select on the role.
	LabelName = prefix + "name"
	LabelRole = prefix + "role"
	// LabelUID ties a volume to the one workspace it belongs to.
	LabelUID = prefix + "uid"

	// LabelOwner is on a workspace's volume, with the owner's User object name, so that the
	// volume can be shown to them once the workspace is gone. Nothing selects pods by it.
	LabelOwner = prefix + "owner"

	AnnotationConfigHash = prefix + "config-hash"
	// AnnotationRepository and AnnotationRef keep on a volume what was cloned onto it, so that
	// a restored workspace has it too.
	AnnotationRepository = prefix + "repository"
	AnnotationRef        = prefix + "ref"
	// AnnotationKeptSince, -Until and -Days are on a volume no workspace uses: since when it is
	// kept, when it goes, and the setting that date was made with (ADR 0036). RFC 3339, UTC.
	// -Volume is the UID of the volume they were written on, which a copy of it doesn't have, and
	// -Grace is when the date was moved once because the controller had not been running.
	AnnotationKeptSince  = prefix + "kept-since"
	AnnotationKeptUntil  = prefix + "kept-until"
	AnnotationKeptDays   = prefix + "kept-days"
	AnnotationKeptVolume = prefix + "kept-volume"
	AnnotationKeptGrace  = prefix + "kept-grace"
	// AnnotationAccounts lists the owner's accounts on a sandbox's pod, which shows it to the
	// image as a file (ADR 0038).
	AnnotationAccounts = prefix + "accounts"

	// AnnotationProjects lists the projects asked for in the same way (ADR 0041).
	AnnotationProjects = prefix + "projects"

	// AnnotationSetup is the version of the owner's setup (ADR 0046): on the sandbox's ConfigMap
	// that holds it, and on its pod, so that a change arrives at once.
	AnnotationSetup = prefix + "setup"
	// AnnotationUseSetup is "true" on the volume of a sandbox that uses the setup, so that a
	// restored one does too.
	AnnotationUseSetup = prefix + "use-setup"

	RoleSandbox = "sandbox"
	RoleProxy   = "proxy"
	RoleHome    = "home"

	// LabelUser is on a home server's objects, with the User object's name. They have no
	// LabelName: that one belongs to workspaces.
	LabelUser = prefix + "user"

	homePrefix = "home-"
)

func Proxy(ws string) string    { return ws + "-proxy" }
func Git(ws string) string      { return ws + "-git" }
func Setup(ws string) string    { return ws + "-setup" }
func Volume(ws string) string   { return ws + "-home" }
func CASecret(ws string) string { return ws + "-proxy-ca" }

// DiskDeletion names the request to delete a volume, so that asking twice is one request.
func DiskDeletion(volumeUID string) string { return "disk-" + volumeUID }

// ExpiredDisk names the controller's own request for a volume kept long enough, so that a
// user's request for it is never lost in this one.
func ExpiredDisk(volumeUID string) string { return "expired-" + volumeUID }

// LLMSecret holds the value of the workspace's model key.
func LLMSecret(ws string) string { return ws + "-llm" }

// NetworkLLM is the kube-vnet network in which proxies and the controller reach LiteLLM.
const NetworkLLM = "litellm"

// NetworkLabel is the pod label that joins a kube-vnet network of the same namespace.
func NetworkLabel(network string) string { return "kube-vnet/net." + network }

// Check reports names that pass the CRD but not in this namespace: kube-vnet labels members
// with "kube-vnet.system/net.<namespace>.<network>", whose name part ends at 63 characters.
func Check(namespace, ws string) error {
	if n := len("net." + namespace + "." + Proxy(ws)); n > 63 {
		return fmt.Errorf("name is %d characters too long for namespace %s", n-63, namespace)
	}
	return nil
}

// User is the name of a user's User object: readable, and distinct by hash.
func User(name string) string {
	readable := strings.Trim(notLabel.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(readable) > 20 {
		readable = strings.TrimRight(readable[:20], "-")
	}
	if readable == "" {
		readable = "user"
	}
	sum := sha256.Sum256([]byte(name))
	return readable + "-" + hex.EncodeToString(sum[:4])
}

var notLabel = regexp.MustCompile(`[^a-z0-9]+`)

// RepositoryAnnotations are what a volume keeps of what was cloned onto it.
func RepositoryAnnotations(url, ref string) map[string]string {
	return map[string]string{AnnotationRepository: url, AnnotationRef: ref}
}

// Suffix ends the object names of a user's sandboxes, so that two users can use one name: the
// start of the hash that names their User.
func Suffix(owner string) string {
	sum := sha256.Sum256([]byte(owner))
	return "-" + hex.EncodeToString(sum[:suffixBytes])
}

const suffixBytes = 3

// Object names the Workspace that owner calls name (ADR 0026).
func Object(name, owner string) string { return name + Suffix(owner) }

// Plain is what owner calls the sandbox of an object: the object's name without their suffix.
// Objects from before suffixes, and those made with kubectl, have none to remove.
func Plain(object, owner string) string {
	if name, ok := strings.CutSuffix(object, Suffix(owner)); ok && name != "" {
		return name
	}
	return object
}

// Home names a user's home server, its volume, its ConfigMap and its network.
func Home(user string) string { return homePrefix + user }

// CheckHome is Check for the network of a user's home server.
func CheckHome(namespace, user string) error {
	if n := len("net." + namespace + "." + Home(user)); n > 63 {
		return fmt.Errorf("network label is %d characters too long for namespace %s", n-63, namespace)
	}
	return nil
}

var workspaceName = regexp.MustCompile(`^[a-z]([-a-z0-9]*[a-z0-9])?$`)

// maxObject is the CRD's limit of a workspace's name.
const maxObject = 32

// CheckWorkspace is what the CRD and Check demand of a new workspace's object name.
func CheckWorkspace(namespace, ws string) error {
	if err := checkLabel(ws, maxObject); err != nil {
		return err
	}
	return Check(namespace, ws)
}

// MaxName is the longest name a user may give a sandbox: the object's name adds the suffix, and
// has to pass the CRD and Check.
func MaxName(namespace string) int {
	// What Check leaves of the label's 63 characters.
	fits := 63 - len("net."+namespace+"."+Proxy(""))
	return max(0, min(maxObject, fits)-1-2*suffixBytes)
}

// CheckName is what a user's name of a new sandbox must be.
func CheckName(namespace, name string) error { return checkLabel(name, MaxName(namespace)) }

func checkLabel(name string, longest int) error {
	switch {
	case !workspaceName.MatchString(name) || len(name) > longest:
		return fmt.Errorf("name must be a DNS label starting with a letter, at most %d characters", longest)
	case strings.HasSuffix(name, "-proxy"):
		return fmt.Errorf("name must not end in -proxy")
	case strings.HasPrefix(name, homePrefix):
		return fmt.Errorf("name must not start with %s", homePrefix)
	}
	return nil
}

// ServerID is the session server's identity, in the format Paseo generates itself.
func ServerID(uid string) string {
	sum := sha256.Sum256([]byte(uid))
	return "srv_" + base64.RawURLEncoding.EncodeToString(sum[:9])
}

var repoDir = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,99}$`)

// Repository validates a clone URL and returns its host and the directory below /workspace.
func Repository(raw string) (host, dir string, err error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", "", fmt.Errorf("repository URL must be https://host/path without credentials")
	}
	dir = strings.TrimSuffix(path.Base(strings.TrimRight(u.Path, "/")), ".git")
	if !repoDir.MatchString(dir) {
		return "", "", fmt.Errorf("repository URL %q does not end in a usable directory name", raw)
	}
	return u.Hostname(), dir, nil
}

// AccountSecret holds the secret of an account; LLMAccountsSecret what a sandbox's keys of its
// owner's accounts start with.
func AccountSecret(account string) string { return "account-" + account }
func LLMAccountsSecret(ws string) string  { return ws + "-accounts" }
