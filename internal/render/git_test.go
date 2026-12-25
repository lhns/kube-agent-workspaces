// SPDX-License-Identifier: Apache-2.0

package render

import (
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"

	"github.com/lhns/kube-agent-workspaces/internal/config"
)

type proxyConfig struct {
	Proxy struct {
		Deny []string `json:"upstream_deny_cidrs"`
	} `json:"proxy"`
	Transforms []struct {
		Name   string `json:"name"`
		Config struct {
			Domains []string `json:"domains"`
			Rules   []struct {
				Host    string   `json:"host"`
				Ports   []int    `json:"ports"`
				Methods []string `json:"methods"`
				Paths   []string `json:"paths"`
			} `json:"rules"`
			Secrets []any `json:"secrets"`
		} `json:"config"`
	} `json:"transforms"`
}

func parsed(t *testing.T, file string) (c proxyConfig) {
	t.Helper()
	if err := yaml.Unmarshal([]byte(file), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestOpenedGitServers(t *testing.T) {
	w := testWorkspace()
	plain := ProxyConfigs(w.Profile, w.Grants, nil, nil, nil)
	w.Git = []config.GitServer{{URL: "https://codeberg.org"}}
	files := w.ConfigMap().Data
	tls := parsed(t, files[configFileTLS])
	allow := tls.Transforms[0].Config
	if slices.Contains(allow.Domains, "codeberg.org") {
		t.Error("an opened host is allowed with every path and port")
	}
	var mine int
	for _, r := range allow.Rules {
		if r.Host != "codeberg.org" {
			continue
		}
		mine++
		if !slices.Equal(r.Ports, []int{443}) {
			t.Errorf("ports: %v", r.Ports)
		}
		if slices.Equal(r.Methods, []string{"CONNECT"}) {
			continue
		}
		if !slices.Equal(r.Methods, []string{"GET", "POST"}) || len(r.Paths) != 16 {
			t.Errorf("%v %d paths", r.Methods, len(r.Paths))
		}
		for _, p := range r.Paths {
			if !strings.HasSuffix(p, "/info/refs") && !strings.HasSuffix(p, "/git-upload-pack") {
				t.Errorf("open for more than reading: %s", p)
			}
		}
	}
	if mine != 2 {
		t.Errorf("%d rules", mine)
	}
	// No secret ever goes to an opened server.
	if before, after := len(parsed(t, plain[configFileTLS]).Transforms), len(tls.Transforms); before != after {
		t.Error("transforms were added")
	}
	for _, tr := range tls.Transforms {
		if strings.Contains(string(mustYAML(tr.Config.Secrets)), "codeberg.org") {
			t.Error("a secret goes to the opened server")
		}
	}
	// The other proxy opens nothing, and private networks stay shut.
	if files[configFileSNI] != plain[configFileSNI] {
		t.Error("the SNI proxy changed")
	}
	if !slices.Equal(tls.Proxy.Deny, denyCIDRs) {
		t.Errorf("deny: %v", tls.Proxy.Deny)
	}
	for _, c := range []string{"0.0.0.0/8", "64:ff9b::/96", "::/128"} {
		if !slices.Contains(tls.Proxy.Deny, c) || !slices.Contains(parsed(t, files[configFileSNI]).Proxy.Deny, c) {
			t.Errorf("%s is not refused", c)
		}
	}
	if _, ok := files[gitCAFile]; ok {
		t.Error("a CA without a listed server")
	}
	if ConfigHash(files, nil, nil) == ConfigHash(plain, nil, nil) {
		t.Error("opening a server does not replace the proxy")
	}
	// The sandbox stays as it is: only its proxy is replaced.
	without := testWorkspace()
	if a, b := string(mustYAML(w.PodTemplate("10.0.0.9"))), string(mustYAML(without.PodTemplate("10.0.0.9"))); a != b {
		t.Error("the sandbox's pod changes with the servers opened")
	}
}

func TestListedPrivateGitServer(t *testing.T) {
	w := testWorkspace()
	g := config.GitServer{URL: "https://git.lan:3443", Addresses: []string{"192.168.1.20"}, CA: "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"}
	w.Git = []config.GitServer{g}
	files := w.ConfigMap().Data
	tls := parsed(t, files[configFileTLS])
	for _, r := range tls.Transforms[0].Config.Rules {
		if r.Host == "git.lan" && !slices.Equal(r.Ports, []int{3443}) {
			t.Errorf("ports: %v", r.Ports)
		}
	}
	deny := strings.Join(tls.Proxy.Deny, " ")
	for _, still := range []string{"10.0.0.0/8", "127.0.0.0/8", "169.254.0.0/16", "192.168.1.21/32"} {
		if !strings.Contains(deny, still) {
			t.Errorf("%s opened: %s", still, deny)
		}
	}
	if strings.Contains(deny, "192.168.0.0/16") || strings.Contains(deny, "192.168.1.20/32") {
		t.Errorf("the listed address is refused: %s", deny)
	}
	if !slices.Equal(parsed(t, files[configFileSNI]).Proxy.Deny, denyCIDRs) {
		t.Error("the SNI proxy reaches the listed address")
	}
	if !strings.Contains(files[gitCAFile], "AAAA") {
		t.Fatal("no CA")
	}
	other := g
	other.CA = strings.Replace(g.CA, "AAAA", "BBBB", 1)
	w.Git = []config.GitServer{other}
	if ConfigHash(w.ConfigMap().Data, nil, nil) == ConfigHash(files, nil, nil) {
		t.Error("another CA does not replace the proxy")
	}
	d := w.Deployment(1, "h")
	tlsC, sni := d.Spec.Template.Spec.Containers[0], d.Spec.Template.Spec.Containers[1]
	has := func(c corev1.Container) bool {
		return slices.ContainsFunc(c.Env, func(e corev1.EnvVar) bool { return e.Name == "SSL_CERT_DIR" })
	}
	if !has(tlsC) || has(sni) {
		t.Error("only the proxy that opens TLS trusts the CA")
	}
}

func mustYAML(v any) []byte {
	b, err := yaml.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
