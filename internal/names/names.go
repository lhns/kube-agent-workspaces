// SPDX-License-Identifier: Apache-2.0

// Package names derives object names and labels from a workspace.
package names

import (
	"crypto/sha256"
	"encoding/base64"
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

	AnnotationConfigHash = prefix + "config-hash"

	RoleSandbox = "sandbox"
	RoleProxy   = "proxy"
)

func Proxy(ws string) string    { return ws + "-proxy" }
func Volume(ws string) string   { return ws + "-home" }
func CASecret(ws string) string { return ws + "-proxy-ca" }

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
