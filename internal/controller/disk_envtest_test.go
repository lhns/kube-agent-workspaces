// SPDX-License-Identifier: Apache-2.0

// controller-runtime's envtest does not build on Windows.
//go:build !windows

package controller

import (
	"slices"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

// From a workspace to its kept disk to nothing, with the controller's own Role. envtest keeps
// the finalizer that protects a volume, so the test removes it, as the cluster would once no
// pod has the volume.
func TestKeptDisk(t *testing.T) {
	ctx := need(t)
	owner := names.User("dora")
	mine := func(w *v1alpha1.Workspace) { w.Spec.Owner = "dora" }
	listed := func() *v1alpha1.Disk {
		u := &v1alpha1.User{}
		if suite.c.Get(ctx, key(owner), u) != nil {
			return nil
		}
		i := slices.IndexFunc(u.Status.Disks, func(d v1alpha1.Disk) bool { return d.Name == "kept" })
		if i < 0 {
			return nil
		}
		return &u.Status.Disks[i]
	}
	ask := func(name, user string, uid types.UID) {
		t.Helper()
		check(suite.c.Create(ctx, &v1alpha1.DiskDeletion{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: testNS},
			Spec:       v1alpha1.DiskDeletionSpec{User: user, Workspace: "kept", VolumeUID: uid},
		}))
	}
	refused := func(name string) {
		t.Helper()
		eventually(t, "request "+name+" removed", func() bool {
			return apierrors.IsNotFound(suite.c.Get(ctx, key(name), &v1alpha1.DiskDeletion{}))
		})
		pvc := &corev1.PersistentVolumeClaim{}
		get(t, "kept-home", pvc)
		if pvc.DeletionTimestamp != nil {
			t.Fatalf("%s deleted the volume", name)
		}
	}

	ws := newWS("kept", mine)
	check(suite.c.Create(ctx, ws))
	pvc := &corev1.PersistentVolumeClaim{}
	get(t, "kept-home", pvc)
	if pvc.Labels[names.LabelOwner] != owner {
		t.Fatal("no owner on the volume", pvc.Labels)
	}
	// A volume from before the label gets it.
	orig := pvc.DeepCopy()
	delete(pvc.Labels, names.LabelOwner)
	check(suite.c.Patch(ctx, pvc, client.MergeFrom(orig)))
	eventually(t, "labelled again", func() bool {
		return suite.c.Get(ctx, key("kept-home"), pvc) == nil && pvc.Labels[names.LabelOwner] == owner
	})

	// In use: neither listed nor deletable.
	if listed() != nil {
		t.Fatal("the disk of a workspace is listed")
	}
	ask("in-use", owner, pvc.UID)
	refused("in-use")

	check(suite.c.Delete(ctx, ws))
	eventually(t, "disk listed", func() bool { d := listed(); return d != nil && d.UID == pvc.UID && d.Storage != "" })
	ask("not-mine", names.User("mallory"), pvc.UID)
	refused("not-mine")
	ask("stale", owner, "another-volume")
	refused("stale")

	// The pod is still shutting down: the request waits.
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "kept-leftover", Namespace: testNS},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{{Name: "c", Image: "img:1"}},
			Volumes: []corev1.Volume{{Name: "data", VolumeSource: corev1.VolumeSource{
				PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "kept-home"},
			}}},
		},
	}
	check(suite.c.Create(ctx, pod))
	ask(names.DiskDeletion(string(pvc.UID)), owner, pvc.UID)
	request := key(names.DiskDeletion(string(pvc.UID)))
	never := func() {
		t.Helper()
		check(suite.c.Get(ctx, request, &v1alpha1.DiskDeletion{}))
		check(suite.c.Get(ctx, key("kept-home"), pvc))
		if pvc.DeletionTimestamp != nil {
			t.Fatal("deleted while mounted")
		}
	}
	time.Sleep(2 * time.Second)
	never()
	check(suite.c.Delete(ctx, pod, client.GracePeriodSeconds(0)))
	eventually(t, "volume being deleted", func() bool {
		return suite.c.Get(ctx, key("kept-home"), pvc) == nil && pvc.DeletionTimestamp != nil
	})
	// Until it is gone the request stays, the disk stays listed, and the name stays blocked.
	check(suite.c.Get(ctx, request, &v1alpha1.DiskDeletion{}))
	check(suite.c.Create(ctx, newWS("kept", mine)))
	waitPhase(t, "kept", v1alpha1.PhaseError, "still being deleted")

	orig = pvc.DeepCopy()
	pvc.Finalizers = nil
	check(suite.c.Patch(ctx, pvc, client.MergeFrom(orig)))
	eventually(t, "request done", func() bool {
		return apierrors.IsNotFound(suite.c.Get(ctx, request, &v1alpha1.DiskDeletion{}))
	})
	eventually(t, "disk no longer listed", func() bool { return listed() == nil })
	// The waiting workspace gets a volume of its own.
	old := pvc.UID
	check(update(t, "kept", func(w *v1alpha1.Workspace) { w.Spec.PowerState = v1alpha1.PowerOff }))
	eventually(t, "new volume", func() bool {
		return suite.c.Get(ctx, key("kept-home"), pvc) == nil && pvc.UID != old && pvc.DeletionTimestamp == nil
	})
}
