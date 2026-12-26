// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"maps"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

var today = time.Date(2026, 3, 20, 12, 0, 0, 0, time.UTC)

// marks of a volume kept since `ago` before today, dated with `days`.
func marks(ago time.Duration, days int) map[string]string {
	return redate(nil, days, today.Add(-ago))
}

func rfc(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func TestRedate(t *testing.T) {
	in := func(since, until time.Time, days string) map[string]string {
		return map[string]string{names.AnnotationKeptSince: rfc(since), names.AnnotationKeptUntil: rfc(until), names.AnnotationKeptDays: days}
	}
	ago := func(d time.Duration) time.Time { return today.Add(-d) }
	fresh := func(days int) map[string]string {
		return in(today, today.Add(time.Duration(days)*day), map[int]string{3: "3", 14: "14"}[days])
	}
	for name, tc := range map[string]struct {
		have map[string]string
		days int
		want map[string]string
		due  bool
	}{
		"first seen":                 {nil, 14, fresh(14), false},
		"just below the limit":       {marks(14*day-time.Second, 14), 14, marks(14*day-time.Second, 14), false},
		"at the limit":               {marks(14*day, 14), 14, marks(14*day, 14), true},
		"weeks over, never deleted":  {marks(60*day, 14), 14, marks(60*day, 14), true},
		"since unreadable":           {map[string]string{names.AnnotationKeptSince: "yesterday", names.AnnotationKeptUntil: rfc(ago(day)), names.AnnotationKeptDays: "14"}, 14, fresh(14), false},
		"since in the future":        {in(today.Add(time.Hour), ago(day), "14"), 14, fresh(14), false},
		"only an old since":          {map[string]string{names.AnnotationKeptSince: rfc(ago(99 * day))}, 14, fresh(14), false},
		"until unreadable":           {map[string]string{names.AnnotationKeptSince: rfc(ago(99 * day)), names.AnnotationKeptUntil: "0", names.AnnotationKeptDays: "14"}, 14, fresh(14), false},
		"days unreadable":            {in(ago(99*day), ago(day), "x"), 14, fresh(14), false},
		"days zero":                  {in(ago(99*day), ago(day), "0"), 14, fresh(14), false},
		"until earlier than it can":  {in(ago(day), ago(day), "14"), 14, in(ago(day), ago(day).Add(14*day), "14"), false},
		"until extended by hand":     {in(ago(20*day), today.Add(5*day), "14"), 14, in(ago(20*day), today.Add(5*day), "14"), false},
		"raised":                     {marks(10*day, 14), 30, in(ago(10*day), ago(10*day).Add(30*day), "30"), false},
		"raised when already due":    {marks(20*day, 14), 30, in(ago(20*day), ago(20*day).Add(30*day), "30"), false},
		"lowered, long kept":         {marks(10*day, 14), 3, in(ago(10*day), today.Add(day), "3"), false},
		"lowered, overdue before":    {marks(60*day, 14), 3, in(ago(60*day), today.Add(day), "3"), false},
		"lowered, new enough":        {marks(time.Hour, 14), 3, in(ago(time.Hour), ago(time.Hour).Add(3*day), "3"), false},
		"raised, then same as grace": {in(ago(10*day), today.Add(day), "3"), 5, in(ago(10*day), today.Add(day), "5"), false},
	} {
		got := redate(tc.have, tc.days, today)
		if !maps.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
		if due(got, tc.days, today) != tc.due {
			t.Errorf("%s: due %v", name, !tc.due)
		}
	}
}

// Due says no to anything that redate has not written for this setting.
func TestDue(t *testing.T) {
	old := marks(20*day, 14)
	if !due(old, 14, today) {
		t.Fatal("not due")
	}
	for name, ok := range map[string]bool{
		"kept for ever": due(old, 0, today),
		"lowered":       due(old, 3, today),
		"raised":        due(old, 30, today),
		"no marks":      due(nil, 14, today),
		"a date without the days behind it": due(map[string]string{
			names.AnnotationKeptSince: rfc(today.Add(-day)), names.AnnotationKeptUntil: rfc(today.Add(-time.Hour)), names.AnnotationKeptDays: "14"}, 14, today),
	} {
		if ok {
			t.Error(name)
		}
	}
}

// The lowered date stays where it was first put, however often it is looked at.
func TestLoweredDateStays(t *testing.T) {
	a := redate(marks(60*day, 14), 3, today)
	for _, later := range []time.Duration{time.Minute, 23 * time.Hour, day} {
		if b := redate(a, 3, today.Add(later)); !maps.Equal(a, b) || due(b, 3, today.Add(later)) != (later >= day) {
			t.Error(later, b)
		}
	}
}

func overdue(p *corev1.PersistentVolumeClaim) { p.Annotations = marks(20*day, 14) }

func keeper(c client.Client, days int) *UserReconciler {
	return &UserReconciler{
		applier: applier{Client: c, APIReader: c}, Config: &config.Config{KeptDisks: config.KeptDisks{Days: days}},
		now: func() time.Time { return today },
	}
}

func aliceUser() *v1alpha1.User {
	return &v1alpha1.User{ObjectMeta: metav1.ObjectMeta{Name: names.User("alice"), Namespace: "ns"}, Spec: v1alpha1.UserSpec{Name: "alice"}}
}

func vol(ws string, mod ...func(*corev1.PersistentVolumeClaim)) *corev1.PersistentVolumeClaim {
	pvc := diskOf(ws, mod...)
	pvc.Namespace = "ns"
	return &pvc
}

func inNS(name, uid string) *v1alpha1.Workspace {
	ws := wsOf(name, uid)
	ws.Namespace = "ns"
	ws.Spec.Owner = "alice"
	return &ws
}

func marksOf(t *testing.T, c client.Client, name string) map[string]string {
	t.Helper()
	pvc := &corev1.PersistentVolumeClaim{}
	if err := c.Get(t.Context(), client.ObjectKey{Namespace: "ns", Name: name}, pvc); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, k := range keptAnnotations {
		if v, ok := pvc.Annotations[k]; ok {
			out[k] = v
		}
	}
	return out
}

func requests(t *testing.T, c client.Client) []v1alpha1.DiskDeletion {
	t.Helper()
	var list v1alpha1.DiskDeletionList
	if err := c.List(t.Context(), &list); err != nil {
		t.Fatal(err)
	}
	return list.Items
}

// The controller dates the kept disks of a user, and touches no other volume.
func TestKeepDatesOnlyKeptDisks(t *testing.T) {
	restoring := inNS("restoring", "new")
	restoring.Spec.RestoreVolumeUID = "v-restoring"
	objs := []client.Object{
		vol("fresh"), vol("overdue", overdue),
		// In use, restored in time, or waited for: whatever was on them goes.
		vol("used", overdue), inNS("used", "w-used"),
		vol("restoring", overdue), restoring,
		vol("waited", overdue), inNS("waited", "another"),
	}
	foreign := map[string]*corev1.PersistentVolumeClaim{}
	for name, mod := range notDisks {
		p := vol(name[:1]+"x", mod, overdue)
		switch name {
		case "under other names":
			p.Name = "kaw-litellm-postgres"
		case "a home server's":
			p.Name = "home-alice"
		default:
			p.Name, p.Labels[names.LabelName] = "n"+string(rune('a'+len(foreign)))+"-home", "n"+string(rune('a'+len(foreign)))
		}
		foreign[name] = p
		objs = append(objs, p)
	}
	// LiteLLM's database has none of our labels at all.
	db := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "data-postgres-0", Namespace: "ns", Annotations: marks(99*day, 14)}}
	c := fakeWith(t, append(objs, db)...)
	disks, next, err := keeper(c, 14).disks(t.Context(), aliceUser())
	if err != nil {
		t.Fatal(err)
	}
	if next != 14*day {
		t.Error("next", next)
	}
	if got := marksOf(t, c, "fresh-home"); !maps.Equal(got, marks(0, 14)) {
		t.Error("fresh", got)
	}
	for _, name := range []string{"used-home", "restoring-home", "waited-home"} {
		if got := marksOf(t, c, name); len(got) != 0 {
			t.Error(name, "keeps", got)
		}
	}
	for name, p := range foreign {
		if got := marksOf(t, c, p.Name); !maps.Equal(got, marks(20*day, 14)) {
			t.Errorf("a volume %s was touched: %v", name, got)
		}
	}
	if got := marksOf(t, c, db.Name); !maps.Equal(got, marks(99*day, 14)) {
		t.Error("the database was touched", got)
	}
	all := requests(t, c)
	if len(all) != 1 || all[0].Name != "expired-v-overdue" || all[0].Annotations[names.AnnotationKeptSince] != rfc(today.Add(-20*day)) ||
		all[0].Spec != (v1alpha1.DiskDeletionSpec{User: names.User("alice"), Workspace: "overdue", VolumeUID: "v-overdue"}) {
		t.Fatal(all)
	}
	for _, d := range disks {
		switch d.Name {
		case "fresh":
			if d.DeletesAt == nil || !d.DeletesAt.Time.Equal(today.Add(14*day)) {
				t.Error(d.DeletesAt)
			}
		case "waited":
			if d.DeletesAt != nil {
				t.Error("waited", d.DeletesAt)
			}
		}
	}
}

