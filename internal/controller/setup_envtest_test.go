// SPDX-License-Identifier: Apache-2.0

// controller-runtime's envtest does not build on Windows.
//go:build !windows

package controller

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/names"
	"github.com/lhns/kube-agent-workspaces/internal/render"
	"github.com/lhns/kube-agent-workspaces/internal/setup"
)

// The largest setup that Fits passes is stored by the cluster, as the Setup object and as the
// ConfigMap, whatever it is made of. Added one entry at a time, as the gateway does.
func TestTheLargestSetupFitsBothObjects(t *testing.T) {
	ctx := need(t)
	for i, c := range []string{"a", "<", `"`, `\`, "\x01", "\u2028"} {
		t.Run(fmt.Sprintf("%q", c), func(t *testing.T) {
			// As many and as long paths as may be, of what the cluster writes longest.
			files := map[string]v1alpha1.SetupFile{}
			for n := range setup.MaxFiles {
				files[fmt.Sprintf("%03d%s", n, strings.Repeat("&", setup.MaxPaths/setup.MaxFiles-3))] = v1alpha1.SetupFile{ChangedAt: new(metav1.Now())}
			}
			spec := v1alpha1.SetupSpec{Files: files}
			first := fmt.Sprintf("000%s", strings.Repeat("&", setup.MaxPaths/setup.MaxFiles-3))
			one := setup.Size(v1alpha1.SetupSpec{Files: map[string]v1alpha1.SetupFile{"f": {Content: []byte(c + c)}}}) -
				setup.Size(v1alpha1.SetupSpec{Files: map[string]v1alpha1.SetupFile{"f": {Content: []byte(c)}}})
			fill := (setup.MaxSize - setup.Size(spec)) / one
			files[first] = v1alpha1.SetupFile{ChangedAt: new(metav1.Now()), Content: []byte(strings.Repeat(c, fill))}
			if err := setup.Fits(spec); err != nil || setup.Size(spec) < setup.MaxSize-100 {
				t.Fatal(setup.Size(spec), err)
			}
			obj := &v1alpha1.Setup{ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("large-%d", i), Namespace: testNS}}
			check(suite.c.Create(ctx, obj))
			defer func() { check(suite.c.Delete(ctx, obj)) }()
			// All at once, then one alone, as the gateway adds one.
			base := obj.DeepCopy()
			obj.Spec.Files = maps.Clone(files)
			delete(obj.Spec.Files, first)
			check(suite.c.Patch(ctx, obj, client.MergeFrom(base)))
			base = obj.DeepCopy()
			obj.Spec.Files[first] = files[first]
			if err := suite.c.Patch(ctx, obj, client.MergeFrom(base)); err != nil {
				t.Fatal(err)
			}
			data, _ := setup.Render(obj.Spec)
			cm := &corev1.ConfigMap{
				ObjectMeta: metav1.ObjectMeta{Name: obj.Name, Namespace: testNS},
				BinaryData: map[string][]byte{"setup.json": data},
			}
			check(suite.c.Create(ctx, cm))
			check(suite.c.Delete(ctx, cm))
		})
	}
}

// setupOf makes the Setup of a user as the user API does: with their name, and owned by them.
func setupOf(t *testing.T, owner string, spec v1alpha1.SetupSpec) *v1alpha1.Setup {
	t.Helper()
	user := newUser(t, owner)
	s := &v1alpha1.Setup{
		ObjectMeta: metav1.ObjectMeta{Name: user.Name, Namespace: testNS, OwnerReferences: []metav1.OwnerReference{{
			APIVersion: v1alpha1.GroupVersion.String(), Kind: "User", Name: user.Name, UID: user.UID, Controller: new(true),
		}}},
		Spec: spec,
	}
	if err := suite.c.Create(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	return s
}

func files(path, content string) v1alpha1.SetupSpec {
	return v1alpha1.SetupSpec{Files: map[string]v1alpha1.SetupFile{path: {Content: []byte(content)}}}
}

func mine(owner string, on bool) func(*v1alpha1.Workspace) {
	return func(w *v1alpha1.Workspace) { w.Spec.Owner, w.Spec.UseSetup = owner, on }
}

// shown is setup.json of a sandbox, and the version its pod's template names.
func shown(ws string) (data, annotation string) {
	cm := &corev1.ConfigMap{}
	if suite.c.Get(context.Background(), key(names.Setup(ws)), cm) != nil {
		return "", ""
	}
	u := sandbox()
	if suite.c.Get(context.Background(), key(ws), u) != nil {
		return "", ""
	}
	annotation, _, _ = unstructured.NestedString(u.Object, "spec", "podTemplate", "metadata", "annotations", names.AnnotationSetup)
	return string(cm.BinaryData[render.SetupFile]), annotation
}

func shows(ws, content string) func() bool {
	return func() bool {
		data, version := shown(ws)
		return strings.Contains(data, content) && strings.Contains(data, `"version":"`+version+`"`)
	}
}

// template is the Sandbox's pod template without the setup's version, which is all a change of
// the setup may change: anything else would want a new pod.
func template(t *testing.T, ws string) map[string]any {
	t.Helper()
	u := sandbox()
	get(t, ws, u)
	m, _, _ := unstructured.NestedMap(u.Object, "spec", "podTemplate")
	unstructured.RemoveNestedField(m, "metadata", "annotations", names.AnnotationSetup)
	return m
}

func condition(t *testing.T, ws, kind string) *metav1.Condition {
	t.Helper()
	w := &v1alpha1.Workspace{}
	get(t, ws, w)
	return meta.FindStatusCondition(w.Status.Conditions, kind)
}

func version(t *testing.T, name string) string {
	t.Helper()
	cm := &corev1.ConfigMap{}
	get(t, name, cm)
	return cm.ResourceVersion
}

// A change reaches the owner's sandboxes that have the switch on, as a file and an annotation.
func TestSetupReachesTheSandbox(t *testing.T) {
	ctx := need(t)
	s := setupOf(t, "sue", files("note", "first <&>"))
	setupOf(t, "ted", files("note", "of ted"))
	for name, mod := range map[string]func(*v1alpha1.Workspace){"su-on": mine("sue", true), "su-off": mine("sue", false), "su-ted": mine("ted", true)} {
		check(suite.c.Create(ctx, newWS(name, mod)))
	}
	eventually(t, "the first", shows("su-on", `"note":{"content":"first <&>"}`))
	eventually(t, "nothing", shows("su-off", `"files":{}}`))
	eventually(t, "ted's own", shows("su-ted", "of ted"))
	ws := &v1alpha1.Workspace{}
	get(t, "su-on", ws)
	cm := &corev1.ConfigMap{}
	get(t, names.Setup("su-on"), cm)
	if !metav1.IsControlledBy(cm, ws) {
		t.Error("the collector would leave the ConfigMap")
	}
	startPods(t, "su-on")
	before, others := template(t, "su-on"), version(t, names.Setup("su-ted"))

	base := s.DeepCopy()
	s.Spec.Files["note"] = v1alpha1.SetupFile{Content: []byte("second")}
	check(suite.c.Patch(ctx, s, client.MergeFrom(base)))
	eventually(t, "the change", shows("su-on", "second"))
	if !reflect.DeepEqual(before, template(t, "su-on")) {
		t.Error("the pod's template changed")
	}
	if got := version(t, names.Setup("su-ted")); got != others {
		t.Error("another user's was written")
	}

	// The same content, saved again: nothing to write.
	written := version(t, names.Setup("su-on"))
	base = s.DeepCopy()
	s.Spec.Files["note"] = v1alpha1.SetupFile{Content: []byte("second"), ChangedAt: new(metav1.Now())}
	check(suite.c.Patch(ctx, s, client.MergeFrom(base)))
	check(update(t, "su-on", func(w *v1alpha1.Workspace) { w.Spec.GitServers = []string{"codeberg.org"} }))
	time.Sleep(3 * time.Second) // resync is a second
	if got := version(t, names.Setup("su-on")); got != written {
		t.Error("written without a new version")
	}

	check(update(t, "su-on", func(w *v1alpha1.Workspace) { w.Spec.UseSetup = false }))
	eventually(t, "switched off", shows("su-on", `"files":{}}`))
	check(update(t, "su-off", func(w *v1alpha1.Workspace) { w.Spec.UseSetup = true }))
	eventually(t, "switched on", shows("su-off", "second"))
}

// Whatever is wrong with a setup, the sandbox starts, stops and is deleted, with the last one.
func TestSetupNeverKeepsASandbox(t *testing.T) {
	ctx := need(t)
	s := setupOf(t, "uma", files("note", "good"))
	check(suite.c.Create(ctx, newWS("su-uma", mine("uma", true))))
	eventually(t, "the setup", shows("su-uma", "good"))
	// Only past the user API can this be stored.
	base := s.DeepCopy()
	s.Spec.Files[".paseo/config.json"] = v1alpha1.SetupFile{Content: []byte("x")}
	check(suite.c.Patch(ctx, s, client.MergeFrom(base)))
	warns := func(ws, want string) {
		t.Helper()
		w := &v1alpha1.Workspace{}
		eventually(t, "warning "+want, func() bool {
			get(t, ws, w)
			return strings.Contains(w.Status.Message, setupStays) && strings.Contains(w.Status.Message, want)
		})
	}
	// A message of the pods would hide it.
	startPods(t, "su-uma")
	warns("su-uma", ".paseo/config.json")
	if !shows("su-uma", "good")() {
		t.Error("the last one didn't stay")
	}
	check(update(t, "su-uma", func(w *v1alpha1.Workspace) { w.Spec.PowerState = v1alpha1.PowerOff }))
	eventually(t, "stopped", func() bool { return mode(t, "su-uma") == "Suspended" })
	check(update(t, "su-uma", func(w *v1alpha1.Workspace) { w.Spec.PowerState = v1alpha1.PowerOn }))
	eventually(t, "started", func() bool { return mode(t, "su-uma") == "Running" })
	// Switching off works whatever is stored.
	check(update(t, "su-uma", func(w *v1alpha1.Workspace) { w.Spec.UseSetup = false }))
	eventually(t, "switched off", shows("su-uma", `"files":{}}`))
	check(suite.c.Delete(ctx, newWS("su-uma")))
	stopSandboxPod(t, "su-uma")

	// A ConfigMap of the name that is someone else's.
	check(suite.c.Create(ctx, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: names.Setup("su-taken"), Namespace: testNS}, Data: map[string]string{"a": "b"}}))
	check(suite.c.Create(ctx, newWS("su-taken", mine("uma", false))))
	eventually(t, "running all the same", func() bool { return mode(t, "su-taken") == "Running" })
	startPods(t, "su-taken")
	warns("su-taken", "does not belong")
	cm := &corev1.ConfigMap{}
	get(t, names.Setup("su-taken"), cm)
	if cm.Data["a"] != "b" || len(cm.BinaryData) != 0 {
		t.Error("it was written", cm)
	}
}

// A restored sandbox gets the switch as it last was, which the volume keeps.
func TestSetupSwitchStaysWithTheDisk(t *testing.T) {
	ctx := need(t)
	owner := names.User("vera")
	for name, on := range map[string]bool{"su-kept": true, "su-plain": false} {
		check(suite.c.Create(ctx, newWS(name, mine("vera", on))))
	}
	marked := func(ws string) string {
		pvc := &corev1.PersistentVolumeClaim{}
		get(t, names.Volume(ws), pvc)
		return pvc.Annotations[names.AnnotationUseSetup]
	}
	eventually(t, "marked", func() bool { return marked("su-kept") == "true" && marked("su-plain") == "" })
	check(update(t, "su-kept", func(w *v1alpha1.Workspace) { w.Spec.UseSetup = false }))
	eventually(t, "unmarked", func() bool { return marked("su-kept") == "" })
	check(update(t, "su-kept", func(w *v1alpha1.Workspace) { w.Spec.UseSetup = true }))
	eventually(t, "marked again", func() bool { return marked("su-kept") == "true" })
	eventually(t, "the owner's User", func() bool { return suite.c.Get(ctx, key(owner), &v1alpha1.User{}) == nil })
	check(suite.c.Delete(ctx, newWS("su-kept")))
	check(suite.c.Delete(ctx, newWS("su-plain")))
	eventually(t, "listed with their switches", func() bool {
		u := &v1alpha1.User{}
		if suite.c.Get(ctx, key(owner), u) != nil || len(u.Status.Disks) != 2 {
			return false
		}
		return u.Status.Disks[0].Name == "su-kept" && u.Status.Disks[0].UseSetup && !u.Status.Disks[1].UseSetup
	})
}

// A pod from before the volume, an image without a helper, and a restart for lack of memory.
func TestSetupInTheStatus(t *testing.T) {
	ctx := need(t)
	check(suite.c.Create(ctx, newWS("su-walt", mine("walt", true))))
	startPods(t, "su-walt")
	eventually(t, "from before", func() bool {
		c := condition(t, "su-walt", v1alpha1.ConditionSetupFollowed)
		return c != nil && c.Reason == v1alpha1.ReasonRestartNeeded
	})
	stopSandboxPod(t, "su-walt")
	at := metav1.NewTime(time.Now().Add(-2 * time.Hour).Truncate(time.Second))
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "su-walt", Namespace: testNS, Labels: map[string]string{names.LabelName: "su-walt", names.LabelRole: names.RoleSandbox}},
		Spec: corev1.PodSpec{
			InitContainers: []corev1.Container{{Name: "ca-bundle", Image: "img:1"}},
			Containers:     []corev1.Container{{Name: "session-server", Image: "img:1"}},
			Volumes:        []corev1.Volume{{Name: "setup", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}},
		},
	}
	eventually(t, "pod made", func() bool { return suite.c.Create(ctx, pod) == nil })
	pod.Status.InitContainerStatuses = []corev1.ContainerStatus{{Name: "ca-bundle", Image: "img:1", ImageID: "x",
		State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: "projects", FinishedAt: at, StartedAt: at}}}}
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "session-server", Image: "img:1", ImageID: "x",
		LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137, FinishedAt: at, StartedAt: at}}}}
	check(suite.c.Status().Update(ctx, pod))
	eventually(t, "the image can't", func() bool {
		c := condition(t, "su-walt", v1alpha1.ConditionSetupFollowed)
		return c != nil && c.Reason == v1alpha1.ReasonImageUnable
	})
	// Also long after the message about it has gone.
	eventually(t, "lack of memory", func() bool {
		c := condition(t, "su-walt", v1alpha1.ConditionMemoryRestart)
		return c != nil && c.LastTransitionTime.Equal(&at)
	})
	check(update(t, "su-walt", func(w *v1alpha1.Workspace) { w.Spec.UseSetup = false }))
	eventually(t, "nothing to say", func() bool { return condition(t, "su-walt", v1alpha1.ConditionSetupFollowed) == nil })
	stopSandboxPod(t, "su-walt")
	eventually(t, "forgotten with the pod", func() bool { return condition(t, "su-walt", v1alpha1.ConditionMemoryRestart) == nil })
	check(suite.c.Delete(ctx, newWS("su-walt")))
}

// The cache holds no ConfigMap's content: the setups are large.
func TestConfigMapsAreWatchedByMetadata(t *testing.T) {
	need(t)
	watches := suite.configMapReads()
	if len(watches) == 0 {
		t.Fatal("no list or watch of ConfigMaps was seen")
	}
	for _, accept := range watches {
		if !strings.Contains(accept, "PartialObjectMetadata") {
			t.Error("the whole objects are read:", accept)
		}
	}
}
