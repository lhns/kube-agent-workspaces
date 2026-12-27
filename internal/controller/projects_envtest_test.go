// SPDX-License-Identifier: Apache-2.0

// controller-runtime's envtest does not build on Windows.
//go:build !windows

package controller

import (
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

func project(id, name string) v1alpha1.Project {
	return v1alpha1.Project{ID: id, Kind: v1alpha1.ProjectFolder, Name: name, Folder: "x", Attempt: 1, CreatedAt: metav1.NewTime(time.Now())}
}

// A project asked for reaches the running sandbox as an annotation, which its pod shows as a file.
func TestProjectsReachTheSandbox(t *testing.T) {
	ctx := need(t)
	check(suite.c.Create(ctx, newWS("wishes")))
	list := func() string {
		u := sandbox()
		get(t, "wishes", u)
		s, _, _ := unstructured.NestedString(u.Object, "spec", "podTemplate", "metadata", "annotations", names.AnnotationProjects)
		return s
	}
	eventually(t, "an empty list", func() bool { return list() == "[]" })
	startPods(t, "wishes")
	check(update(t, "wishes", func(w *v1alpha1.Workspace) {
		w.Spec.Projects = []v1alpha1.Project{project("p000000000001", "My <App>")}
	}))
	eventually(t, "the project", func() bool {
		return strings.Contains(list(), `"id":"p000000000001","attempt":1,"kind":"folder"`) && !strings.Contains(list(), "createdAt")
	})
	// This pod is from before there were any.
	ws := &v1alpha1.Workspace{}
	stale := func() bool {
		get(t, "wishes", ws)
		return meta.IsStatusConditionFalse(ws.Status.Conditions, v1alpha1.ConditionProjectsFollowed)
	}
	eventually(t, "the need of a restart", stale)
	check(update(t, "wishes", func(w *v1alpha1.Workspace) { w.Spec.Projects = nil }))
	eventually(t, "an empty list again", func() bool { return list() == "[]" && !stale() })
}

// What an API server refuses, whoever writes.
func TestProjectsAreChecked(t *testing.T) {
	ctx := need(t)
	for name, mod := range map[string]func(*v1alpha1.Project){
		"id":      func(p *v1alpha1.Project) { p.ID = "../x" },
		"kind":    func(p *v1alpha1.Project) { p.Kind = "other" },
		"no-url":  func(p *v1alpha1.Project) { p.Kind = v1alpha1.ProjectClone },
		"token":   func(p *v1alpha1.Project) { p.Kind, p.URL = v1alpha1.ProjectClone, "https://token@x.org/a" },
		"ssh":     func(p *v1alpha1.Project) { p.Kind, p.URL = v1alpha1.ProjectClone, "ssh://x.org/a" },
		"branch":  func(p *v1alpha1.Project) { p.Branch = "--upload-pack=x" },
		"up":      func(p *v1alpha1.Project) { p.Folder = ".." },
		"below":   func(p *v1alpha1.Project) { p.Folder = "a/b" },
		"attempt": func(p *v1alpha1.Project) { p.Attempt = 0 },
	} {
		p := project("p000000000001", "x")
		mod(&p)
		if err := suite.c.Create(ctx, newWS("badproject-"+name, func(w *v1alpha1.Workspace) { w.Spec.Projects = []v1alpha1.Project{p} })); !apierrors.IsInvalid(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	twice := newWS("twice", func(w *v1alpha1.Workspace) {
		w.Spec.Projects = []v1alpha1.Project{project("p000000000001", "x"), project("p000000000001", "y")}
	})
	if err := suite.c.Create(ctx, twice); !apierrors.IsInvalid(err) {
		t.Error("one ID twice:", err)
	}
}
