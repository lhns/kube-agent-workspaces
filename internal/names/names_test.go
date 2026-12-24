// SPDX-License-Identifier: Apache-2.0

package names

import (
	"regexp"
	"strconv"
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

func TestObjectAndPlain(t *testing.T) {
	a, b := Object("notes", "alice"), Object("notes", "bob")
	if a == b || !regexp.MustCompile(`^notes-[0-9a-f]{6}$`).MatchString(a) || !strings.HasPrefix(User("alice"), "alice-"+a[len("notes-"):]) {
		t.Fatal(a, b, User("alice"))
	}
	for object, want := range map[string]string{
		a:                     "notes",
		b:                     b, // another's suffix is part of the name
		"notes":               "notes",
		Suffix("alice"):       Suffix("alice"),
		Object(a, "alice"):    a, // trimmed once
		"x" + Suffix("alice"): "x",
	} {
		if got := Plain(object, "alice"); got != want {
			t.Errorf("%s: %q, want %q", object, got, want)
		}
	}
}

func TestCheckName(t *testing.T) {
	// The namespace's length decides once the object name would not fit kube-vnet's label.
	for namespace, max := range map[string]int{"ns": 25, "agent-workspaces": 25, strings.Repeat("n", 20): 25, strings.Repeat("n", 30): 15} {
		if got := MaxName(namespace); got != max {
			t.Errorf("%s: %d, want %d", namespace, got, max)
		}
		long := strings.Repeat("a", max)
		if err := CheckName(namespace, long); err != nil {
			t.Error(err)
		}
		if err := CheckWorkspace(namespace, Object(long, "alice")); err != nil {
			t.Error(err)
		}
		if err := CheckName(namespace, long+"a"); err == nil || !strings.Contains(err.Error(), strconv.Itoa(max)) {
			t.Error(namespace, err)
		}
	}
	for _, bad := range []string{"", "A", "1a", "a_b", "a-", "a-proxy", "home-a"} {
		if CheckName("ns", bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
