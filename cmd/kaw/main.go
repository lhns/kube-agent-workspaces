// SPDX-License-Identifier: Apache-2.0

// Command kaw creates and controls Workspaces through the Kubernetes API.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/names"
)

func main() {
	if err := command(kubeClient).Execute(); err != nil {
		os.Exit(1)
	}
}

type kubeFlags struct{ kubeconfig, context, namespace string }

// connector returns a client and the namespace to work in.
type connector func(kubeFlags) (client.Client, string, error)

func kubeClient(f kubeFlags) (client.Client, string, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = f.kubeconfig
	overrides := &clientcmd.ConfigOverrides{CurrentContext: f.context}
	overrides.Context.Namespace = f.namespace
	cc := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, overrides)
	ns, _, err := cc.Namespace()
	if err != nil {
		return nil, "", err
	}
	restCfg, err := cc.ClientConfig()
	if err != nil {
		return nil, "", err
	}
	scheme := runtime.NewScheme()
	if err := v1alpha1.AddToScheme(scheme); err != nil {
		return nil, "", err
	}
	c, err := client.New(restCfg, client.Options{Scheme: scheme})
	return c, ns, err
}

func command(connect connector) *cobra.Command {
	var f kubeFlags
	root := &cobra.Command{Use: "kaw", Short: "Agent workspaces", SilenceUsage: true}
	p := root.PersistentFlags()
	p.StringVar(&f.kubeconfig, "kubeconfig", "", "kubeconfig file")
	p.StringVar(&f.context, "context", "", "kubeconfig context")
	p.StringVarP(&f.namespace, "namespace", "n", "", "namespace")

	// sub builds a command that acts on the workspace named in its argument.
	sub := func(use, short string, run func(cmd *cobra.Command, c client.Client, key types.NamespacedName) error) *cobra.Command {
		cmd := &cobra.Command{Use: use + " NAME", Short: short, Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
			c, ns, err := connect(f)
			if err != nil {
				return err
			}
			return run(cmd, c, types.NamespacedName{Namespace: ns, Name: args[0]})
		}}
		root.AddCommand(cmd)
		return cmd
	}

	var spec v1alpha1.WorkspaceSpec
	var repo, ref string
	var waitRunning bool
	create := sub("create", "Create a workspace", func(cmd *cobra.Command, c client.Client, key types.NamespacedName) error {
		if ref != "" && repo == "" {
			return errors.New("--ref needs --repo")
		}
		if repo != "" {
			spec.Repository = &v1alpha1.Repository{URL: repo, Ref: ref}
		}
		ws := &v1alpha1.Workspace{ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name}, Spec: spec}
		if err := c.Create(cmd.Context(), ws); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "workspace %s created\n", key.Name)
		if !waitRunning {
			return nil
		}
		return await(cmd.Context(), cmd.OutOrStdout(), c, key)
	})
	cf := create.Flags()
	cf.StringVar(&spec.Owner, "owner", "", "user the workspace belongs to")
	cf.StringVar(&repo, "repo", "", "https URL of a repository to clone")
	cf.StringVar(&ref, "ref", "", "branch, tag or commit")
	cf.StringVar(&spec.Storage, "size", "", "volume size, for example 10Gi")
	cf.StringVar(&spec.Profile, "profile", "", "profile (default \"default\")")
	cf.StringArrayVar(&spec.Grants, "grant", nil, "grant, repeatable")
	cf.StringVar(&spec.Budget, "budget", "", "most its models may cost, in dollars (default: the installation's)")
	cf.BoolVar(&waitRunning, "wait", false, "wait until it runs")
	_ = create.MarkFlagRequired("owner")

	power := func(use, short string, state v1alpha1.PowerState) {
		sub(use, short, func(cmd *cobra.Command, c client.Client, key types.NamespacedName) error {
			ws := &v1alpha1.Workspace{ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name}}
			patch := client.RawPatch(types.MergePatchType, fmt.Appendf(nil, `{"spec":{"powerState":%q}}`, state))
			if err := c.Patch(cmd.Context(), ws, patch); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "workspace %s set to %s\n", key.Name, state)
			return nil
		})
	}
	power("start", "Start a workspace", v1alpha1.PowerOn)
	power("stop", "Stop a workspace; its volume stays", v1alpha1.PowerOff)

	sub("delete", "Delete a workspace; its volume stays", func(cmd *cobra.Command, c client.Client, key types.NamespacedName) error {
		ws := &v1alpha1.Workspace{ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, Name: key.Name}}
		if err := c.Delete(cmd.Context(), ws); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "workspace %s deleted. Its volume %s stays; remove it by hand before reusing the name.\n",
			key.Name, names.Volume(key.Name))
		return nil
	})

	root.AddCommand(&cobra.Command{Use: "list", Short: "List workspaces", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		c, ns, err := connect(f)
		if err != nil {
			return err
		}
		var list v1alpha1.WorkspaceList
		if err := c.List(cmd.Context(), &list, client.InNamespace(ns)); err != nil {
			return err
		}
		w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 3, ' ', 0)
		fmt.Fprintln(w, "NAME\tOWNER\tPROFILE\tPHASE\tSPEND/BUDGET\tMESSAGE")
		for _, ws := range list.Items {
			cost := "-"
			if c := ws.Status.Cost; c != nil {
				cost = "$" + c.Spend + "/$" + c.Budget
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", ws.Name, ws.Spec.Owner, ws.Spec.Profile, ws.Status.Phase, cost, ws.Status.Message)
		}
		return w.Flush()
	}})
	return root
}

// await follows the workspace until it runs or cannot.
func await(ctx context.Context, out io.Writer, c client.Client, key types.NamespacedName) error {
	var last string
	return wait.PollUntilContextTimeout(ctx, 2*time.Second, 10*time.Minute, true, func(ctx context.Context) (bool, error) {
		var ws v1alpha1.Workspace
		if err := c.Get(ctx, key, &ws); err != nil {
			return false, err
		}
		if ws.Status.ObservedGeneration != ws.Generation {
			return false, nil
		}
		line := string(ws.Status.Phase)
		if ws.Status.Message != "" {
			line += ": " + ws.Status.Message
		}
		if line != last {
			fmt.Fprintln(out, line)
			last = line
		}
		if ws.Status.Phase == v1alpha1.PhaseError {
			return false, errors.New(ws.Status.Message)
		}
		return ws.Status.Phase == v1alpha1.PhaseRunning, nil
	})
}
