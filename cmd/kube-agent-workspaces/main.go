// SPDX-License-Identifier: Apache-2.0

// Command kube-agent-workspaces runs the Workspace controller.
package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/go-logr/logr"
	"github.com/spf13/cobra"
	"k8s.io/client-go/tools/clientcmd"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/controller"
)

func main() {
	var o controller.Options
	var configPath, kubeconfig, logLevel, logFormat string
	cmd := &cobra.Command{
		Use:          "kube-agent-workspaces",
		Short:        "Controller for Workspaces: sandboxes with their own proxy and volume",
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if err := setupLogging(logLevel, logFormat); err != nil {
				return err
			}
			if o.Namespace == "" {
				return errors.New("--namespace or POD_NAMESPACE is required")
			}
			cfg, err := config.Load(configPath)
			if err != nil {
				return err
			}
			restCfg, err := ctrl.GetConfig()
			if kubeconfig != "" {
				restCfg, err = clientcmd.BuildConfigFromFlags("", kubeconfig)
			}
			if err != nil {
				return err
			}
			return controller.Run(ctrl.SetupSignalHandler(), restCfg, cfg, o)
		},
	}
	f := cmd.Flags()
	f.StringVar(&configPath, "config", "/etc/kube-agent-workspaces/config.yaml", "config file")
	f.StringVar(&o.Namespace, "namespace", os.Getenv("POD_NAMESPACE"), "the one namespace to work in")
	f.BoolVar(&o.LeaderElect, "leader-elect", true, "elect a leader")
	f.StringVar(&o.MetricsAddr, "metrics-addr", ":8080", "metrics listen address, 0 to disable")
	f.StringVar(&o.HealthAddr, "health-addr", ":8081", "health listen address")
	f.StringVar(&kubeconfig, "kubeconfig", "", "kubeconfig (default: in-cluster or KUBECONFIG)")
	f.StringVar(&logLevel, "log-level", "info", "debug, info, warn or error")
	f.StringVar(&logFormat, "log-format", "json", "json or text")
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func setupLogging(level, format string) error {
	var lv slog.Level
	if err := lv.UnmarshalText([]byte(level)); err != nil {
		return fmt.Errorf("--log-level: %w", err)
	}
	opts := &slog.HandlerOptions{Level: lv}
	var h slog.Handler
	switch format {
	case "json":
		h = slog.NewJSONHandler(os.Stderr, opts)
	case "text":
		h = slog.NewTextHandler(os.Stderr, opts)
	default:
		return fmt.Errorf("--log-format must be json or text, got %q", format)
	}
	slog.SetDefault(slog.New(h))
	ctrl.SetLogger(logr.FromSlogHandler(h))
	return nil
}
