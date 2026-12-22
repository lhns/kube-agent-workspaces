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
