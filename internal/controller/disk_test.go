// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

// diskOf is the volume of alice's workspace, as render makes it.
func diskOf(ws string, mod ...func(*corev1.PersistentVolumeClaim)) corev1.PersistentVolumeClaim {
	pvc := corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: names.Volume(ws), UID: types.UID("v-" + ws), Labels: map[string]string{
			names.LabelName: ws, names.LabelRole: names.RoleSandbox, names.LabelUID: "w-" + ws, names.LabelOwner: names.User("alice"),
		}},
		Spec: corev1.PersistentVolumeClaimSpec{Resources: corev1.VolumeResourceRequirements{
			Requests: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("2Gi")},
		}},
	}
	for _, m := range mod {
		m(&pvc)
	}
	return pvc
}

func wsOf(name, uid string) v1alpha1.Workspace {
	return v1alpha1.Workspace{ObjectMeta: metav1.ObjectMeta{Name: name, UID: types.UID(uid)}}
}

// notDisks are volumes nobody may see or delete here.
var notDisks = map[string]func(*corev1.PersistentVolumeClaim){
	"unlabelled":        func(p *corev1.PersistentVolumeClaim) { delete(p.Labels, names.LabelOwner) },
	"another's":         func(p *corev1.PersistentVolumeClaim) { p.Labels[names.LabelOwner] = names.User("bob") },
	"a home server's":   func(p *corev1.PersistentVolumeClaim) { p.Labels[names.LabelRole] = names.RoleHome },
	"without a role":    func(p *corev1.PersistentVolumeClaim) { delete(p.Labels, names.LabelRole) },
	"without a UID":     func(p *corev1.PersistentVolumeClaim) { delete(p.Labels, names.LabelUID) },
	"under other names": func(p *corev1.PersistentVolumeClaim) { p.Name = "kaw-litellm-postgres" },
}

func TestKeptDisks(t *testing.T) {
	alice := names.User("alice")
	pvcs := []corev1.PersistentVolumeClaim{diskOf("b"), diskOf("a"), diskOf("used"), diskOf("reused")}
	for name, mod := range notDisks {
		pvcs = append(pvcs, diskOf("x", mod))
		if got := keptDisks(alice, pvcs[len(pvcs)-1:], nil); len(got) != 0 {
			t.Errorf("a volume %s is listed", name)
		}
	}
	// "reused" has a new workspace, which never gets the old volume.
	got := keptDisks(alice, pvcs, []v1alpha1.Workspace{wsOf("used", "w-used"), wsOf("reused", "new")})
	if len(got) != 3 || got[0].Name != "a" || got[1].Name != "b" || got[2].Name != "reused" {
		t.Fatal(got)
	}
	if got[0].Storage != "2Gi" || got[0].UID != "v-a" {
		t.Error(got[0])
	}
	var many []corev1.PersistentVolumeClaim
	for i := range maxDisks + 1 {
		many = append(many, diskOf(string(rune('a'+i%26))+string(rune('a'+i/26))))
	}
	if n := len(keptDisks(alice, many, nil)); n != maxDisks {
		t.Error("not bounded:", n)
	}
}

func TestKeptDisksRememberTheRepository(t *testing.T) {
	annotated := func(url, ref string) *v1alpha1.Repository {
		pvc := diskOf("a", func(p *corev1.PersistentVolumeClaim) {
			p.Annotations = map[string]string{names.AnnotationRepository: url, names.AnnotationRef: ref}
		})
		return keptDisks(names.User("alice"), []corev1.PersistentVolumeClaim{pvc}, nil)[0].Repository
	}
	if r := annotated("https://x.com/a.git", "v1"); r == nil || r.URL != "https://x.com/a.git" || r.Ref != "v1" {
		t.Error(r)
	}
	// What the CRD refuses would keep the whole status from being written.
	if r := annotated("http://x.com/a", ""); r != nil {
		t.Error(r)
	}
	if r := annotated("https://x.com/a", "-x"); r == nil || r.Ref != "" {
		t.Error(r)
	}
}

