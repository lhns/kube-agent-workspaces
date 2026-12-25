// SPDX-License-Identifier: Apache-2.0

package render

import (
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

func testHome() Home {
	return Home{
		User: "alice-12345678", Namespace: "ns", UID: "uid-u",
		Config:      config.Home{Image: "home:1", Storage: "1Gi", GatewayNetwork: "gateway", PublicHost: "kaw.example.com", RuntimeClassName: "gvisor"},
		PullSecrets: []corev1.LocalObjectReference{{Name: "pull"}},
		Workspaces:  []HomeWorkspace{{Name: "b", UID: "uid-b"}, {Name: "a", UID: "uid-a"}},
	}
}

func TestHome(t *testing.T) {
	d := testHome().Deployment()
	p := d.Spec.Template
	s := p.Spec
	if *s.AutomountServiceAccountToken || *s.EnableServiceLinks || *s.RuntimeClassName != "gvisor" || !*s.SecurityContext.RunAsNonRoot || *s.SecurityContext.RunAsUser != 1000 {
		t.Error("security settings")
	}
	if len(s.ImagePullSecrets) != 1 || s.ImagePullSecrets[0].Name != "pull" {
		t.Error("pull secret")
	}
	for _, c := range s.Containers {
		if *c.SecurityContext.AllowPrivilegeEscalation || !slices.Equal([]string{string(c.SecurityContext.Capabilities.Drop[0])}, []string{"ALL"}) {
			t.Error("container hardening", c.Name)
		}
		if len(c.EnvFrom) != 0 || slices.ContainsFunc(c.VolumeMounts, func(m2 corev1.VolumeMount) bool { return m2.SubPath != "" }) {
			t.Error("subPath or envFrom", c.Name)
		}
	}
	for _, v := range s.Volumes {
		if v.Secret != nil || v.Projected != nil {
			t.Error("a home server has no secret")
		}
	}
	// The config is written before the session server reads it.
	if i := s.InitContainers; len(i) != 1 || i[0].Image != "home:1" || i[0].Command[1] != "/sync/homeplugin.js" ||
		i[0].VolumeMounts[0].MountPath != "/home/paseo" || *i[0].SecurityContext.AllowPrivilegeEscalation {
		t.Error("init", s.InitContainers)
	}
	env := envOf(s.Containers[0])
	if env["PASEO_HOSTNAMES"] != "kaw.example.com" || env["PASEO_TRUSTED_PROXIES"] != "true" || env["PASEO_RELAY_ENABLED"] != "false" || env["PASEO_SERVER_ID"] != names.ServerID("uid-u") {
		t.Error(env)
	}
	if p.Labels["kube-vnet/net.home-alice-12345678"] != "egress" || p.Labels["kube-vnet/net.gateway"] != "ingress" || p.Labels[names.LabelName] != "" {
		t.Error(p.Labels)
	}

	data := testHome().ConfigMap().Data
	want := `{"workspaces":[{"name":"a","serverID":"` + names.ServerID("uid-a") + `","address":"a.ns.svc:6767"},{"name":"b",`
	if !strings.HasPrefix(data[workspacesKey], want) || data[hostSyncKey] == "" {
		t.Error(data[workspacesKey])
	}
	// The label is the plain name, the address the object's.
	own := testHome()
	own.Workspaces = []HomeWorkspace{{Name: "notes-abc123", Plain: "notes", UID: "uid-n"}}
	want = `{"workspaces":[{"name":"notes","serverID":"` + names.ServerID("uid-n") + `","address":"notes-abc123.ns.svc:6767"}]}`
	if got := own.ConfigMap().Data[workspacesKey]; got != want {
		t.Error(got)
	}
	empty := testHome()
	empty.Workspaces = nil
	if empty.ConfigMap().Data[workspacesKey] != `{"workspaces":[]}` {
		t.Error("empty list")
	}
}

// TestHostSyncPlan runs the script's comparison. It needs node.
func TestHostSyncPlan(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	type ws struct {
		Name     string `json:"name"`
		ServerID string `json:"serverID"`
		Address  string `json:"address"`
	}
	a := ws{"a", "srv_a", "a.ns.svc:6767"}
	ours := func(id, pinned, status string, w ws, errorCode string) map[string]any {
		h := map[string]any{"registrationId": id, "serverId": nil, "status": status, "error": nil, "metadata": map[string]string{
			"workspaces.lhns.github.io/managed": "true", "workspaces.lhns.github.io/workspace": w.Name,
			"workspaces.lhns.github.io/server-id": w.ServerID, "workspaces.lhns.github.io/address": w.Address,
		}}
		if pinned != "" {
			h["serverId"] = pinned
		}
		if errorCode != "" {
			h["error"] = map[string]string{"code": errorCode}
		}
		return h
	}
	theirs := func(id, pinned string) map[string]any {
		return map[string]any{"registrationId": id, "serverId": pinned, "status": "online", "metadata": map[string]string{"note": "mine"}}
	}
	for name, tc := range map[string]struct {
		want   []ws
		hosts  []map[string]any
		remove []string
		add    []string
	}{
		"new":                      {want: []ws{a}, add: []string{"a"}},
		"present":                  {want: []ws{a}, hosts: []map[string]any{ours("1", "srv_a", "online", a, "")}},
		"not yet connected":        {want: []ws{a}, hosts: []map[string]any{ours("1", "", "connecting", a, "")}},
		"stopped workspace":        {want: []ws{a}, hosts: []map[string]any{ours("1", "srv_a", "offline", a, "host_offline")}},
		"gone":                     {hosts: []map[string]any{ours("1", "srv_a", "online", a, "")}, remove: []string{"1"}},
		"added twice":              {want: []ws{a}, hosts: []map[string]any{ours("1", "srv_a", "error", a, "duplicate_host"), ours("2", "srv_a", "online", a, "")}, remove: []string{"1"}},
		"duplicate left behind":    {want: []ws{a}, hosts: []map[string]any{ours("1", "srv_a", "error", a, "duplicate_host")}, remove: []string{"1"}, add: []string{"a"}},
		"recreated workspace":      {want: []ws{{"a", "srv_new", a.Address}}, hosts: []map[string]any{ours("1", "srv_a", "offline", a, "")}, remove: []string{"1"}, add: []string{"a"}},
		"identity mismatch":        {want: []ws{a}, hosts: []map[string]any{ours("1", "srv_other", "error", a, "server_id_mismatch")}, remove: []string{"1"}, add: []string{"a"}},
		"others are left alone":    {hosts: []map[string]any{theirs("9", "srv_x")}},
		"added by hand":            {want: []ws{a}, hosts: []map[string]any{theirs("9", "srv_a")}},
		"added by hand after ours": {want: []ws{a}, hosts: []map[string]any{ours("1", "srv_a", "error", a, "duplicate_host"), theirs("9", "srv_a")}},
	} {
		in, err := json.Marshal(map[string]any{"w": append([]ws{}, tc.want...), "h": append([]map[string]any{}, tc.hosts...)})
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(node, "-e", `const {w,h}=JSON.parse(require("fs").readFileSync(0));`+
			`const p=require("./hostsync.js").plan(w,h);console.log(JSON.stringify({remove:p.remove,add:p.add.map(x=>x.name)}))`)
		cmd.Stdin = strings.NewReader(string(in))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
		var got struct{ Remove, Add []string }
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatalf("%s: %s", name, out)
		}
		if !slices.Equal(got.Remove, tc.remove) || !slices.Equal(got.Add, tc.add) {
			t.Errorf("%s: remove %v add %v, want %v %v", name, got.Remove, got.Add, tc.remove, tc.add)
		}
	}
}

