// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"slices"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/llm"
)

type removedUsers struct {
	llm.API
	deployments []llm.Deployment
	users       []string
}

func (r *removedUsers) Deployments(context.Context) ([]llm.Deployment, error) {
	return r.deployments, nil
}

func (r *removedUsers) DeleteDeployment(_ context.Context, id string) error {
	r.deployments = slices.DeleteFunc(r.deployments, func(d llm.Deployment) bool { return d.ID == id })
	return nil
}

func (r *removedUsers) DeleteUser(_ context.Context, id string) error {
	r.users = append(r.users, id)
	return nil
}

// The cache may still show a User deleted just before the account.
func TestSecondUserGoesDespiteStaleCache(t *testing.T) {
	scheme, err := v1alpha1.Scheme()
	if err != nil {
		t.Fatal(err)
	}
	user := &v1alpha1.User{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "judy"}}
	with := fake.NewClientBuilder().WithScheme(scheme).WithObjects(user).Build()
	without := fake.NewClientBuilder().WithScheme(scheme).Build()
	model := llm.Deployment{Name: accountModel("judy", "a1", "m"), Info: map[string]string{infoNS: "ns", infoAccount: "a1"}}
	for name, c := range map[string]struct {
		live applier
		want int
	}{
		"user gone, cache stale": {applier{Client: with, APIReader: without}, 1},
		"user there":             {applier{Client: with, APIReader: with}, 0},
	} {
		api := &removedUsers{deployments: []llm.Deployment{model}}
		r := &AccountReconciler{applier: c.live, Namespace: "ns", LLM: api}
		if err := r.removeSecondUser(t.Context(), "a1"); err != nil || len(api.users) != c.want {
			t.Error(name, err, api.users)
		}
	}
}

// The account is still there for a while after its User: its models go then, and only they say
// whose the second user was once the account is gone too.
func TestSecondUserGoesBeforeItsAccount(t *testing.T) {
	scheme, err := v1alpha1.Scheme()
	if err != nil {
		t.Fatal(err)
	}
	acc := &v1alpha1.Account{
		ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: "a1"},
		Spec:       v1alpha1.AccountSpec{User: "judy", Provider: "deepseek", Label: "j", Models: []string{"deepseek-chat"}},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(acc).WithStatusSubresource(acc).Build()
	api := &removedUsers{deployments: []llm.Deployment{
		{ID: "d", Name: accountModel("judy", "a1", "m"), Info: map[string]string{infoNS: "ns", infoAccount: "a1"}},
	}}
	r := &AccountReconciler{applier: applier{Client: c, APIReader: c}, Namespace: "ns", LLM: api}
	if _, err := r.Reconcile(t.Context(), reconcile.Request{NamespacedName: client.ObjectKeyFromObject(acc)}); err != nil {
		t.Fatal(err)
	}
	if len(api.deployments) != 0 || !slices.Equal(api.users, []string{"judy" + ownSuffix}) {
		t.Error(api.deployments, api.users)
	}
}
