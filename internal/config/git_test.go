// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"
)

func TestGitServerName(t *testing.T) {
	c := &Config{
		Home: Home{PublicHost: "agents.example.com"},
		GitServers: []GitServer{
			{URL: "https://git.lan:3443", Addresses: []string{"192.168.1.2"}},
			{URL: "https://forgejo.tools.svc", Addresses: []string{"10.0.0.5"}},
		},
	}
	for in, want := range map[string]string{
		"codeberg.org": "codeberg.org", "Codeberg.ORG": "codeberg.org", "codeberg.org:443": "codeberg.org",
		"a.b.c.example.io": "a.b.c.example.io", "git.lan:3443": "git.lan:3443", "forgejo.tools.svc": "forgejo.tools.svc",
	} {
		if got, err := c.GitServerName(in); err != nil || got != want {
			t.Errorf("%s: %q %v", in, got, err)
		}
	}
	for _, in := range []string{
		"", "localhost", "intranet", "10.0.0.1", "127.1", "1.1.1.1", "0x7f.0.0.0x1", "[::1]", "::1", "host.local",
		"x.internal", "a.ns.svc", "a.ns.svc.cluster.local", "a.ns.svc.example", "*.example.com", "*", "example.com.",
		"a_b.example.com", "git@github.com", "ssh://github.com", "https://codeberg.org", "codeberg.org/owner",
		"codeberg.org:8443", "codeberg.org:0", "codeberg.org:0443", "codeberg.org:99999", "git.lan:22",
		"agents.example.com", "AGENTS.example.com", "agents.example.com:443", "agents.example.com.",
		"a b.example.com", "example.com\nfoo.com", "example.com,evil.com",
	} {
		if got, err := c.GitServerName(in); err == nil {
			t.Errorf("%q was accepted as %q", in, got)
		}
	}
}

func TestGitRepository(t *testing.T) {
	c := &Config{Home: Home{PublicHost: "agents.example.com"}}
	if u, server, err := c.GitRepository("https://Codeberg.org:443/a/b.git"); err != nil || server != "codeberg.org" || u.Path != "/a/b.git" {
		t.Error(server, err)
	}
	for _, in := range []string{
		"", "codeberg.org/a/b", "http://codeberg.org/a/b", "ssh://codeberg.org/a/b", "git@codeberg.org:a/b.git",
		"https://token@codeberg.org/a/b", "https://codeberg.org", "https://codeberg.org/", "https://codeberg.org/a/b?x=1",
		"https://codeberg.org/a/b#x", "https://127.0.0.1/a/b", "https://[::1]/a/b", "https://localhost/a/b",
		"https://agents.example.com/a/b", "https://codeberg.org:8443/a/b",
	} {
		if _, server, err := c.GitRepository(in); err == nil {
			t.Errorf("%q was accepted on %q", in, server)
		}
	}
}

func TestListedGitServers(t *testing.T) {
	base := "profiles: {default: {image: i}}\ngitServers:\n"
	ok := base + "- {url: 'https://git.example.org', addresses: ['192.168.1.2', 'fd00::2']}\n- {url: 'https://git.example.org:8443', addresses: ['192.168.1.2']}\n"
	if _, err := Parse([]byte(ok)); err != nil {
		t.Fatal(err)
	}
	for entry, want := range map[string]string{
		"{url: 'http://git.example.org'}":                                      "url must be",
		"{url: 'https://192.168.1.2'}":                                         "url must be",
		"{url: 'https://git.example.org/path'}":                                "url must be",
		"{url: 'https://git.example.org/'}":                                    "url must be",
		"{url: 'https://user@git.example.org'}":                                "url must be",
		"{url: 'https://*.example.org'}":                                       "url must be",
		"{url: 'https://github.com'}":                                          "github.com can't be listed",
		"{url: 'https://GitHub.com:443'}":                                      "github.com can't be listed",
		"{url: 'https://git.example.org', addresses: ['10.0.0.0/8']}":          "not an IP address",
		"{url: 'https://git.example.org', addresses: ['example.com']}":         "not an IP address",
		"{url: 'https://git.example.org:8443'}":                                "needs addresses",
		"{url: 'https://git.example.org', ca: 'nope'}":                         "no certificate",
		"{url: 'https://git.example.org'}\n- {url: 'https://GIT.example.org'}": "listed twice",
	} {
		if _, err := Parse([]byte(base + "- " + entry + "\n")); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", entry, err)
		}
	}
}
