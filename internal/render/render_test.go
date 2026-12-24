// SPDX-License-Identifier: Apache-2.0

package render

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/http/httpproxy"
	corev1 "k8s.io/api/core/v1"

	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

func testWorkspace() Workspace {
	return Workspace{
		Name: "demo", Namespace: "ns", UID: "uid-1",
		Profile: config.Profile{Image: "img:1", VendorHosts: []string{"api.anthropic.com"}, AllowedHosts: []string{"github.com"}},
		Grants: []config.Grant{{
			Name: "open-model", Hosts: []string{"api.deepseek.com"}, Header: "Authorization", Env: "DEEPSEEK_API_KEY",
			Secret: &config.SecretRef{Name: "model-key", Key: "key"},
		}},
		ProxyImage: "proxy:1", HomeNetwork: "home-alice-12345678",
		PullSecrets: []corev1.LocalObjectReference{{Name: "pull"}},
		RepoURL:     "https://github.com/a/b.git", RepoRef: "v$(HOME)", RepoDir: "b",
	}
}

func envOf(c corev1.Container) map[string]string {
	out := map[string]string{}
	for _, e := range c.Env {
		out[e.Name] = e.Value
	}
	return out
}

func TestSandboxPod(t *testing.T) {
	p := testWorkspace().PodTemplate("10.0.0.9")
	s := p.Spec
	if s.SecurityContext.SeccompProfile != nil || s.RuntimeClassName != nil || *s.AutomountServiceAccountToken || *s.EnableServiceLinks {
		t.Error("security settings")
	}
	if *s.SecurityContext.RunAsUser != 1000 || *s.SecurityContext.FSGroup != 1000 {
		t.Error("user")
	}
	if len(s.ImagePullSecrets) != 1 || s.ImagePullSecrets[0].Name != "pull" {
		t.Error("pull secret")
	}
	env := envOf(s.Containers[0])
	for k, v := range map[string]string{
		"HTTPS_PROXY": "http://demo-proxy:8080", "NO_PROXY": "localhost,127.0.0.1,0.0.0.0,::1,[::1],api.anthropic.com",
		"DEEPSEEK_API_KEY": "placeholder-open-model", "PASEO_RELAY_ENABLED": "false", "PASEO_HOSTNAMES": "true",
		"PASEO_SERVER_ID": names.ServerID("uid-1"), "NODE_EXTRA_CA_CERTS": "/ca/ca.crt",
		"SSL_CERT_FILE": "/bundle/ca.pem", "GIT_SSL_CAINFO": "/bundle/ca.pem",
	} {
		if env[k] != v {
			t.Errorf("%s = %q, want %q", k, env[k], v)
		}
	}
	// No DNS: the two names a sandbox needs are in hosts, and lookups fail at once.
	if s.HostAliases[0].IP != "10.0.0.9" || !slices.Equal(s.HostAliases[0].Hostnames, []string{"demo-proxy", "api.anthropic.com"}) {
		t.Error("hostAliases", s.HostAliases)
	}
	if s.DNSPolicy != corev1.DNSNone || !slices.Equal(s.DNSConfig.Nameservers, []string{"127.0.0.1"}) {
		t.Error("DNS", s.DNSPolicy, s.DNSConfig)
	}
	if p.Labels["kube-vnet/net.demo-proxy"] != "egress" || p.Labels["kube-vnet/net.home-alice-12345678"] != "ingress" {
		t.Error(p.Labels)
	}
	// Neither the secret nor the CA key may be anywhere in the pod.
	b, _ := json.Marshal(p)
	for _, forbidden := range []string{"model-key", CAKeyKey} {
		if strings.Contains(string(b), forbidden) {
			t.Errorf("sandbox pod mentions %s", forbidden)
		}
	}
	clone := s.InitContainers[1]
	for name, c := range map[string]corev1.Container{"clone": clone, "session": s.Containers[0]} {
		e := envOf(c)
		if e["KAW_REPO_REF"] != "v$$(HOME)" || e["KAW_REPO_URL"] != "https://github.com/a/b.git" || e["KAW_REPO_DIR"] != "b" {
			t.Errorf("%s: %v", name, e)
		}
	}
	if envOf(clone)["GIT_TERMINAL_PROMPT"] != "0" || env["GIT_TERMINAL_PROMPT"] != "" {
		t.Error("only the start may not ask")
	}
	// One script, in the session container for kaw-github-login.
	if got := strings.ReplaceAll(env["KAW_CLONE_SCRIPT"], "$$", "$"); got != cloneScript || clone.Command[4] != cloneScript {
		t.Error("another script", got)
	}
	if strings.Contains(strings.Join(clone.Command, " "), "a/b") {
		t.Error("URL interpolated into the script")
	}

	w := testWorkspace()
	w.Profile.VendorHosts, w.RepoURL = nil, ""
	s = w.PodTemplate("10.0.0.9").Spec
	if _, ok := envOf(s.Containers[0])["KAW_CLONE_SCRIPT"]; ok {
		t.Error("clone script without a repository")
	}
	if !slices.Equal(s.HostAliases[0].Hostnames, []string{"demo-proxy"}) || len(s.InitContainers) != 1 {
		t.Error("no vendor hosts and no repository")
	}
}

