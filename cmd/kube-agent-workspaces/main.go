// SPDX-License-Identifier: Apache-2.0

// Command kube-agent-workspaces runs the controller, or as "gateway" the front door.
package main

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"

	"github.com/go-logr/logr"
	"github.com/spf13/cobra"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/lhns/kube-agent-workspaces/internal/config"
	"github.com/lhns/kube-agent-workspaces/internal/controller"
	"github.com/lhns/kube-agent-workspaces/internal/gateway"
	"github.com/lhns/kube-agent-workspaces/internal/llm"
)

func main() {
	var namespace, configPath, kubeconfig, logLevel, logFormat string
	// setup is what both processes need before they start.
	setup := func() (*config.Config, *rest.Config, error) {
		if err := setupLogging(logLevel, logFormat); err != nil {
			return nil, nil, err
		}
		if namespace == "" {
			return nil, nil, errors.New("--namespace or POD_NAMESPACE is required")
		}
		cfg, err := config.Load(configPath)
		if err != nil {
			return nil, nil, err
		}
		restCfg, err := ctrl.GetConfig()
		if kubeconfig != "" {
			restCfg, err = clientcmd.BuildConfigFromFlags("", kubeconfig)
		}
		return cfg, restCfg, err
	}

	var o controller.Options
	cmd := &cobra.Command{
		Use:          "kube-agent-workspaces",
		Short:        "Controller for Workspaces and Users: sandboxes and home servers",
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, restCfg, err := setup()
			if err != nil {
				return err
			}
			o.Namespace = namespace
			if l := cfg.LiteLLM; l != nil {
				master := os.Getenv("LITELLM_MASTER_KEY")
				if master == "" {
					return errors.New("litellm needs LITELLM_MASTER_KEY")
				}
				o.LLM = llm.New(fmt.Sprintf("http://%s.%s.svc:%d", l.Service, namespace, config.LiteLLMPort), master)
			}
			o.IntakeToken = os.Getenv(tokenEnv)
			return controller.Run(ctrl.SetupSignalHandler(), restCfg, cfg, o)
		},
	}
	f := cmd.PersistentFlags()
	f.StringVar(&configPath, "config", "/etc/kube-agent-workspaces/config.yaml", "config file")
	f.StringVar(&namespace, "namespace", os.Getenv("POD_NAMESPACE"), "the one namespace to work in")
	f.StringVar(&kubeconfig, "kubeconfig", "", "kubeconfig (default: in-cluster or KUBECONFIG)")
	f.StringVar(&logLevel, "log-level", "info", "debug, info, warn or error")
	f.StringVar(&logFormat, "log-format", "json", "json or text")
	f = cmd.Flags()
	f.BoolVar(&o.LeaderElect, "leader-elect", true, "elect a leader")
	f.StringVar(&o.MetricsAddr, "metrics-addr", ":8080", "metrics listen address, 0 to disable")
	f.StringVar(&o.HealthAddr, "health-addr", ":8081", "health listen address")
	f.StringVar(&o.IntakeAddr, "intake-addr", ":8082", "listen address of the accounts' intake")

	var g gateway.Options
	var addr, healthAddr, appHost, boxesHost, webURL string
	gw := &cobra.Command{
		Use:   "gateway",
		Short: "The front door: the user API and each user's home server",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			cfg, restCfg, err := setup()
			if err != nil {
				return err
			}
			g.Config, g.Namespace, g.AccountsToken = cfg, namespace, os.Getenv(tokenEnv)
			if g.SecondUI, err = secondUI(appHost, boxesHost, webURL); err != nil {
				return err
			}
			return gateway.Run(ctrl.SetupSignalHandler(), restCfg, g, addr, healthAddr)
		},
	}
	f = gw.Flags()
	f.StringVar(&addr, "listen", ":8080", "listen address")
	f.StringVar(&healthAddr, "health-addr", ":8081", "health listen address")
	f.StringSliceVar(&g.TrustedCIDRs, "trusted-cidr", nil, "addresses of the sign-in proxy, whose identity headers count (required)")
	f.StringSliceVar(&g.RequiredGroups, "required-group", nil, "groups of which every user must be in one")
	f.StringVar(&g.UserHeader, "user-header", "Remote-User", "header with the user name")
	f.StringVar(&g.GroupsHeader, "groups-header", "Remote-Groups", "header with the comma-separated groups")
	f.StringVar(&appHost, "second-ui-host", "", "public host of the second interface's web app; off without")
	f.StringVar(&boxesHost, "second-ui-boxes-host", "", "public host of the sandboxes behind the second interface")
	f.StringVar(&webURL, "second-ui-web", "", "address of the server of the second interface's web app")
	cmd.AddCommand(gw)

	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}

// secondUI is the second interface as the flags name it, nil with none of them.
func secondUI(appHost, boxesHost, web string) (*gateway.SecondUI, error) {
	if appHost == "" && boxesHost == "" && web == "" {
		return nil, nil
	}
	u, err := url.Parse(web)
	if err != nil {
		return nil, fmt.Errorf("--second-ui-web: %w", err)
	}
	// Whatever is missing, the gateway says.
	return &gateway.SecondUI{AppHost: appHost, BoxesHost: boxesHost, Web: u}, nil
}

// tokenEnv holds the token of the accounts' intake, which both processes get.
const tokenEnv = "KAW_ACCOUNTS_TOKEN"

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
