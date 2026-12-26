// SPDX-License-Identifier: Apache-2.0

package render

import (
	"encoding/json"
	"math/big"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/lhns/kube-agent-workspaces/internal/config"
)

// size is the number of addresses in a range.
func size(p netip.Prefix) *big.Int {
	return new(big.Int).Lsh(big.NewInt(1), uint(p.Addr().BitLen()-p.Bits()))
}

// The ranges left, plus the addresses cut out, are exactly the ranges before.
func TestWithout(t *testing.T) {
	for _, addresses := range [][]string{
		{"10.96.12.34"}, {"10.0.0.0"}, {"10.255.255.255"}, {"172.20.0.1", "fd00:10:96::a1b2"}, {"192.168.0.1", "192.168.0.2"},
	} {
		got := without(denyCIDRs, addresses)
		var left []netip.Prefix
		for _, c := range got {
			left = append(left, netip.MustParsePrefix(c))
		}
		for _, a := range addresses {
			ip := netip.MustParseAddr(a)
			for _, p := range left {
				if p.Contains(ip) {
					t.Errorf("%s still holds %s", p, ip)
				}
			}
			left = append(left, netip.PrefixFrom(ip, ip.BitLen()))
		}
		// Same size, no overlap and all inside the original: the same set.
		total := new(big.Int)
		for i, p := range left {
			total.Add(total, size(p))
			if !slices.ContainsFunc(denyCIDRs, func(c string) bool {
				o := netip.MustParsePrefix(c)
				return o.Bits() <= p.Bits() && o.Contains(p.Addr())
			}) {
				t.Errorf("%s is new", p)
			}
			for _, o := range left[i+1:] {
				if p.Overlaps(o) {
					t.Errorf("%s overlaps %s", p, o)
				}
			}
		}
		want := new(big.Int)
		for _, c := range denyCIDRs {
			want.Add(want, size(netip.MustParsePrefix(c)))
		}
		if total.Cmp(want) != 0 {
			t.Errorf("%v: %v addresses, want %v", addresses, total, want)
		}
	}
	// A public or absent address changes nothing.
	if got := without(denyCIDRs, []string{"8.8.8.8", "None", ""}); !slices.Equal(got, denyCIDRs) {
		t.Error(got)
	}
}

func llmWorkspace() Workspace {
	w := testWorkspace()
	w.LLM = &LLM{
		Host: "llm.ns.svc", IPs: []string{"10.96.12.34"}, Key: []byte("sk-secret"),
		Models: []config.Model{{Name: "deepseek/deepseek-v4-pro", MaxOutputTokens: 32000}},
	}
	return w
}

func TestLLMProxy(t *testing.T) {
	w := llmWorkspace()
	files := ProxyConfigs(w.Profile, w.Grants, w.LLM, nil, nil)
	type proxy struct {
		Proxy struct {
			Deny []string `json:"upstream_deny_cidrs"`
		} `json:"proxy"`
	}
	var tls, sni proxy
	if err := yaml.Unmarshal([]byte(files[configFileTLS]), &tls); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(files[configFileSNI]), &sni); err != nil {
		t.Fatal(err)
	}
	// Only the proxy that opens TLS may reach LiteLLM.
	if slices.Contains(tls.Proxy.Deny, "10.0.0.0/8") || !slices.Equal(sni.Proxy.Deny, denyCIDRs) {
		t.Error("deny ranges", tls.Proxy.Deny, sni.Proxy.Deny)
	}
	for _, want := range []string{"llm.ns.svc", "placeholder-litellm", llmKeyEnv} {
		if !strings.Contains(files[configFileTLS], want) {
			t.Error("tls config misses", want)
		}
		if strings.Contains(files[configFileSNI], want) {
			t.Error("sni config has", want)
		}
	}

	d := w.Deployment(1, "h")
	env := d.Spec.Template.Spec.Containers[0].Env
	last := env[len(env)-1]
	if last.Name != llmKeyEnv || last.ValueFrom.SecretKeyRef.Name != "demo-llm" || len(d.Spec.Template.Spec.Containers[1].Env) != 0 {
		t.Error("the key belongs to the TLS proxy only", env)
	}
	if d.Spec.Template.Labels["kube-vnet/net.litellm"] != "egress" {
		t.Error(d.Spec.Template.Labels)
	}

	other := *w.LLM
	other.Key = []byte("sk-other")
	if ConfigHash(files, nil, w.LLM) == ConfigHash(files, nil, &other) {
		t.Error("a new key does not restart the proxy")
	}
}

func TestLLMSandbox(t *testing.T) {
	p := llmWorkspace().PodTemplate("10.0.0.9")
	env := envOf(p.Spec.Containers[0])
	for k, v := range map[string]string{
		"LITELLM_BASE_URL": "http://llm.ns.svc:4000/v1", "LITELLM_API_KEY": "placeholder-litellm",
		"KAW_LLM_MODELS": `[{"name":"deepseek/deepseek-v4-pro","maxOutputTokens":32000}]`,
	} {
		if env[k] != v {
			t.Errorf("%s = %q, want %q", k, env[k], v)
		}
	}
	b, _ := json.Marshal(p)
	for _, forbidden := range []string{"sk-secret", "demo-llm", "net.litellm"} {
		if strings.Contains(string(b), forbidden) {
			t.Error("the sandbox pod mentions", forbidden)
		}
	}
}

// Without LiteLLM nothing of it shows, so that no workspace restarts.
func TestWithoutLLM(t *testing.T) {
	w := testWorkspace()
	all, _ := json.Marshal([]any{ProxyConfigs(w.Profile, w.Grants, nil, nil, nil), w.Deployment(1, "h"), w.PodTemplate("10.0.0.9")})
	if s := strings.ToLower(string(all)); strings.Contains(s, "litellm") {
		t.Error(s)
	}
}
