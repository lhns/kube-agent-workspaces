// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"errors"
	"maps"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/names"
	"github.com/lhns/kube-agent-workspaces/internal/render"
)

var today = time.Date(2026, 3, 20, 12, 0, 0, 0, time.UTC)

// marked are the annotations of the volume "v-a", kept since `ago` before today and dated with
// `days`, by a controller that was always running.
func marked(ago time.Duration, days int) map[string]string {
	return redate(nil, "v-a", days, today.Add(-ago), time.Time{})
}

// of puts marks on a volume, as written on it.
func of(p *corev1.PersistentVolumeClaim, ago time.Duration, days int) {
	p.Annotations = marked(ago, days)
	p.Annotations[names.AnnotationKeptVolume] = string(p.UID)
}

func rfc(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func TestRedate(t *testing.T) {
	in := func(since, until time.Time, days string) map[string]string {
		return map[string]string{names.AnnotationKeptSince: rfc(since), names.AnnotationKeptUntil: rfc(until),
			names.AnnotationKeptDays: days, names.AnnotationKeptVolume: "v-a"}
	}
	with := func(m map[string]string, k, v string) map[string]string {
		m = maps.Clone(m)
		if v == "" {
			delete(m, k)
		} else {
			m[k] = v
		}
		return m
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
		"just below the limit":       {marked(14*day-time.Second, 14), 14, marked(14*day-time.Second, 14), false},
		"at the limit":               {marked(14*day, 14), 14, marked(14*day, 14), true},
		"weeks over, never deleted":  {marked(60*day, 14), 14, marked(60*day, 14), true},
		"since unreadable":           {with(marked(60*day, 14), names.AnnotationKeptSince, "yesterday"), 14, fresh(14), false},
		"since in the future":        {in(today.Add(time.Hour), ago(day), "14"), 14, fresh(14), false},
		"only an old since":          {map[string]string{names.AnnotationKeptSince: rfc(ago(99 * day))}, 14, fresh(14), false},
		"until unreadable":           {with(marked(60*day, 14), names.AnnotationKeptUntil, "0"), 14, fresh(14), false},
		"days unreadable":            {in(ago(99*day), ago(day), "x"), 14, fresh(14), false},
		"days zero":                  {in(ago(99*day), ago(day), "0"), 14, fresh(14), false},
		"of another volume":          {with(marked(60*day, 14), names.AnnotationKeptVolume, "before-the-backup"), 14, fresh(14), false},
		"of no volume":               {with(marked(60*day, 14), names.AnnotationKeptVolume, ""), 14, fresh(14), false},
		"until earlier than it can":  {in(ago(day), ago(day), "14"), 14, in(ago(day), ago(day).Add(14*day), "14"), false},
		"until extended by hand":     {in(ago(20*day), today.Add(5*day), "14"), 14, in(ago(20*day), today.Add(5*day), "14"), false},
		"raised":                     {marked(10*day, 14), 30, in(ago(10*day), ago(10*day).Add(30*day), "30"), false},
		"raised when already due":    {marked(20*day, 14), 30, in(ago(20*day), ago(20*day).Add(30*day), "30"), false},
		"lowered, long kept":         {marked(10*day, 14), 3, in(ago(10*day), today.Add(day), "3"), false},
		"lowered, overdue before":    {marked(60*day, 14), 3, in(ago(60*day), today.Add(day), "3"), false},
		"lowered, new enough":        {marked(time.Hour, 14), 3, in(ago(time.Hour), ago(time.Hour).Add(3*day), "3"), false},
		"raised, then same as grace": {in(ago(10*day), today.Add(day), "3"), 5, in(ago(10*day), today.Add(day), "5"), false},
	} {
		got := redate(tc.have, "v-a", tc.days, today, time.Time{})
		if !maps.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
		pvc := diskOf("a")
		pvc.Annotations = got
		if due(&pvc, tc.days, today, time.Time{}) != tc.due {
			t.Errorf("%s: due %v", name, !tc.due)
		}
	}
}

// Due says no to anything that redate has not written for this volume and setting.
func TestDue(t *testing.T) {
	is := func(a map[string]string, days int, started time.Time) bool {
		pvc := diskOf("a")
		pvc.Annotations = a
		return due(&pvc, days, today, started)
	}
	old := marked(20*day, 14)
	if !is(old, 14, time.Time{}) {
		t.Fatal("not due")
	}
	copied := maps.Clone(old)
	copied[names.AnnotationKeptVolume] = "another"
	early := maps.Clone(old)
	early[names.AnnotationKeptSince], early[names.AnnotationKeptUntil] = rfc(today.Add(-day)), rfc(today.Add(-time.Hour))
	for name, ok := range map[string]bool{
		"kept for ever":                     is(old, 0, time.Time{}),
		"lowered":                           is(old, 3, time.Time{}),
		"raised":                            is(old, 30, time.Time{}),
		"no marks":                          is(nil, 14, time.Time{}),
		"of another volume":                 is(copied, 14, time.Time{}),
		"a date without the days behind it": is(early, 14, time.Time{}),
		"missed while nothing ran":          is(old, 14, today.Add(-time.Hour)),
	} {
		if ok {
			t.Error(name)
		}
	}
}

// The date of a disk that was missed, or whose days were lowered, stays where it was first put,
// however often it is looked at and however often the controller restarts.
func TestMovedDateStays(t *testing.T) {
	old := marked(60*day, 14)
	for name, a := range map[string]map[string]string{
		"lowered": redate(old, "v-a", 3, today, time.Time{}),
		"missed":  redate(old, "v-a", 14, today, today.Add(-time.Minute)),
	} {
		days := 14
		if name == "lowered" {
			days = 3
		}
		pvc := diskOf("a")
		pvc.Annotations = a
		for _, later := range []time.Duration{time.Minute, 23 * time.Hour, day, 30 * day} {
			now := today.Add(later)
			// Where the date was missed before, restarted again and again, the last time only now.
			var started time.Time
			if name == "missed" {
				started = now
			}
			b := redate(a, "v-a", days, now, started)
			if !maps.Equal(a, b) || due(&pvc, days, now, started) != (later >= day) {
				t.Error(name, later, b)
			}
		}
	}
}

// A disk that fell due while no controller ran gets a day; one that falls due while it runs, or
// shortly before it was started but has had its day, does not.
func TestMissedDate(t *testing.T) {
	old := marked(20*day, 14) // its date was 6 days ago
	missed := redate(old, "v-a", 14, today, today.Add(-day))
	if missed[names.AnnotationKeptUntil] != rfc(today.Add(day)) || missed[names.AnnotationKeptGrace] != rfc(today) {
		t.Error("missed", missed)
	}
	if running := redate(old, "v-a", 14, today, today.Add(-10*day)); !maps.Equal(running, old) {
		t.Error("the controller was running", running)
	}
	// A new count has its own.
	again := maps.Clone(missed)
	again[names.AnnotationKeptSince] = "x"
	if got := redate(again, "v-a", 14, today, today); got[names.AnnotationKeptGrace] != "" {
		t.Error(got)
	}
}

func TestSooner(t *testing.T) {
	for _, c := range []struct{ a, b, want time.Duration }{
		{0, 0, 0}, {0, time.Hour, time.Hour}, {time.Hour, 0, time.Hour},
		{time.Hour, time.Second, time.Second}, {time.Second, time.Hour, time.Second},
	} {
		if got := sooner(c.a, c.b); got != c.want {
			t.Error(c, got)
		}
	}
}

// A User is looked at again when its next disk falls due, though nothing else happens.
func TestUserComesBackForTheDate(t *testing.T) {
	scheme, err := v1alpha1.Scheme()
	if err != nil {
		t.Fatal(err)
	}
	user := aliceUser()
	// A home volume that isn't theirs: the sync stops there, which needs no more of a cluster.
	foreign := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: render.Home{User: user.Name, Config: config.Home{Storage: "1Gi"}}.PVC().Name, Namespace: "ns"}}
	soon := vol("a", func(p *corev1.PersistentVolumeClaim) { of(p, 14*day-10*time.Second, 14) })
	for name, c := range map[string]struct {
		objs []client.Object
		want time.Duration
	}{"a disk due soon": {[]client.Object{soon}, 10 * time.Second}, "none": {nil, retry}} {
		cl := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(user).
			WithObjects(append(c.objs, user.DeepCopy(), foreign.DeepCopy())...).Build()
		r := keeper(cl, 14)
		r.Config.Home.Storage = "1Gi"
		result, err := r.Reconcile(t.Context(), reconcile.Request{NamespacedName: client.ObjectKeyFromObject(user)})
		if err != nil || result.RequeueAfter != c.want {
			t.Error(name, result.RequeueAfter, err)
		}
	}
}

