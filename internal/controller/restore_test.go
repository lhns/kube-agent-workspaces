// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"errors"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
	"github.com/lhns/kube-agent-workspaces/internal/render"
)

// restoring is alice's new workspace "a", which names a disk to take over.
func restoring() *v1alpha1.Workspace {
	return &v1alpha1.Workspace{
		ObjectMeta: metav1.ObjectMeta{Name: "a", Namespace: "ns", UID: "new"},
		Spec:       v1alpha1.WorkspaceSpec{Owner: "alice", RestoreVolumeUID: "v-a"},
	}
}

func rendered(ws *v1alpha1.Workspace) render.Workspace {
	return render.Workspace{
		Name: ws.Name, Namespace: ws.Namespace, UID: string(ws.UID), Owner: names.User(ws.Spec.Owner),
		Profile: config.Profile{Storage: "1Gi"},
	}
}

func fakeWith(t *testing.T, objs ...client.Object) client.WithWatch {
	t.Helper()
	scheme, err := v1alpha1.Scheme()
	if err != nil {
		t.Fatal(err)
	}
	return fake.NewClientBuilder().WithScheme(scheme).WithObjects(objs...).Build()
}

func keptVolume(mod ...func(*corev1.PersistentVolumeClaim)) *corev1.PersistentVolumeClaim {
	pvc := diskOf("a", mod...)
	pvc.Namespace = "ns"
	return &pvc
}