func TestKeepForEver(t *testing.T) {
	c := fakeWith(t, vol("old", overdue), vol("new"))
	disks, next, err := keeper(c, 0).disks(t.Context(), aliceUser())
	if err != nil || next != 0 || len(disks) != 2 {
		t.Fatal(disks, next, err)
	}
	for _, d := range disks {
		if d.DeletesAt != nil {
			t.Error("dated", d)
		}
	}
	// Nothing is left to count from when it is turned on.
	if len(marksOf(t, c, "old-home"))+len(marksOf(t, c, "new-home")) != 0 || len(requests(t, c)) != 0 {
		t.Error("marked or asked")
	}
}

// The clean-up is not bounded by what is listed.
func TestKeepMoreThanAreListed(t *testing.T) {
	var objs []client.Object
	for i := range maxDisks + 20 {
		objs = append(objs, vol("d"+string(rune('a'+i%26))+string(rune('a'+i/26)), overdue, func(p *corev1.PersistentVolumeClaim) {
			p.UID = types.UID(p.Name)
		}))
	}
	c := fakeWith(t, objs...)
	disks, _, err := keeper(c, 14).disks(t.Context(), aliceUser())
	if err != nil || len(disks) != maxDisks || len(requests(t, c)) != maxDisks+20 {
		t.Fatal(len(disks), len(requests(t, c)), err)
	}
}

