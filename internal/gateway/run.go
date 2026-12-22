// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/lhns/kube-agent-workspaces/api/v1alpha1"
	"github.com/lhns/kube-agent-workspaces/internal/controller"
)

// Clients returns the two clients of a gateway and starts the cache of Users behind the second.
func Clients(ctx context.Context, restCfg *rest.Config, namespace string) (client.Client, client.Reader, error) {
	scheme, err := controller.Scheme()
	if err != nil {
		return nil, nil, err
	}
	direct, err := client.New(restCfg, client.Options{Scheme: scheme})
	if err != nil {
		return nil, nil, err
	}
	users, err := cache.New(restCfg, cache.Options{Scheme: scheme, DefaultNamespaces: map[string]cache.Config{namespace: {}}})
	if err != nil {
		return nil, nil, err
	}
	// Ask for the informer now, so that a missing permission or CRD stops the start.
	if _, err := users.GetInformer(ctx, &v1alpha1.User{}, cache.BlockUntilSynced(false)); err != nil {
		return nil, nil, err
	}
	go func() {
		if err := users.Start(ctx); err != nil {
			slog.Error("user cache", "error", err)
		}
	}()
	syncCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if !users.WaitForCacheSync(syncCtx) {
		return nil, nil, errors.New("cannot list Users")
	}
	return direct, users, nil
}

// Run serves the gateway until ctx ends. Health is on its own port, which needs no identity.
func Run(ctx context.Context, restCfg *rest.Config, o Options, addr, healthAddr string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Settings are checked before anything waits for the cluster.
	probe := o
	probe.Client, probe.Users = noClient{}, noClient{}
	if _, err := New(probe); err != nil {
		return err
	}
	var err error
	if o.Client, o.Users, err = Clients(ctx, restCfg, o.Namespace); err != nil {
		return err
	}
	h, err := New(o)
	if err != nil {
		return err
	}
	health := http.NewServeMux()
	health.HandleFunc("/healthz", func(http.ResponseWriter, *http.Request) {})
	health.HandleFunc("/readyz", func(http.ResponseWriter, *http.Request) {})

	// No read or write timeouts: WebSockets and uploads take their time.
	servers := []*http.Server{
		{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute},
		{Addr: healthAddr, Handler: health, ReadHeaderTimeout: 10 * time.Second},
	}
	errs := make(chan error, len(servers))
	for _, s := range servers {
		go func() {
			if err := s.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
				errs <- fmt.Errorf("serve %s: %w", s.Addr, err)
			}
		}()
	}
	slog.Info("gateway started", "addr", addr, "namespace", o.Namespace)
	select {
	case <-ctx.Done():
		err = nil
	case err = <-errs:
	}
	stop, cancelStop := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelStop()
	for _, s := range servers {
		if s.Shutdown(stop) != nil {
			_ = s.Close()
		}
	}
	return err
}

// noClient stands in while the settings are checked.
type noClient struct{ client.Client }
