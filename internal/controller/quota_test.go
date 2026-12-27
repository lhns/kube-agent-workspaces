// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"strings"
	"testing"
)

func TestQuotaMessage(t *testing.T) {
	refused := func(object, requested, used, limited string) string {
		return object + ` is forbidden: exceeded quota: agent-workspaces, requested: ` + requested + `, used: ` + used + `, limited: ` + limited
	}
	for in, want := range map[string]string{
		refused(`persistentvolumeclaims "test6-home"`, "persistentvolumeclaims=1", "persistentvolumeclaims=8", "persistentvolumeclaims=8"):                                                                                  "There is no room for another disk: 8 of 8 are used. Delete one of your deleted sandboxes for good under Sandboxes, or ask the administrator for more.",
		refused(`persistentvolumeclaims "a-home"`, "requests.storage=10Gi", "requests.storage=100Gi", "requests.storage=100Gi"):                                                                                             "There is no room for 10 GB of disk: 100 GB of 100 GB are used. Delete one of your deleted sandboxes for good under Sandboxes, or ask the administrator for more.",
		refused(`persistentvolumeclaims "a-home"`, "fast.storageclass.storage.k8s.io/requests.storage=512Mi", "fast.storageclass.storage.k8s.io/requests.storage=0", "fast.storageclass.storage.k8s.io/requests.storage=0"): "There is no room for 512 MB of disk: 0 GB of 0 GB are used. Delete one of your deleted sandboxes for good under Sandboxes, or ask the administrator for more.",
		"Error seen: " + refused(`pods "a"`, "limits.memory=4Gi,requests.memory=2Gi", "limits.memory=30720Mi,requests.memory=20Gi", "limits.memory=32Gi,requests.memory=20Gi"):                                              "There is no memory left to start this sandbox: 30 GB of 32 GB are in use, and it needs 4 GB. Stop another sandbox, or ask the administrator for more.",
		refused(`pods "a"`, "requests.cpu=2", "requests.cpu=7500m", "requests.cpu=8"):                                                                                                                                       "There is no CPU left to start this sandbox: 7.5 of 8 cores are in use, and it needs 2. Stop another sandbox, or ask the administrator for more.",
		"apply Deployment a: " + refused(`pods "a-proxy-1"`, "pods=1", "pods=10", "pods=10"):                                                                                                                                "There is no room to start this sandbox: 10 of 10 pods are running. Stop another sandbox, or ask the administrator for more.",
		refused(`services "a"`, "services=1", "services=5", "services=5"):                                                                                                                                                   "A limit of the cluster is reached: 5 of 5 services are used. Ask the administrator for more.",
		// Not a matter of room, and left as it is.
		`pods "a" is forbidden: failed quota: q: must specify limits.cpu`: "",
		"proxy service has no address yet":                                "",
	} {
		if got, ok := quotaMessage(in, sandboxHelp); got != want || ok != (want != "") {
			t.Errorf("%s:\n got %q\nwant %q", in, got, want)
		}
	}
	// The home server has no Sandboxes page to send to.
	msg, _ := quotaMessage(refused(`persistentvolumeclaims "home-x"`, "persistentvolumeclaims=1", "persistentvolumeclaims=8", "persistentvolumeclaims=8"), homeHelp)
	if strings.Contains(msg, "Sandboxes") || !strings.HasSuffix(msg, "Ask the administrator for more.") {
		t.Error(msg)
	}
}
