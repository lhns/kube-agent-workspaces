// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"errors"

	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/llm"
)

// Options are the process settings; everything about workspaces is in the config file.
type Options struct {
	Namespace   string
	LeaderElect bool
	MetricsAddr string
	HealthAddr  string
	// LLM is required with a litellm section in the config.
	LLM llm.API
}

// Scheme holds the built-in types, Workspace and User.
func Scheme() (*runtime.Scheme, error) {
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		return nil, err
	}
	return s, v1alpha1.AddToScheme(s)
}

// NewManager builds the manager with the reconcilers. It sees one namespace only.
func NewManager(restCfg *rest.Config, cfg *config.Config, o Options) (ctrl.Manager, error) {
	scheme, err := Scheme()
	if err != nil {
		return nil, err
	}
	mgr, err := ctrl.NewManager(restCfg, ctrl.Options{
		Scheme:                        scheme,
		Cache:                         cache.Options{DefaultNamespaces: map[string]cache.Config{o.Namespace: {}}},
		Metrics:                       metricsserver.Options{BindAddress: o.MetricsAddr},
		HealthProbeBindAddress:        o.HealthAddr,
		LeaderElection:                o.LeaderElect,
		LeaderElectionID:              "kube-agent-workspaces.lhns.github.io",
		LeaderElectionNamespace:       o.Namespace,
		LeaderElectionReleaseOnCancel: true,
	})
	if err != nil {
		return nil, err
	}
	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		return nil, err
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		return nil, err
	}
	a := applier{Client: mgr.GetClient(), APIReader: mgr.GetAPIReader()}
	if err := (&Reconciler{applier: a, Config: cfg}).SetupWithManager(mgr); err != nil {
		return nil, err
	}
	if cfg.LiteLLM != nil {
		if o.LLM == nil {
			return nil, errors.New("litellm is configured without a client for it")
		}
		keys := &KeyReconciler{applier: a, Namespace: o.Namespace, Config: cfg.LiteLLM, LLM: o.LLM}
		if err := keys.SetupWithManager(mgr); err != nil {
			return nil, err
		}
	}
	return mgr, (&UserReconciler{applier: a, Config: cfg}).SetupWithManager(mgr)
}

// Run blocks until ctx ends.
func Run(ctx context.Context, restCfg *rest.Config, cfg *config.Config, o Options) error {
	mgr, err := NewManager(restCfg, cfg, o)
	if err != nil {
		return err
	}
	return mgr.Start(ctx)
}
