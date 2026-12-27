// SPDX-License-Identifier: Apache-2.0

package config

import (
	"strings"
	"testing"
)

func TestSecondUIHosts(t *testing.T) {
	parse := func(host, boxes, web string) error {
		_, err := Parse([]byte("profiles: {default: {image: i}}\nhome: {publicHost: kaw.example.com}\n" +
			`secondUI: {host: "` + host + `", boxesHost: "` + boxes + `", web: "` + web + `"}`))
		return err
	}
	const web = "http://web:8080"
	for _, ok := range [][2]string{{"app.example.com", "boxes.example.com"}, {"app.example.com:8443", "boxes.example.com:8443"}} {
		if err := parse(ok[0], ok[1], web); err != nil {
			t.Error(ok, err)
		}
	}
	for _, c := range []struct{ host, boxes, web, want string }{
		{"", "boxes.example.com", web, "not a host name"},
		{"app.example.com", "", web, "not a host name"},
		{"https://app.example.com", "boxes.example.com", web, "not a host name"},
		{"App.example.com", "boxes.example.com", web, "not a host name"},
		{"app.example.com", "boxes.example.com:443", web, "not a host name"},
		{"app.example.com", "boxes.example.com/a", web, "not a host name"},
		{"app.example.com", "app.example.com", web, "must differ"},
		{"kaw.example.com", "boxes.example.com", web, "must differ"},
		{"app.example.com", "kaw.example.com", web, "must differ"},
		{"app.example.com", "boxes.example.com", "", "not an address"},
		{"app.example.com", "boxes.example.com", "web:8080", "not an address"},
		{"app.example.com", "boxes.example.com", "ftp://web", "not an address"},
	} {
		if err := parse(c.host, c.boxes, c.web); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Error(c, err)
		}
	}
}