func TestRestore(t *testing.T) {
	now := metav1.Now()
	mounting := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "leftover", Namespace: "ns"},
		Spec: corev1.PodSpec{Volumes: []corev1.Volume{{Name: "data", VolumeSource: corev1.VolumeSource{
			PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "a-home"},
		}}}},
	}
	for name, tc := range map[string]struct {
		volume        *corev1.PersistentVolumeClaim
		extra         []client.Object
		blocked, wait string
	}{
		"takes over":     {volume: keptVolume()},
		"no volume":      {blocked: "does not exist"},
		"another volume": {volume: keptVolume(func(p *corev1.PersistentVolumeClaim) { p.UID = "other" }), blocked: "another one"},
		"another user's": {volume: keptVolume(func(p *corev1.PersistentVolumeClaim) { p.Labels[names.LabelOwner] = names.User("bob") }), blocked: "not a disk of this user"},
		"without owner":  {volume: keptVolume(func(p *corev1.PersistentVolumeClaim) { delete(p.Labels, names.LabelOwner) }), blocked: "not a disk of this user"},
		"going": {volume: keptVolume(func(p *corev1.PersistentVolumeClaim) {
			p.DeletionTimestamp, p.Finalizers = &now, []string{"kubernetes.io/pvc-protection"}
		}), blocked: "being deleted"},
		"still mounted": {volume: keptVolume(), extra: []client.Object{mounting}, wait: "pod leftover"},
	} {
		t.Run(name, func(t *testing.T) {
			objs := tc.extra
			if tc.volume != nil {
				objs = append(objs, tc.volume)
			}
			c := fakeWith(t, objs...)
			r := &Reconciler{applier: applier{Client: c, APIReader: c}}
			ws := restoring()
			_, err := r.ensureVolume(t.Context(), ws, rendered(ws))
			var b blocked
			var p pending
			switch {
			case tc.blocked != "":
				if !errors.As(err, &b) || !strings.Contains(b.msg, tc.blocked) {
					t.Fatal(err)
				}
			case tc.wait != "":
				if !errors.As(err, &p) || !strings.Contains(p.msg, tc.wait) {
					t.Fatal(err)
				}
			case err != nil:
				t.Fatal(err)
			}
			pvc := &corev1.PersistentVolumeClaim{}
			err = c.Get(t.Context(), client.ObjectKey{Namespace: "ns", Name: "a-home"}, pvc)
			if tc.volume == nil {
				// Never an empty volume in place of the one asked for.
				if !apierrors.IsNotFound(err) {
					t.Fatal("a volume was made", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := "w-a"
			if tc.blocked == "" && tc.wait == "" {
				want = "new"
			}
			if got := pvc.Labels[names.LabelUID]; got != want {
				t.Errorf("volume belongs to %s, want %s", got, want)
			}
		})
	}
}

// seen answers reads of the volume with what was there before.
type seen struct {
	client.Reader
	pvc *corev1.PersistentVolumeClaim
}

func (s seen) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if pvc, ok := obj.(*corev1.PersistentVolumeClaim); ok {
		s.pvc.DeepCopyInto(pvc)
		return nil
	}
	return s.Reader.Get(ctx, key, obj, opts...)
}

// A deletion asked for and a restore, each decided on the same volume: one of them wins.
func TestRestoreAndDeletionExclude(t *testing.T) {
	setup := func(t *testing.T) (client.WithWatch, *corev1.PersistentVolumeClaim, *v1alpha1.DiskDeletion) {
		d := &v1alpha1.DiskDeletion{
			ObjectMeta: metav1.ObjectMeta{Name: "disk-v-a", Namespace: "ns", UID: "d"},
			Spec:       v1alpha1.DiskDeletionSpec{User: names.User("alice"), Workspace: "a", VolumeUID: "v-a"},
		}
		// As a volume in use: its deletion only marks it.
		c := fakeWith(t, keptVolume(func(p *corev1.PersistentVolumeClaim) {
			p.Finalizers = []string{"kubernetes.io/pvc-protection"}
		}), d)
		before := &corev1.PersistentVolumeClaim{}
		if err := c.Get(t.Context(), client.ObjectKey{Namespace: "ns", Name: "a-home"}, before); err != nil {
			t.Fatal(err)
		}
		return c, before, d
	}
	volume := func(t *testing.T, c client.Client) *corev1.PersistentVolumeClaim {
		pvc := &corev1.PersistentVolumeClaim{}
		if err := c.Get(t.Context(), client.ObjectKey{Namespace: "ns", Name: "a-home"}, pvc); err != nil {
			t.Fatal(err)
		}
		return pvc
	}

	t.Run("restored first", func(t *testing.T) {
		c, before, d := setup(t)
		r := &Reconciler{applier: applier{Client: c, APIReader: c}}
		ws := restoring()
		if _, err := r.ensureVolume(t.Context(), ws, rendered(ws)); err != nil {
			t.Fatal(err)
		}
		deleter := &DiskReconciler{applier: applier{Client: c, APIReader: seen{c, before}}, Config: &config.Config{}}
		result, err := deleter.Reconcile(t.Context(), reconcile.Request{NamespacedName: client.ObjectKeyFromObject(d)})
		if err != nil || result.RequeueAfter == 0 {
			t.Fatal(result, err)
		}
		if volume(t, c).DeletionTimestamp != nil {
			t.Fatal("the restored volume is being deleted")
		}
	})
	t.Run("deleted first", func(t *testing.T) {
		c, before, d := setup(t)
		deleter := &DiskReconciler{applier: applier{Client: c, APIReader: c}, Config: &config.Config{}}
		if _, err := deleter.Reconcile(t.Context(), reconcile.Request{NamespacedName: client.ObjectKeyFromObject(d)}); err != nil {
			t.Fatal(err)
		}
		r := &Reconciler{applier: applier{Client: c, APIReader: seen{c, before}}}
		ws := restoring()
		if _, err := r.ensureVolume(t.Context(), ws, rendered(ws)); !apierrors.IsConflict(err) {
			t.Fatal(err)
		}
		if pvc := volume(t, c); pvc.DeletionTimestamp == nil || pvc.Labels[names.LabelUID] != "w-a" {
			t.Fatal("the deleted volume was taken over", pvc.Labels)
		}
	})
}

func TestMarkVolume(t *testing.T) {
	pvc := keptVolume(func(p *corev1.PersistentVolumeClaim) { delete(p.Labels, names.LabelOwner) })
	ws := restoring()
	ws.UID = "w-a"
	ws.Spec = v1alpha1.WorkspaceSpec{Owner: "alice", Repository: &v1alpha1.Repository{URL: "https://x.com/a", Ref: "v1"}}
	c := fakeWith(t, pvc, ws)
	r := &Reconciler{applier: applier{Client: c, APIReader: c}}
	for range 2 {
		if err := r.markVolume(t.Context(), ws); err != nil {
			t.Fatal(err)
		}
	}
	cur := &corev1.PersistentVolumeClaim{}
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(pvc), cur); err != nil {
		t.Fatal(err)
	}
	if cur.Labels[names.LabelOwner] != names.User("alice") || cur.Annotations[names.AnnotationRepository] != "https://x.com/a" ||
		cur.Annotations[names.AnnotationRef] != "v1" {
		t.Error(cur.Labels, cur.Annotations)
	}
}

// An empty spec.storage takes the size the volume has, not the profile's; a set one stays.
func TestFillStorage(t *testing.T) {
	for set, want := range map[string]string{"": "2Gi", "3Gi": "3Gi"} {
		ws := restoring()
		ws.UID, ws.Spec = "w-a", v1alpha1.WorkspaceSpec{Owner: "alice", Storage: set}
		c := fakeWith(t, keptVolume(), ws)
		r := &Reconciler{applier: applier{Client: c, APIReader: c}}
		if err := r.markVolume(t.Context(), ws); err != nil {
			t.Fatal(err)
		}
		cur := &v1alpha1.Workspace{}
		if err := c.Get(t.Context(), client.ObjectKeyFromObject(ws), cur); err != nil {
			t.Fatal(err)
		}
		if cur.Spec.Storage != want || ws.Spec.Storage != want {
			t.Errorf("%q became %q and %q, want %q", set, cur.Spec.Storage, ws.Spec.Storage, want)
		}
	}
}
