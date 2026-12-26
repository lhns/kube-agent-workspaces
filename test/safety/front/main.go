// SPDX-License-Identifier: Apache-2.0

// Command front is the gateway for test/browser-safety.sh: the real handler on a fake
// cluster, signed in as alice, as the sign-in proxy would have her.
package main

import (
	"flag"
	"log"
	"net/http"
	"net/url"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/gateway"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

func main() {
	listen := flag.String("listen", "localhost:8080", "listen address")
	home := flag.String("home", "http://home:6767", "the home server")
	flag.Parse()
	target, err := url.Parse(*home)
	check(err)
	cfg, err := config.Parse([]byte(`
profiles:
  default: {image: img:1, storage: 2Gi}
home: {publicHost: localhost}
# For the dialogs of Git accounts, which need only the user API.
litellm: {service: litellm, models: [{name: m, maxOutputTokens: 1000}], workspaceBudget: "1", userBudget: "1"}
accounts: {intake: "http://intake:8082"}
`))
	check(err)
	scheme, err := v1alpha1.Scheme()
	check(err)
	const ns = "kaw"
	yes := true
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(
		&v1alpha1.User{
			ObjectMeta: metav1.ObjectMeta{Name: names.User("alice"), Namespace: ns, UID: "alice"},
			Spec:       v1alpha1.UserSpec{Name: "alice"},
			Status: v1alpha1.UserStatus{
				Conditions: []metav1.Condition{{Type: v1alpha1.ConditionReady, Status: metav1.ConditionTrue, Reason: "Running"}},
				Disks:      []v1alpha1.Disk{{Name: "old", Storage: "1Gi", UID: "disk-old"}},
			},
		},
		&v1alpha1.Account{
			ObjectMeta: metav1.ObjectMeta{Name: "a000000000001", Namespace: ns, OwnerReferences: []metav1.OwnerReference{
				{APIVersion: v1alpha1.GroupVersion.String(), Kind: "User", Name: names.User("alice"), UID: "alice", Controller: &yes},
			}},
			Spec: v1alpha1.AccountSpec{User: names.User("alice"), Provider: "github", Server: "https://github.com", Label: "alice"},
		},
		&v1alpha1.Workspace{
			// The UID gives its server ID, which test/browser-safety.sh starts the sandbox with.
			ObjectMeta: metav1.ObjectMeta{Name: "box", Namespace: ns, UID: "box"},
			Spec:       v1alpha1.WorkspaceSpec{Owner: "alice", Profile: "default", PowerState: v1alpha1.PowerOn},
			Status:     v1alpha1.WorkspaceStatus{Phase: v1alpha1.PhaseRunning},
		},
	).Build()
	h, err := gateway.New(gateway.Options{
		Namespace: ns, Config: cfg, TrustedCIDRs: []string{"127.0.0.0/8", "::1/128"},
		Client: c, Users: c, Home: func(string) *url.URL { return target },
		AccountsToken: "unused",
	})
	check(err)
	s := &http.Server{Addr: *listen, ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set("Remote-User", "alice")
			h.ServeHTTP(w, r)
		})}
	log.Fatal(s.ListenAndServe())
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
