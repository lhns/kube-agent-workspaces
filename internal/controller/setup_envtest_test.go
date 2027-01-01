// SPDX-License-Identifier: Apache-2.0

// controller-runtime's envtest does not build on Windows.
//go:build !windows

package controller

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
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
