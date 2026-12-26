// SPDX-License-Identifier: Apache-2.0

package render

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lhns/kube-agent-workspaces/internal/config"
)

var (
	octo = GitAccount{ID: "a000000000001", Kind: "github", Server: config.GitServer{URL: "https://github.com"}, Name: `The "Octo" \ Cat`, Email: "7+octo@users.noreply.github.com"}
	ann  = GitAccount{ID: "a000000000002", Kind: "forgejo", Server: config.GitServer{URL: "https://git.example.org"}, Name: "Ann", Email: "ann@example.org"}
)

// withAccounts is a sandbox where Git accounts are on, with these chosen.
func withAccounts(accs ...GitAccount) Workspace {
	w := testWorkspace()
	w.Accounts = Git{StandIns: true, Accounts: accs}
	return w
}

// The sandbox is the same whatever is chosen, so that a choice needs no restart.
func TestGitAccountsKeepThePod(t *testing.T) {
	pod := func(w Workspace) string {
		b, err := json.Marshal(w.PodTemplate("10.0.0.9"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	none := pod(withAccounts())
	if two := pod(withAccounts(octo, ann)); two != none {
		t.Error("the sandbox changes with the choice")
	}
	env := envOf(withAccounts(ann).PodTemplate("10.0.0.9").Spec.Containers[0])
	if env["GH_TOKEN"] != "placeholder_git" || env[EnvGitAccounts] != "1" {
		t.Error(env)
	}
	if strings.Contains(none, "account-a0000") {
		t.Error("the sandbox mounts an account's Secret")
	}
	off := envOf(testWorkspace().PodTemplate("10.0.0.9").Spec.Containers[0])
	if off["GH_TOKEN"] != "" || off[EnvGitAccounts] != "" {
		t.Error("stand-ins without accounts", off)
	}
	// A grant's own GitHub token wins.
	w := withAccounts()
	w.Grants = []config.Grant{{Name: "gh", Hosts: []string{"api.github.com"}, Env: "GH_TOKEN", Header: "Authorization", Secret: &config.SecretRef{Name: "s", Key: "k"}}}
	if got := envOf(w.PodTemplate("10.0.0.9").Spec.Containers[0])["GH_TOKEN"]; got != "placeholder-gh" {
		t.Error(got)
	}
}

func TestGitAccountsProxy(t *testing.T) {
	w := withAccounts(octo, ann)
	tls := parsed(t, w.ConfigMap().Data[configFileTLS])
	var domains []string
	var rules []string
	for _, r := range tls.Transforms[0].Config.Rules {
		rules = append(rules, r.Host)
	}
	domains = tls.Transforms[0].Config.Domains
	// github.com is open already; the other server only by the account's rules.
	if !slices.Contains(domains, "github.com") || slices.Contains(domains, "git.example.org") || !slices.Contains(rules, "git.example.org") || slices.Contains(rules, "github.com") {
		t.Error(domains, rules)
	}
	file := w.ConfigMap().Data[configFileTLS]
	// Nothing under info/lfs gets a token, on no host but GitHub's API.
	for _, bad := range []string{"info/lfs", "/*/*/*/info/refs", "codeload"} {
		if strings.Contains(file, bad) {
			t.Error("the proxy's file holds", bad)
		}
	}
	for _, want := range []string{"/git/a000000000001/key", "/git/a000000000002/key", "/api/v1/repos/*", "require_tls: true"} {
		if !strings.Contains(file, want) {
			t.Error("the proxy's file misses", want)
		}
	}
	d := w.Deployment(1, "h").Spec.Template.Spec
	mounted := func(container int) (names []string) {
		for _, m := range d.Containers[container].VolumeMounts {
			names = append(names, m.MountPath)
		}
		return names
	}
	if !slices.Contains(mounted(0), "/git/a000000000001") || slices.ContainsFunc(mounted(1), func(p string) bool { return strings.HasPrefix(p, "/git") }) {
		t.Error("the tokens go to the proxy that opens TLS alone", mounted(0), mounted(1))
	}
	// A new token changes nothing; another account does.
	hash := func(w Workspace) string { return ConfigHash(w.ConfigMap().Data, nil, nil) }
	if hash(withAccounts(ann)) == hash(withAccounts(octo)) || hash(withAccounts(ann)) != hash(withAccounts(ann)) {
		t.Error("hash")
	}
}

// The names for commits, as git itself reads them.
func TestGitConfigMap(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	w := withAccounts(octo, ann)
	w.Git = []config.GitServer{{URL: "https://codeberg.org"}}
	dir := t.TempDir()
	for name, content := range w.GitConfigMap().Data {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	repo := filepath.Join(dir, "repo")
	git := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", args...)
		c.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+filepath.Join(dir, "config"))
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatal(args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", repo)
	for remote, want := range map[string]string{
		"https://github.com/a/b.git":    `The "Octo" \ Cat <7+octo@users.noreply.github.com>`,
		"https://git.example.org/ann/x": "Ann <ann@example.org>",
	} {
		git("-C", repo, "config", "remote.origin.url", remote)
		if got := git("-C", repo, "config", "user.name") + " <" + git("-C", repo, "config", "user.email") + ">"; got != want {
			t.Errorf("%s: %s", remote, got)
		}
	}
	// SSH forms of an account's or an opened server go over https.
	for from, want := range map[string]string{
		"git@git.example.org:ann/x.git": "https://git.example.org/ann/x.git",
		"ssh://git@codeberg.org/a/b":    "https://codeberg.org/a/b",
		"git@elsewhere.example.org:a/b": "git@elsewhere.example.org:a/b",
	} {
		if got := git("-C", repo, "ls-remote", "--get-url", from); got != want {
			t.Errorf("%s goes to %s", from, got)
		}
	}
}
