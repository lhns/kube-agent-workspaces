// SPDX-License-Identifier: Apache-2.0

package controller

import (
	"context"
	"errors"
	"time"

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
	// IntakeAddr and IntakeToken are of the accounts' intake, with an accounts section.
	IntakeAddr, IntakeToken string
}

// NewManager builds the manager with the reconcilers. It sees one namespace only.
func NewManager(restCfg *rest.Config, cfg *config.Config, o Options) (ctrl.Manager, error) {
	scheme, err := v1alpha1.Scheme()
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
	// A kept disk whose date passed before this is not deleted at once (ADR 0036).
	started := time.Now()
	if err := (&Reconciler{applier: a, Config: cfg}).SetupWithManager(mgr); err != nil {
		return nil, err
	}
	if cfg.LiteLLM != nil {
		if o.LLM == nil {
			return nil, errors.New("litellm is configured without a client for it")
		}
		keys := &KeyReconciler{applier: a, Namespace: o.Namespace, Config: cfg.LiteLLM, LLM: o.LLM, Accounts: cfg.Accounts != nil}
		if err := keys.SetupWithManager(mgr); err != nil {
			return nil, err
		}
		if err := (&UserCostReconciler{Client: mgr.GetClient(), LLM: o.LLM}).SetupWithManager(mgr); err != nil {
			return nil, err
		}
	}
	if cfg.Accounts != nil {
		if o.IntakeToken == "" {
			return nil, errors.New("accounts are configured without a token for the intake")
		}
		if err := (&AccountReconciler{applier: a, Namespace: o.Namespace, LLM: o.LLM}).SetupWithManager(mgr); err != nil {
			return nil, err
		}
		if err := mgr.Add(&Intake{applier: a, Namespace: o.Namespace, LLM: o.LLM, Config: cfg, Token: o.IntakeToken, Addr: o.IntakeAddr}); err != nil {
			return nil, err
		}
	}
	if err := (&DiskReconciler{applier: a, Config: cfg, started: started}).SetupWithManager(mgr); err != nil {
		return nil, err
	}
	return mgr, (&UserReconciler{applier: a, Config: cfg, started: started}).SetupWithManager(mgr)
}

// Run blocks until ctx ends.
func Run(ctx context.Context, restCfg *rest.Config, cfg *config.Config, o Options) error {
	mgr, err := NewManager(restCfg, cfg, o)
	if err != nil {
		return err
	}
	return mgr.Start(ctx)
}