// From the controller's own request to the volume.
func TestDeleteByAge(t *testing.T) {
	alice := names.User("alice")
	basis := rfc(today.Add(-20 * day))
	mounting := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "ns"},
		Spec: corev1.PodSpec{Volumes: []corev1.Volume{{Name: "home", VolumeSource: corev1.VolumeSource{
			PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "a-home"},
		}}}},
	}
	restored := inNS("a", "new")
	restored.Spec.RestoreVolumeUID = "v-a"
	for name, tc := range map[string]struct {
		volume          func(*corev1.PersistentVolumeClaim)
		extra           []client.Object
		basis           string
		days            int
		deleted, waits  bool
		withoutItsBasis bool
	}{
		"kept long enough":                     {deleted: true},
		"not long enough":                      {volume: func(p *corev1.PersistentVolumeClaim) { p.Annotations = marks(14*day-time.Second, 14) }, basis: rfc(today.Add(-14*day + time.Second))},
		"just long enough":                     {volume: func(p *corev1.PersistentVolumeClaim) { p.Annotations = marks(14*day, 14) }, basis: rfc(today.Add(-14 * day)), deleted: true},
		"restored":                             {volume: func(p *corev1.PersistentVolumeClaim) { p.Annotations = nil }},
		"restored, deleted again":              {volume: func(p *corev1.PersistentVolumeClaim) { p.Annotations = marks(time.Minute, 14) }},
		"restored and deleted again, long ago": {volume: func(p *corev1.PersistentVolumeClaim) { p.Annotations = marks(15*day, 14) }},
		"being restored":                       {extra: []client.Object{restored}},
		"its workspace exists":                 {extra: []client.Object{inNS("a", "w-a")}},
		"a workspace waits":                    {extra: []client.Object{inNS("a", "another")}},
		"setting absent or 0":                  {days: -1},
		"setting raised":                       {days: 30},
		"setting lowered":                      {days: 3},
		"mounted":                              {extra: []client.Object{mounting}, waits: true},
		"another volume":                       {volume: func(p *corev1.PersistentVolumeClaim) { p.UID = "later" }},
		"a home server's":                      {volume: notDisks["a home server's"]},
		"unlabelled":                           {volume: notDisks["unlabelled"]},
		"without its basis":                    {withoutItsBasis: true},
	} {
		t.Run(name, func(t *testing.T) {
			pvc := vol("a", overdue)
			if tc.volume != nil {
				tc.volume(pvc)
			}
			if tc.basis == "" {
				tc.basis = basis
			}
			switch tc.days {
			case 0:
				tc.days = 14
			case -1:
				tc.days = 0
			}
			d := &v1alpha1.DiskDeletion{
				ObjectMeta: metav1.ObjectMeta{Name: names.ExpiredDisk("v-a"), Namespace: "ns", UID: "d",
					Annotations: map[string]string{names.AnnotationKeptSince: tc.basis}},
				Spec: v1alpha1.DiskDeletionSpec{User: alice, Workspace: "a", VolumeUID: "v-a"},
			}
			if tc.withoutItsBasis {
				d.Annotations = nil
			}
			c := fakeWith(t, append(tc.extra, pvc, d)...)
			r := &DiskReconciler{applier: applier{Client: c, APIReader: c},
				Config: &config.Config{KeptDisks: config.KeptDisks{Days: tc.days}}, now: func() time.Time { return today }}
			result, err := r.Reconcile(t.Context(), reconcile.Request{NamespacedName: client.ObjectKeyFromObject(d)})
			if err != nil {
				t.Fatal(err)
			}
			err = c.Get(t.Context(), client.ObjectKeyFromObject(pvc), &corev1.PersistentVolumeClaim{})
			if client.IgnoreNotFound(err) != nil || (err != nil) != tc.deleted {
				t.Fatal("deleted:", err != nil)
			}
			// Refused requests go; done and waiting ones come back.
			if left := len(requests(t, c)) == 1; left != (tc.deleted || tc.waits) || (result.RequeueAfter > 0) != left {
				t.Error("request left:", left, result.RequeueAfter)
			}
		})
	}
}

