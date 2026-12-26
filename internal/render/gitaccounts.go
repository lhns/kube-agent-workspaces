// SPDX-License-Identifier: Apache-2.0

package render

// What a sandbox gets of its chosen Git accounts (ADR 0035): the proxy puts the token of the
// server asked in place of a constant stand-in, on the paths of git and of the API only.

import (
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lhns/kube-agent-workspaces/internal/accounts"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

const (
	// GitPlaceholder stands for the token in every sandbox, whatever the server; no grant's or
	// account's stand-in is part of it or holds it.
	GitPlaceholder = "placeholder_git"
	// gitUserPlaceholder stands for the user name of a server that checks it.
	gitUserPlaceholder = "placeholder_user"
	// EnvGitAccounts switches the image's login for git on, whatever is chosen (image/kaw-git-credential).
	EnvGitAccounts = "KAW_GIT_ACCOUNTS"

	gitTokenDir  = "/git"
	gitConfigDir = "/etc/kaw/git"
)

// GitAccount is a Git account chosen for a workspace.
type GitAccount struct {
	ID   string
	Kind string
	// Server is the administrator's entry, or just the address.
	Server config.GitServer
	// Name and Email are for commits where the user set none; empty for a plain Git server.
	Name, Email string
}

// repositoryPaths are git's paths of the given endpoints, with min to max folders before them: a
// "*" of the proxy stands for one. Nothing under info/lfs matches, whose answers repeat the
// login they got.
func repositoryPaths(minFolders, maxFolders int, ends ...string) (paths []string) {
	for folders := minFolders; folders <= maxFolders; folders++ {
		for _, end := range ends {
			paths = append(paths, strings.Repeat("/*", folders)+"/"+end)
		}
	}
	return paths
}

var gitEnds = []string{"info/refs", "git-upload-pack", "git-receive-pack"}

// gitRule is one host of an account: the paths that get its token, and nothing else of it is
// opened.
type gitRule struct {
	host    string
	port    int
	methods []string
	paths   []string // none: all
}

var (
	gitMethods = []string{"GET", "POST"}
	apiMethods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"}
)

func (a GitAccount) rules() []gitRule {
	switch a.Kind {
	case accounts.GitHub:
		// Not codeload, raw and release-assets, which GitHub redirects to with signed addresses.
		return []gitRule{
			{"github.com", 443, gitMethods, repositoryPaths(2, 2, gitEnds...)},
			{"api.github.com", 443, apiMethods, nil},
		}
	case accounts.Forgejo:
		host, port := config.HostPort(a.Server.Name())
		// Of the API only repositories and who one is: not the user's tokens, keys and apps.
		// A pattern that ends in "/*" is the proxy's prefix.
		return []gitRule{{host, port, apiMethods, append(repositoryPaths(2, 2, gitEnds...), "/api/v1/repos/*", "/api/v1/user")}}
	}
	// Groups may be nested on other servers, as deep as a server is opened for reading.
	host, port := config.HostPort(a.Server.Name())
	return []gitRule{{host, port, gitMethods, repositoryPaths(1, 8, gitEnds...)}}
}

// secrets are the entries of the proxy's "secrets" for the account. The files are read anew
// within a second or two, so that a new token needs no restart.
func (a GitAccount) secrets() []m {
	var rules []m
	for _, r := range a.rules() {
		// Over plain HTTP the token would leave the proxy in clear text.
		rule := m{"host": r.host, "ports": []int{r.port}, "require_tls": true}
		if r.paths != nil {
			rule["paths"] = r.paths
		}
		rules = append(rules, rule)
	}
	entry := func(file, placeholder string) m {
		return m{
			"source":  m{"type": "file", "path": gitTokenDir + "/" + a.ID + "/" + file, "ttl": "1s", "failure_ttl": "1s"},
			"replace": m{"proxy_value": placeholder, "match_headers": []string{"Authorization"}},
			"rules":   rules,
		}
	}
	out := []m{entry("key", GitPlaceholder)}
	if a.Kind == accounts.PlainGit {
		out = append(out, entry("username", gitUserPlaceholder))
	}
	return out
}

// Git is the workspace's use of Git accounts: the sandbox is set up the same whatever is chosen,
// so that a choice needs no restart.
type Git struct {
	// Accounts are the chosen ones, at most one per server.
	Accounts []GitAccount
	// StandIns says that accounts are on here.
	StandIns bool
}

// gitEnv is what the sandbox and its clone have of it.
func (w Workspace) gitEnv() []corev1.EnvVar {
	if !w.Accounts.StandIns {
		return nil
	}
	env := []corev1.EnvVar{{Name: EnvGitAccounts, Value: "1"}}
	// A grant may bring a GitHub token of its own.
	if _, ok := config.GitHubTokenGrant(w.Grants); !ok {
		env = append(env, corev1.EnvVar{Name: "GH_TOKEN", Value: GitPlaceholder})
	}
	return env
}

// gitConfigValue quotes a value for a git config file.
var gitConfigValue = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

// GitConfigMap holds the names for commits of the chosen accounts, which /etc/gitconfig includes
// (image/Dockerfile). git takes each for repositories with a remote on its server, and the
// user's own config wins.
func (w Workspace) GitConfigMap() *corev1.ConfigMap {
	files := map[string]string{}
	var all strings.Builder
	for _, a := range w.Accounts.Accounts {
		server := a.Server.Name()
		if a.Email == "" {
			continue
		}
		file := strings.ReplaceAll(server, ":", "_")
		all.WriteString(`[includeIf "hasconfig:remote.*.url:https://` + server + "/**\"]\n\tpath = " + file + "\n")
		files[file] = "[user]\n\tname = \"" + gitConfigValue.Replace(a.Name) + "\"\n\temail = \"" + gitConfigValue.Replace(a.Email) + "\"\n"
	}
	// Submodules often name a server over SSH, which a sandbox has no way out for.
	var hosts []string
	for _, a := range w.Accounts.Accounts {
		hosts = append(hosts, a.Server.Name())
	}
	for _, g := range w.Git {
		hosts = append(hosts, g.Name())
	}
	for _, server := range hosts {
		// git's own config has github.com (image/Dockerfile); a port says nothing about SSH.
		if host, _ := config.HostPort(server); host != "github.com" {
			all.WriteString(`[url "https://` + server + `/"]` + "\n\tinsteadOf = git@" + host + ":\n\tinsteadOf = ssh://git@" + host + "/\n")
		}
	}
	files["config"] = all.String()
	return &corev1.ConfigMap{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
		ObjectMeta: w.meta(names.Git(w.Name), names.RoleSandbox),
		Data:       files,
	}
}
