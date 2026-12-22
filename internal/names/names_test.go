// SPDX-License-Identifier: Apache-2.0

package names

import (
	"regexp"
	"strings"
	"testing"
)

func TestServerID(t *testing.T) {
	a := ServerID("uid-a")
	if a != ServerID("uid-a") || a == ServerID("uid-b") || !regexp.MustCompile(`^srv_[A-Za-z0-9_-]{12}$`).MatchString(a) {
		t.Fatal(a)
	}
}

func TestCheck(t *testing.T) {
	long := strings.Repeat("a", 32)
	if err := Check(strings.Repeat("n", 20), long); err != nil {
		t.Error(err)
	}
	if err := Check(strings.Repeat("n", 21), long); err == nil {
		t.Error("accepted")
	}
}

func TestRepository(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/lhns/kube-vnet.git": "github.com kube-vnet",
		"https://git.example.com:8443/a/b/":     "git.example.com b",
		"http://github.com/a/b":                 "",
		"https://user:pw@github.com/a/b":        "",
		"ssh://git@github.com/a/b":              "",
		"https://github.com":                    "",
		"https://github.com/a/..":               "",
		"https://github.com/a/.git":             "",
		"https://github.com/a/-x":               "",
	} {
		host, dir, err := Repository(in)
		got := ""
		if err == nil {
			got = host + " " + dir
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
}

func TestUser(t *testing.T) {
	label := regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	seen := map[string]string{}
	for _, in := range []string{"alice", "Alice", "a.lice", "a_lice", "...", "ü", strings.Repeat("x", 253), "abcdefghijklmnopqrs.t", "alice@example.com"} {
		got := User(in)
		if !label.MatchString(got) || len(got) > 29 {
			t.Errorf("%q: %q", in, got)
		}
		if other, ok := seen[got]; ok {
			t.Errorf("%q and %q: %q", in, other, got)
		}
		seen[got] = in
	}
	if User("alice") != User("alice") || !strings.HasPrefix(User("A.Lice"), "a-lice-") || !strings.HasPrefix(User("..."), "user-") {
		t.Error(User("A.Lice"), User("..."))
	}
	long := User(strings.Repeat("x", 30))
	if err := CheckHome(strings.Repeat("n", 24), long); err != nil {
		t.Error(err)
	}
	if err := CheckHome(strings.Repeat("n", 25), long); err == nil {
		t.Error("accepted")
	}
}

func TestCheckWorkspace(t *testing.T) {
	for in, ok := range map[string]bool{
		"demo": true, "homely": true, "a-home": true,
		"": false, "1a": false, "A": false, "a.b": false, "a/b": false, "a-proxy": false, "home-x": false,
		strings.Repeat("a", 33): false,
	} {
		if err := CheckWorkspace("ns", in); (err == nil) != ok {
			t.Errorf("%q: %v", in, err)
		}
	}
}