// A volume that a restore took over after it was listed is not dated: the patch is bound to what
// was read.
func TestKeepDoesNotMarkWhatChanged(t *testing.T) {
	c := fakeWith(t, keptVolume())
	listed := &corev1.PersistentVolumeClaim{}
	if err := c.Get(t.Context(), client.ObjectKey{Namespace: "ns", Name: "a-home"}, listed); err != nil {
		t.Fatal(err)
	}
	r := &Reconciler{applier: applier{Client: c, APIReader: c}}
	ws := restoring()
	if _, err := r.ensureVolume(t.Context(), ws, rendered(ws)); err != nil {
		t.Fatal(err)
	}
	if _, err := keeper(c, 14).keep(t.Context(), listed, nil); !apierrors.IsConflict(err) {
		t.Fatal(err)
	}
	if got := marksOf(t, c, "a-home"); len(got) != 0 || len(requests(t, c)) != 0 {
		t.Error("marked", got)
	}
}

// The restore takes the count off in the same patch that takes the volume over, and a workspace
// in use clears what is left of one.
func TestUseEndsTheCount(t *testing.T) {
	c := fakeWith(t, keptVolume(overdue))
	r := &Reconciler{applier: applier{Client: c, APIReader: c}}
	ws := restoring()
	if _, err := r.ensureVolume(t.Context(), ws, rendered(ws)); err != nil {
		t.Fatal(err)
	}
	if got := marksOf(t, c, "a-home"); len(got) != 0 {
		t.Error("restored with", got)
	}

	used := inNS("a", "w-a")
	c = fakeWith(t, keptVolume(overdue), used)
	r = &Reconciler{applier: applier{Client: c, APIReader: c}}
	if err := r.markVolume(t.Context(), used); err != nil {
		t.Fatal(err)
	}
	if got := marksOf(t, c, "a-home"); len(got) != 0 {
		t.Error("in use with", got)
	}
}