func TestProxy(t *testing.T) {
	w := testWorkspace()
	files := ProxyConfigs(w.Profile, w.Grants, nil)
	for _, want := range []string{"api.deepseek.com", "github.com", "GRANT_OPEN_MODEL", "placeholder-open-model", "192.168.0.0/16"} {
		if !strings.Contains(files[configFileTLS], want) {
			t.Errorf("tls config misses %s", want)
		}
	}
	sni := files[configFileSNI]
	if !strings.Contains(sni, "192.168.0.0/16") || strings.Contains(sni, "GRANT_") || strings.Contains(sni, "ca_key") || strings.Contains(sni, "github.com") {
		t.Error(sni)
	}

	// A grant's secret must not leave over plain HTTP.
	// A model may think for minutes before a call that doesn't stream answers.
	if !strings.Contains(files[configFileTLS], "upstream_response_header_timeout: 10m\n") {
		t.Error("response header timeout", files[configFileTLS])
	}
	if !strings.Contains(files[configFileTLS], "require_tls: true") {
		t.Error("require_tls", files[configFileTLS])
	}
	// LiteLLM is plain HTTP inside the cluster.
	if llm := ProxyConfigs(w.Profile, nil, &LLM{Host: "llm.ns.svc"}); strings.Contains(llm[configFileTLS], "require_tls") {
		t.Error("require_tls on LiteLLM", llm[configFileTLS])
	}

	d := w.Deployment(1, "h")
	tlsC, sniC := d.Spec.Template.Spec.Containers[0], d.Spec.Template.Spec.Containers[1]
	if tlsC.Env[0].ValueFrom.SecretKeyRef.Name != "model-key" || len(sniC.Env) != 0 {
		t.Error("secrets belong to the TLS proxy only")
	}
	if slices.ContainsFunc(sniC.VolumeMounts, func(m corev1.VolumeMount) bool { return m.Name == "ca" }) {
		t.Error("the SNI proxy must not see the CA")
	}

	if ConfigHash(files, []byte("a"), nil) == ConfigHash(files, []byte("b"), nil) {
		t.Error("hash ignores the CA")
	}
	w.Grants = nil
	if ConfigHash(files, nil, nil) == ConfigHash(ProxyConfigs(w.Profile, w.Grants, nil), nil, nil) {
		t.Error("hash ignores grants")
	}
}

func TestCA(t *testing.T) {
	s, err := testWorkspace().CASecret(time.Now())
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(s.Data[CACertKey], s.Data[CAKeyKey])
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil || !cert.IsCA || time.Until(cert.NotAfter) < 9*365*24*time.Hour {
		t.Fatal(err, cert.IsCA, cert.NotAfter)
	}
}

func TestFolderInit(t *testing.T) {
	w := testWorkspace()
	first := func() corev1.Container { return w.PodTemplate("10.0.0.9").Spec.InitContainers[0] }
	mounts := func(c corev1.Container) bool {
		return slices.ContainsFunc(c.VolumeMounts, func(m corev1.VolumeMount) bool { return m.MountPath == "/workspace" })
	}
	// With a repository its clone is the folder.
	if c := first(); mounts(c) || envOf(c)["FOLDER"] != "" {
		t.Error("folder although there is a repository", c)
	}
	w.RepoURL = ""
	if c := first(); !mounts(c) || c.WorkingDir != "/workspace" || envOf(c)["FOLDER"] != "demo" ||
		!strings.Contains(c.Command[2], bundleScript) || !strings.Contains(c.Command[2], folderScript) {
		t.Error("no folder", c)
	}
}

