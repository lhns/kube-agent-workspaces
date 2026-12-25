// SPDX-License-Identifier: Apache-2.0

package render

import (
	"os"
	"path/filepath"
	"testing"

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
