// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// What a ResourceQuota of the namespace refuses is told in plain words (R6, S4) and asked for
// again at a steady pace: no watch says when there is room again.

// growRefused begins the warning about a disk the quota doesn't let grow.
const growRefused = "The disk can't be enlarged yet. "

// quotaRetry is how long after a refusal by a quota it is asked again.
var quotaRetry = 10 * time.Second

const (
	// reasonNoRoom is the reason of the Ready condition of what waits for room.
	reasonNoRoom = "NoRoom"
	// retryAnnotation nudges the controllers that make the pods: they back off for up to a
	// quarter of an hour, and an update of their object has them try at once.
	retryAnnotation = "workspaces.lhns.github.io/retry"
)

const quotaList = `([\w./-]+=\w[\w.+-]*(?:,[\w./-]+=\w[\w.+-]*)*)`

// The API server's words: "exceeded quota: NAME, requested: a=1,b=2, used: …, limited: …".
var exceededQuota = regexp.MustCompile(`exceeded quota: [^,]+, requested: ` + quotaList + `, used: ` + quotaList + `, limited: ` + quotaList)

// quotaHelp is what the reader of a sentence can do.
type quotaHelp struct{ what, disk, compute string }

var (
	sandboxHelp = quotaHelp{
		what:    "this sandbox",
		disk:    "Delete one of your deleted sandboxes for good under Sandboxes, or ask the administrator for more.",
		compute: "Stop another sandbox, or ask the administrator for more.",
	}
	// Without a home server there is no Sandboxes page.
	homeHelp = quotaHelp{what: "your home server", disk: "Ask the administrator for more.", compute: "Ask the administrator for more."}
)

// quotaMessage is the sentence for a refusal by a quota found in text, or false.
func quotaMessage(text string, help quotaHelp) (string, bool) {
	m := exceededQuota.FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	list := func(s string) map[string]resource.Quantity {
		out := map[string]resource.Quantity{}
		for _, pair := range strings.Split(s, ",") {
			key, value, _ := strings.Cut(pair, "=")
			if q, err := resource.ParseQuantity(value); err == nil {
				out[key] = q
			}
		}
		return out
	}
	requested, used, limited := list(m[1]), list(m[2]), list(m[3])
	// Only what was refused is listed; the first one is enough to act on.
	key, _, _ := strings.Cut(m[3], "=")
	q := func(l map[string]resource.Quantity) *resource.Quantity { v := l[key]; return &v }
	r, u, l := q(requested), q(used), q(limited)
	switch {
	case strings.HasSuffix(key, "persistentvolumeclaims"):
		return fmt.Sprintf("There is no room for another disk: %d of %d are used. %s", u.Value(), l.Value(), help.disk), true
	case strings.HasSuffix(key, "requests.storage"):
		return fmt.Sprintf("There is no room for %s of disk: %s of %s are used. %s", bytesText(r), bytesText(u), bytesText(l), help.disk), true
	case key == "pods" || key == "count/pods":
		return fmt.Sprintf("There is no room to start %s: %d of %d pods are running. %s", help.what, u.Value(), l.Value(), help.compute), true
	case strings.HasSuffix(key, "memory"):
		return fmt.Sprintf("There is no memory left to start %s: %s of %s are in use, and it needs %s. %s",
			help.what, bytesText(u), bytesText(l), bytesText(r), help.compute), true
	case strings.HasSuffix(key, "cpu"):
		return fmt.Sprintf("There is no CPU left to start %s: %s of %s cores are in use, and it needs %s. %s",
			help.what, coresText(u), coresText(l), coresText(r), help.compute), true
	}
	return fmt.Sprintf("A limit of the cluster is reached: %s of %s %s are used. Ask the administrator for more.",
		u.String(), l.String(), key[strings.LastIndexAny(key, "/.")+1:]), true
}

func decimal(v float64) string {
	return strings.TrimSuffix(fmt.Sprintf("%.1f", math.Round(v*10)/10), ".0")
}

// bytesText writes a size as the pages do: GB for what Kubernetes calls Gi.
func bytesText(q *resource.Quantity) string {
	v := float64(q.Value())
	if v != 0 && v < 1<<30 {
		return decimal(v/(1<<20)) + " MB"
	}
	return decimal(v/(1<<30)) + " GB"
}

func coresText(q *resource.Quantity) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.2f", float64(q.MilliValue())/1000), "0"), ".")
}

// replicaFailure is why a Deployment's pods are refused, or "".
func replicaFailure(d *appsv1.Deployment) string {
	if d == nil {
		return ""
	}
	for _, c := range d.Status.Conditions {
		if c.Type == appsv1.DeploymentReplicaFailure && c.Status == corev1.ConditionTrue {
			return c.Message
		}
	}
	return ""
}

// nudge has the controller of obj try again, at most once every quotaRetry.
func nudge(ctx context.Context, c client.Client, obj client.Object) error {
	patch := fmt.Sprintf(`{"metadata":{"annotations":{%q:"%d"}}}`, retryAnnotation, time.Now().Truncate(quotaRetry).Unix())
	return client.IgnoreNotFound(c.Patch(ctx, obj, client.RawPatch(types.MergePatchType, []byte(patch))))
}

// nudgePods has the pods refused by a quota asked for again.
func (r *Reconciler) nudgePods(ctx context.Context, obs observed, help quotaHelp) error {
	if _, ok := quotaMessage(replicaFailure(obs.deployment), help); ok {
		if err := nudge(ctx, r.Client, obs.deployment.DeepCopy()); err != nil {
			return err
		}
	}
	if _, ok := quotaMessage(readyMessage(obs.sandbox), help); ok {
		obj := &unstructured.Unstructured{}
		obj.SetGroupVersionKind(sandboxGVK)
		obj.SetNamespace(obs.sandbox.GetNamespace())
		obj.SetName(obs.sandbox.GetName())
		return nudge(ctx, r.Client, obj)
	}
	return nil
}