// A restore asked for on the last day, while the controller's request is there, wins unless the
// volume is being deleted already.
func TestRestoreOnTheDueDay(t *testing.T) {
	setup := func(t *testing.T) (client.WithWatch, *DiskReconciler, reconcile.Request) {
		pvc := keptVolume(func(p *corev1.PersistentVolumeClaim) {
			of(p, 20*day, 14)
			p.Finalizers = []string{"kubernetes.io/pvc-protection"}
		})
		d := &v1alpha1.DiskDeletion{
			ObjectMeta: metav1.ObjectMeta{Name: names.ExpiredDisk("v-a"), Namespace: "ns", UID: "d",
				Annotations: map[string]string{names.AnnotationKeptSince: rfc(today.Add(-20 * day))}},
			Spec: v1alpha1.DiskDeletionSpec{User: names.User("alice"), Workspace: "a", VolumeUID: "v-a"},
		}
		c := fakeWith(t, pvc, d)
		return c, &DiskReconciler{applier: applier{Client: c, APIReader: c},
				Config: &config.Config{KeptDisks: config.KeptDisks{Days: 14}}, now: func() time.Time { return today }},
			reconcile.Request{NamespacedName: client.ObjectKeyFromObject(d)}
	}
	volume := func(t *testing.T, c client.Client) *corev1.PersistentVolumeClaim {
		pvc := &corev1.PersistentVolumeClaim{}
		if err := c.Get(t.Context(), client.ObjectKey{Namespace: "ns", Name: "a-home"}, pvc); err != nil {
			t.Fatal(err)
		}
		return pvc
	}
	for name, takeOver := range map[string]bool{"the workspace is only asked for": false, "the volume is taken over": true} {
		t.Run(name, func(t *testing.T) {
			c, deleter, req := setup(t)
			ws := restoring()
			if err := c.Create(t.Context(), ws.DeepCopy()); err != nil {
				t.Fatal(err)
			}
			r := &Reconciler{applier: applier{Client: c, APIReader: c}}
			if takeOver {
				if _, err := r.ensureVolume(t.Context(), ws, rendered(ws)); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := deleter.Reconcile(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			if volume(t, c).DeletionTimestamp != nil || len(requests(t, c)) != 0 {
				t.Fatal("the restore lost", requests(t, c))
			}
		})
	}
	t.Run("too late", func(t *testing.T) {
		c, deleter, req := setup(t)
		if _, err := deleter.Reconcile(t.Context(), req); err != nil {
			t.Fatal(err)
		}
		r := &Reconciler{applier: applier{Client: c, APIReader: c}}
		ws := restoring()
		_, err := r.ensureVolume(t.Context(), ws, rendered(ws))
		var b blocked
		if !errors.As(err, &b) || b.msg != "the disk to restore is being deleted and can't be brought back: delete this sandbox" {
			t.Fatal(err)
		}
		if volume(t, c).Labels[names.LabelUID] != "w-a" {
			t.Fatal("taken over")
		}
	})
}

func overdue(p *corev1.PersistentVolumeClaim) { of(p, 20*day, 14) }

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
	db := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "data-postgres-0", Namespace: "ns", UID: "v-a", Annotations: marked(99*day, 14)}}
	c := fakeWith(t, append(objs, db)...)
	disks, next, err := keeper(c, 14).disks(t.Context(), aliceUser())
	if err != nil {
		t.Fatal(err)
	}
	if next != 14*day {
		t.Error("next", next)
	}
	want := vol("fresh")
	of(want, 0, 14)
	if got := marksOf(t, c, "fresh-home"); !maps.Equal(got, want.Annotations) {
		t.Error("fresh", got)
	}
	for _, name := range []string{"used-home", "restoring-home", "waited-home"} {
		if got := marksOf(t, c, name); len(got) != 0 {
			t.Error(name, "keeps", got)
		}
	}
	for name, p := range foreign {
		if got := marksOf(t, c, p.Name); !maps.Equal(got, p.Annotations) {
			t.Errorf("a volume %s was touched: %v", name, got)
		}
	}
	if got := marksOf(t, c, db.Name); !maps.Equal(got, marked(99*day, 14)) {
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
		objs = append(objs, vol("d"+string(rune('a'+i%26))+string(rune('a'+i/26)), func(p *corev1.PersistentVolumeClaim) {
			p.UID = types.UID(p.Name)
		}, overdue))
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
		started         time.Time
	}{
		"kept long enough":                     {deleted: true},
		"not long enough":                      {volume: func(p *corev1.PersistentVolumeClaim) { of(p, 14*day-time.Second, 14) }, basis: rfc(today.Add(-14*day + time.Second))},
		"just long enough":                     {volume: func(p *corev1.PersistentVolumeClaim) { of(p, 14*day, 14) }, basis: rfc(today.Add(-14 * day)), deleted: true},
		"restored":                             {volume: func(p *corev1.PersistentVolumeClaim) { p.Annotations = nil }},
		"restored, deleted again":              {volume: func(p *corev1.PersistentVolumeClaim) { of(p, time.Minute, 14) }},
		"restored and deleted again, long ago": {volume: func(p *corev1.PersistentVolumeClaim) { of(p, 15*day, 14) }},
		"being restored":                       {extra: []client.Object{restored}},
		"its workspace exists":                 {extra: []client.Object{inNS("a", "w-a")}},
		"a workspace waits":                    {extra: []client.Object{inNS("a", "another")}},
		"setting absent or 0":                  {days: -1},
		"setting raised":                       {days: 30},
		"setting lowered":                      {days: 3},
		"marks of another volume, restored from a backup": {volume: func(p *corev1.PersistentVolumeClaim) { p.Annotations[names.AnnotationKeptVolume] = "before" }},
		"missed while nothing ran":                        {started: today.Add(-time.Hour)},
		"mounted":                                         {extra: []client.Object{mounting}, waits: true},
		"another volume":                                  {volume: func(p *corev1.PersistentVolumeClaim) { p.UID = "later" }},
		"a home server's":                                 {volume: notDisks["a home server's"]},
		"unlabelled":                                      {volume: notDisks["unlabelled"]},
		"without its basis":                               {withoutItsBasis: true},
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
				Config: &config.Config{KeptDisks: config.KeptDisks{Days: tc.days}}, now: func() time.Time { return today }, started: tc.started}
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
