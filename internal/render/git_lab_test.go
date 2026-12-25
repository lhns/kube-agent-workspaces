// SPDX-License-Identifier: Apache-2.0

package render

import (
	"os"
	"path/filepath"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/lhns/kube-agent-workspaces/internal/config"
)

// The proxy's file for test/git-servers.sh, which tries it with the real iron-proxy.
func TestWriteGitLabConfig(t *testing.T) {
	dir := os.Getenv("KAW_LAB_DIR")
	if dir == "" {
		t.Skip("KAW_LAB_DIR not set")
	}
	ca, err := os.ReadFile(filepath.Join(dir, "git-ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	git := []config.GitServer{{URL: "https://git.lab:3443", Addresses: []string{os.Getenv("KAW_LAB_ADDRESS")}, CA: string(ca)}}
	for _, host := range []string{"codeberg.org", "flip.lab", "priv.lab", "loop.lab", "zero.lab", "meta.lab", "both.lab", "map6.lab", "nat64.lab", "nat64b.lab", "six0.lab", "six1.lab"} {
		git = append(git, config.GitServer{URL: "https://" + host})
	}
	for name, content := range ProxyConfigs(config.Profile{AllowedHosts: []string{"example.com"}}, nil, nil, git, nil) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// The proxy's files for test/git-accounts.sh, as a sandbox with three accounts gets them, and
// the git config of their names. leak.yaml is the control: the tokens on every path, to see
// that the test's LFS request would find a repeated one.
func TestWriteGitAccountsLabConfig(t *testing.T) {
	dir := os.Getenv("KAW_LAB_ACCOUNTS_DIR")
	if dir == "" {
		t.Skip("KAW_LAB_ACCOUNTS_DIR not set")
	}
	ca, err := os.ReadFile(filepath.Join(dir, "git-ca.crt"))
	if err != nil {
		t.Fatal(err)
	}
	server := func(url, address string) config.GitServer {
		return config.GitServer{URL: url, Addresses: []string{os.Getenv(address)}, CA: string(ca)}
	}
	listed := server("https://github.com", "KAW_LAB_GITHUB")
	listed.Addresses = append(listed.Addresses, os.Getenv("KAW_LAB_FOREIGN"))
	w := testWorkspace()
	w.Profile, w.Grants = config.Profile{AllowedHosts: []string{"github.com", "api.github.com", "foreign.lab"}}, nil
	w.Accounts = Git{StandIns: true, Accounts: []GitAccount{
		// Listed only so that the proxy may reach the stand-ins' private addresses, the other
		// host's among them.
		{ID: "a000000000001", Kind: "github", Server: listed, Name: `The "Octo" \ Cat`, Email: "7+octo@users.noreply.github.com"},
		{ID: "a000000000002", Kind: "forgejo", Server: server("https://git.lab:3443", "KAW_LAB_FORGEJO"), Name: "Ann", Email: "ann@example.org"},
		{ID: "a000000000003", Kind: "git", Server: server("https://plain.lab:3443", "KAW_LAB_PLAIN")},
	}}
	files := ProxyConfigs(w.Profile, nil, nil, nil, w.Accounts.Accounts)
	leak := map[string]any{}
	if err := yaml.Unmarshal([]byte(files[configFileTLS]), &leak); err != nil {
		t.Fatal(err)
	}
	for _, tr := range leak["transforms"].([]any) {
		tr := tr.(map[string]any)
		conf := tr["config"].(map[string]any)
		if tr["name"] == "allowlist" {
			delete(conf, "rules")
			conf["domains"] = []string{"git.lab"}
			continue
		}
		for _, s := range conf["secrets"].([]any) {
			for _, r := range s.(map[string]any)["rules"].([]any) {
				delete(r.(map[string]any), "paths")
			}
		}
	}
	files["leak.yaml"] = marshal(leak)
	for name, content := range w.GitConfigMap().Data {
		files["gitcfg/"+name] = content
	}
	if err := os.MkdirAll(filepath.Join(dir, "gitcfg"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