// TestFolderScript needs sh.
func TestFolderScript(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	run := func(dir string) {
		t.Helper()
		c := exec.Command(sh, "-c", folderScript)
		c.Dir = dir
		c.Env = append(os.Environ(), "FOLDER=demo")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	empty := t.TempDir()
	run(empty)
	run(empty) // every start
	if s, err := os.Stat(filepath.Join(empty, "demo")); err != nil || !s.IsDir() {
		t.Error("no folder", err)
	}
	// Files directly in the workspace folder keep it the place to open.
	used := t.TempDir()
	if err := os.WriteFile(filepath.Join(used, ".file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	run(used)
	if _, err := os.Stat(filepath.Join(used, "demo")); err == nil {
		t.Error("folder next to existing files")
	}
}

// TestCloneScript runs the clone and init scripts against a local repository. It needs sh and git.
func TestCloneScript(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	origin := t.TempDir()
	git := func(args ...string) string {
		c := exec.Command("git", append([]string{"-C", origin, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(content string) {
		if err := os.WriteFile(filepath.Join(origin, "f"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		git("add", "f")
		git("commit", "-m", content)
	}
	git("init", "-b", "main")
	commit("one")
	git("tag", "v1")
	first := git("rev-parse", "HEAD")
	git("checkout", "-b", "side")
	commit("side")
	git("checkout", "main")
	commit("two")

	work := t.TempDir()
	script := func(url, ref, dir string, args ...string) error {
		c := exec.Command(sh, args...)
		c.Dir = work
		c.Env = append(os.Environ(), "KAW_REPO_URL="+url, "KAW_REPO_REF="+ref, "KAW_REPO_DIR="+dir,
			"KAW_CLONE_PAUSE=0", "HTTPS_PROXY=", "GIT_TERMINAL_PROMPT=0")
		out, err := c.CombinedOutput()
		t.Logf("%q: %s", ref, out)
		return err
	}
	run := func(ref, dir string) error { return script(filepath.ToSlash(origin), ref, dir, "-c", cloneScript) }
	gone := filepath.ToSlash(filepath.Join(origin, "gone"))
	// Signing in to GitHub only helps with a repository there.
	for url, hinted := range map[string]bool{"https://github.com/a/b": true, "https://example.org/github.com/b": false} {
		c := exec.Command(sh, "-c", initCloneScript, "sh", "exit 1")
		c.Dir = work
		c.Env = append(os.Environ(), "KAW_REPO_URL="+url, "KAW_REPO_DIR=hint", "HTTPS_PROXY=")
		if out, err := c.CombinedOutput(); err != nil || !strings.Contains(string(out), notCloned) ||
			strings.Contains(string(out), "kaw-github-login") != hinted {
			t.Errorf("%s: %s %v", url, out, err)
		}
	}
	partial := func() {
		t.Helper()
		if left, _ := filepath.Glob(filepath.Join(work, "*bad")); len(left) > 0 {
			t.Error("left behind", left)
		}
	}
	for ref, want := range map[string]string{"": "two", "side": "side", "v1": "one", first: "one"} {
		if err := run(ref, "r"+want+ref); err != nil {
			t.Fatal(ref, err)
		}
		if b, err := os.ReadFile(filepath.Join(work, "r"+want+ref, "f")); err != nil || string(b) != want {
			t.Errorf("%q: %s %v", ref, b, err)
		}
	}
	for _, ref := range []string{"--orphan=x", "missing"} {
		if run(ref, "bad") == nil {
			t.Errorf("%q accepted", ref)
		}
		partial()
	}
	if script(gone, "", "bad", "-c", cloneScript) == nil {
		t.Error("a repository that isn't there was cloned")
	}
	partial()
	// At the start a failure is only reported, and leaves the folder, empty.
	if err := script(gone, "", "bad", "-c", initCloneScript, "sh", cloneScript); err != nil {
		t.Error("the start fails with the clone:", err)
	}
	folder := filepath.Join(work, "bad")
	before, err := os.Stat(folder)
	if left, _ := os.ReadDir(folder); err != nil || len(left) != 0 {
		t.Fatal("no empty folder", err, left)
	}
	// Leftovers of an interrupted clone don't disturb. A later clone fills that very folder,
	// hidden files included, and a finished one is left alone.
	if err := os.MkdirAll(filepath.Join(work, ".clone-bad", "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	git("checkout", "main")
	if err := os.WriteFile(filepath.Join(origin, ".hidden"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", ".hidden")
	git("commit", "-m", "hidden")
	if err := run("", "bad"); err != nil {
		t.Fatal(err)
	}
	if err := run("v1", "bad"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "f")); string(b) != "two" {
		t.Errorf("existing clone changed: %s", b)
	}
	after, err := os.Stat(folder)
	if err != nil || !os.SameFile(before, after) {
		t.Error("the folder was replaced", err)
	}
	for _, name := range []string{".git", ".hidden"} {
		if _, err := os.Stat(filepath.Join(folder, name)); err != nil {
			t.Error(err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(work, ".clone-*")); len(left) > 0 {
		t.Error("left behind", left)
	}
	// Other files are neither overwritten nor taken for a clone.
	if err := os.MkdirAll(filepath.Join(work, "mine"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "mine", "f"), []byte("own"), 0o600); err != nil {
		t.Fatal(err)
	}
	if run("", "mine") == nil {
		t.Error("cloned over files")
	}
	if b, _ := os.ReadFile(filepath.Join(work, "mine", "f")); string(b) != "own" {
		t.Errorf("file changed: %s", b)
	}
}

// The folder and the host name a sandbox shows are the name its owner gave it.
func TestPlainName(t *testing.T) {
	spec := func(plain string) corev1.PodSpec {
		w := testWorkspace()
		w.RepoURL, w.RepoRef, w.RepoDir, w.Plain = "", "", "", plain
		return w.PodTemplate("10.0.0.9").Spec
	}
	s := spec("notes")
	if s.Hostname != "notes" || envOf(s.InitContainers[0])["FOLDER"] != "notes" {
		t.Error(s.Hostname, envOf(s.InitContainers[0]))
	}
	// An object named as its owner named it renders as before, so that its pod stays.
	for _, plain := range []string{"", "demo"} {
		if s := spec(plain); s.Hostname != "" || envOf(s.InitContainers[0])["FOLDER"] != "demo" {
			t.Error(s.Hostname, envOf(s.InitContainers[0]))
		}
	}
	if s := spec("localhost"); s.Hostname != "" {
		t.Error(s.Hostname)
	}
}

func TestAllowedHosts(t *testing.T) {
	w := testWorkspace()
	env := envOf(w.PodTemplate("10.0.0.9").Spec.Containers[0])
	if got := env[EnvAllowedHosts]; got != "api.anthropic.com api.deepseek.com github.com" {
		t.Errorf("%q", got)
	}

	// Go's proxy sends large modules to a bucket host that holds anyone's files: only its
	// own folder there, and only to read.
	const rule = "/proxy-golang-org-prod/*"
	if strings.Contains(ProxyConfigs(w.Profile, nil, nil)[configFileTLS], rule) {
		t.Error("a rule without the Go proxy")
	}
	w.Profile.AllowedHosts = []string{"proxy.golang.org"}
	tls := ProxyConfigs(w.Profile, nil, nil)[configFileTLS]
	for _, want := range []string{rule, "host: storage.googleapis.com", "- CONNECT", "- GET", "- HEAD"} {
		if !strings.Contains(tls, want) {
			t.Error("missing", want, tls)
		}
	}
	if strings.Contains(ProxyConfigs(w.Profile, nil, nil)[configFileSNI], rule) {
		t.Error("the SNI proxy has the rule")
	}
}

// Calls to the sandbox itself don't go through the proxy, whichever way they name it.
func TestLocalIsDirect(t *testing.T) {
	var noProxy string
	for _, e := range (Workspace{Name: "a"}).proxyEnv() {
		if e.Name == "NO_PROXY" {
			noProxy = e.Value
		}
	}
	proxy := (&httpproxy.Config{HTTPProxy: "http://proxy:8080", NoProxy: noProxy}).ProxyFunc()
	for _, host := range []string{"localhost", "127.0.0.1", "0.0.0.0", "[::1]"} {
		if p, err := proxy(&url.URL{Scheme: "http", Host: host + ":8999"}); p != nil || err != nil {
			t.Error(host, "goes to", p, err)
		}
	}
}
