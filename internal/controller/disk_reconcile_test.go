// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

// The envtest covers this against an API server; this runs everywhere.
func TestDiskReconcile(t *testing.T) {
	scheme, err := v1alpha1.Scheme()
	if err != nil {
		t.Fatal(err)
	}
	mounting := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "ns"},
		Spec: corev1.PodSpec{Volumes: []corev1.Volume{{Name: "home", VolumeSource: corev1.VolumeSource{
			PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: names.Volume("a")},
		}}}},
	}
	used := wsOf("a", "w-a")
	used.Namespace = "ns"
	for name, c := range map[string]struct {
		uid                    types.UID
		extra                  []client.Object
		volume, request, again bool // what is left, and whether it comes back
	}{
		"deletes":              {uid: "v-a", request: true, again: true},
		"another volume's UID": {uid: "old", volume: true},
		"its workspace exists": {uid: "v-a", extra: []client.Object{&used}, volume: true},
		"still mounted":        {uid: "v-a", extra: []client.Object{mounting}, volume: true, request: true, again: true},
	} {
		t.Run(name, func(t *testing.T) {
			pvc := diskOf("a")
			pvc.Namespace = "ns"
			d := &v1alpha1.DiskDeletion{
				ObjectMeta: metav1.ObjectMeta{Name: names.DiskDeletion(string(c.uid)), Namespace: "ns", UID: "d"},
				Spec:       v1alpha1.DiskDeletionSpec{User: names.User("alice"), Workspace: "a", VolumeUID: c.uid},
			}
			cl := fake.NewClientBuilder().WithScheme(scheme).WithObjects(append(c.extra, &pvc, d)...).Build()
			r := &DiskReconciler{applier: applier{Client: cl, APIReader: cl}, Config: &config.Config{}}
			req := reconcile.Request{NamespacedName: client.ObjectKeyFromObject(d)}
			result, err := r.Reconcile(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			left := func(o client.Object, name string) bool {
				err := cl.Get(t.Context(), client.ObjectKey{Namespace: "ns", Name: name}, o)
				if client.IgnoreNotFound(err) != nil {
					t.Fatal(err)
				}
				return err == nil
			}
			volume, request := left(&corev1.PersistentVolumeClaim{}, pvc.Name), left(&v1alpha1.DiskDeletion{}, d.Name)
			if volume != c.volume || request != c.request || (result.RequeueAfter > 0) != c.again {
				t.Fatal("volume", volume, "request", request, "again", result.RequeueAfter)
			}
			// The request goes once the volume is gone.
			if !volume && request {
				if _, err := r.Reconcile(t.Context(), req); err != nil || left(&v1alpha1.DiskDeletion{}, d.Name) {
					t.Fatal("request stays", err)
				}
			}
		})
	}
}
