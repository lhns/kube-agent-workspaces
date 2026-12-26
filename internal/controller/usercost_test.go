// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"errors"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/llm"
)

// userLLM answers only what the user's cost asks for.
type userLLM struct {
	llm.API
	user *llm.User
	err  error
}

func (l *userLLM) User(context.Context, string) (*llm.User, error) { return l.user, l.err }

func TestUserCost(t *testing.T) {
	scheme, err := v1alpha1.Scheme()
	if err != nil {
		t.Fatal(err)
	}
	// A user without workspaces: what deleted ones spent still counts this month.
	u := &v1alpha1.User{ObjectMeta: metav1.ObjectMeta{Name: "u", Namespace: "ns"}, Spec: v1alpha1.UserSpec{Name: "u"}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(u).WithStatusSubresource(u).Build()
	l := &userLLM{}
	r := &UserCostReconciler{Client: c, LLM: l}
	name := types.NamespacedName{Namespace: "ns", Name: "u"}
	cost := func() *v1alpha1.Cost {
		t.Helper()
		res, err := r.Reconcile(t.Context(), ctrl.Request{NamespacedName: name})
		if err != nil || res.RequeueAfter == 0 {
			t.Fatal(res, err)
		}
		got := &v1alpha1.User{}
		if err := c.Get(t.Context(), name, got); err != nil {
			t.Fatal(err)
		}
		return got.Status.Cost
	}

	if got := cost(); got != nil {
		t.Error("unknown to LiteLLM:", got)
	}
	l.user = &llm.User{Spend: 0.020195999999999992, MaxBudget: 20}
	want := v1alpha1.Cost{Spend: "0.020196", Budget: "20"}
	if got := cost(); got == nil || *got != want {
		t.Fatal(got)
	}
	l.err = errors.New("down")
	if got := cost(); got == nil || *got != want {
		t.Error("an unreachable LiteLLM must keep the last figure:", got)
	}
	// The month starts over.
	l.err, l.user = nil, &llm.User{MaxBudget: 20}
	if got := cost(); got == nil || got.Spend != "0" {
		t.Error(got)
	}
}

// With LiteLLM switched off nothing would update the figure, so it goes.
func TestUserCostGoesWithoutLiteLLM(t *testing.T) {
	scheme, err := v1alpha1.Scheme()
	if err != nil {
		t.Fatal(err)
	}
	u := &v1alpha1.User{
		ObjectMeta: metav1.ObjectMeta{Name: "u", Namespace: "ns"},
		Spec:       v1alpha1.UserSpec{Name: "u"},
		Status:     v1alpha1.UserStatus{Cost: &v1alpha1.Cost{Spend: "1", Budget: "20"}},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(u).WithStatusSubresource(u).Build()
	r := &UserReconciler{applier: applier{Client: c, APIReader: c}, Config: &config.Config{}}
	if err := r.updateStatus(t.Context(), u.DeepCopy(), u, nil, "a problem", ""); err != nil {
		t.Fatal(err)
	}
	got := &v1alpha1.User{}
	if err := c.Get(t.Context(), types.NamespacedName{Namespace: "ns", Name: "u"}, got); err != nil || got.Status.Cost != nil {
		t.Error(got.Status.Cost, err)
	}
}