// TestHostSyncWake: a sandbox that begins to answer is connected at once, and only then. It needs node.
func TestHostSyncWake(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	cmd := exec.Command(node, "-e", `
const { wake } = require("./hostsync.js"), p = "workspaces.lhns.github.io/";
const host = (id, status, address, managed = "true") => ({ registrationId: id, status, metadata: { [p + "managed"]: managed, [p + "address"]: address } });
const wanted = ["a", "b", "c", "d"].map((address) => ({ address }));
let up = new Set(["a", "b", "d"]), calls = [], fail = false, loading = false;
const probe = async (address) => up.has(address);
const ask = async (...args) => {
  calls.push(args.join(" "));
  if (fail) throw new Error("not up yet");
  return args[0] === "ls" ? [host("1", "offline", "a"), host("2", "online", "b"), host("3", "offline", "c"), host("4", "disabled", "d"), host("5", "offline", "a", "no")] : {};
};
(async () => {
  const known = new Set(), said = [];
  const round = async () => { calls = []; await wake(wanted, known, ask, probe, async () => !loading).catch(() => calls.push("failed")); said.push(calls.join(",")); };
  fail = true; await round();   // the session server isn't up: tried again
  fail = false; await round();
  await round();                // nothing new
  up.delete("a"); await round(); // stopped
  up.add("a"); loading = true; await round(); // started again, but refuses connections yet
  loading = false; await round();
  console.log(said.join("|"));
})();`)
	out, err := cmd.CombinedOutput()
	if want := "ls,failed|ls,enable 1||||ls,enable 1\n"; err != nil || string(out) != want {
		t.Errorf("%v: got %q, want %q", err, out, want)
	}

	cmd = exec.Command(node, "-e", `
const { accepts } = require("./hostsync.js");
let loading = true;
const server = require("node:http").createServer();
server.on("upgrade", (_request, socket) => socket.end(loading ? "HTTP/1.1 503 Service Unavailable\r\nContent-Length: 0\r\n\r\n" : "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n"));
server.listen(0, "127.0.0.1", async () => {
  const address = "127.0.0.1:" + server.address().port, said = [await accepts(address)];
  loading = false;
  said.push(await accepts(address));
  server.close();
  said.push(await accepts(address));
  console.log(said.join());
});`)
	out, err = cmd.CombinedOutput()
	if want := "false,true,false\n"; err != nil || string(out) != want {
		t.Errorf("accepts: %v: got %q, want %q", err, out, want)
	}
}