// A disk that a workspace is taking over is not offered again, before and after it did.
func TestRestoringDiskIsNotKept(t *testing.T) {
	alice := names.User("alice")
	pvcs := []corev1.PersistentVolumeClaim{diskOf("a")}
	restoring := wsOf("a", "new")
	restoring.Spec = v1alpha1.WorkspaceSpec{Owner: "alice", RestoreVolumeUID: "v-a"}
	if got := keptDisks(alice, pvcs, []v1alpha1.Workspace{restoring}); len(got) != 0 {
		t.Error(got)
	}
	other := restoring
	other.Spec.Owner = "bob"
	if got := keptDisks(alice, pvcs, []v1alpha1.Workspace{other}); len(got) != 1 {
		t.Error("another user's workspace hides the disk", got)
	}
}

func TestJudge(t *testing.T) {
	ask := v1alpha1.DiskDeletionSpec{User: names.User("alice"), Workspace: "a", VolumeUID: "v-a"}
	now := metav1.Now()
	mounting := func(phase corev1.PodPhase) []corev1.Pod {
		return []corev1.Pod{{
			Spec: corev1.PodSpec{Volumes: []corev1.Volume{{VolumeSource: corev1.VolumeSource{
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "a-home"},
			}}}},
			Status: corev1.PodStatus{Phase: phase},
		}}
	}
	ws := func(uid string, deleted bool) *v1alpha1.Workspace {
		w := wsOf("a", uid)
		if deleted {
			w.DeletionTimestamp = &now
		}
		return &w
	}
	restoring := func(owner string, deleted bool) *v1alpha1.Workspace {
		w := ws("new", deleted)
		w.Spec = v1alpha1.WorkspaceSpec{Owner: owner, RestoreVolumeUID: "v-a"}
		return w
	}
	type test struct {
		spec         v1alpha1.DiskDeletionSpec
		mod          func(*corev1.PersistentVolumeClaim)
		ws           *v1alpha1.Workspace
		pods         []corev1.Pod
		refuse, wait bool
	}
	tests := map[string]test{
		"a kept disk":                   {},
		"a finished pod":                {pods: mounting(corev1.PodSucceeded)},
		"a later workspace of the name": {ws: ws("new", false)},
		"another volume":                {spec: v1alpha1.DiskDeletionSpec{User: ask.User, Workspace: "a", VolumeUID: "old"}, refuse: true},
		"another user":                  {spec: v1alpha1.DiskDeletionSpec{User: names.User("bob"), Workspace: "a", VolumeUID: "v-a"}, refuse: true},
		"another name":                  {mod: func(p *corev1.PersistentVolumeClaim) { p.Labels[names.LabelName] = "b" }, refuse: true},
		"its workspace":                 {ws: ws("w-a", false), refuse: true},
		"its workspace going":           {ws: ws("w-a", true), wait: true},
		"being restored":                {ws: restoring("alice", false), pods: mounting(corev1.PodRunning), refuse: true},
		"its restore going":             {ws: restoring("alice", true), wait: true},
		"restored by another user":      {ws: restoring("bob", false)},
		"a pod shutting down":           {pods: mounting(corev1.PodRunning), wait: true},
		"going already":                 {mod: func(p *corev1.PersistentVolumeClaim) { p.DeletionTimestamp = &now }, wait: true},
	}
	for name, mod := range notDisks {
		tests["a volume "+name] = test{mod: mod, refuse: true}
	}
	for name, tc := range tests {
		if tc.spec == (v1alpha1.DiskDeletionSpec{}) {
			tc.spec = ask
		}
		pvc := diskOf("a")
		if tc.mod != nil {
			tc.mod(&pvc)
		}
		refuse, wait := judge(tc.spec, &pvc, tc.ws, tc.pods)
		if (refuse != "") != tc.refuse || (wait != "") != tc.wait {
			t.Errorf("%s: refuse %q, wait %q", name, refuse, wait)
		}
	}
}
