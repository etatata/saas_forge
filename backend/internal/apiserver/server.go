package apiserver

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/identityruntime"
	"dianying.local/backend/internal/telemetry"
)

type RunOptions struct {
	Telemetry telemetry.Ports
	Listener  net.Listener
}

func Run(domain identity.Domain) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return RunWithContext(ctx, domain, RunOptions{})
}

func RunWithContext(ctx context.Context, domain identity.Domain, options RunOptions) error {
	addr := os.Getenv("API_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
		if domain == identity.Admin {
			addr = "127.0.0.1:8081"
		}
	}
	if len(os.Args) > 1 && os.Args[1] == "--check-ready" {
		response, err := (&http.Client{Timeout: 3 * time.Second}).Get("http://" + addr + "/api/v1/health/ready")
		if err != nil {
			return errors.New("API readiness probe failed")
		}
		defer response.Body.Close()
		if response.StatusCode != 200 {
			return errors.New("API is not ready")
		}
		return nil
	}
	if domain != identity.Merchant && domain != identity.Admin {
		return errors.New("invalid API identity domain")
	}

	logger := options.Telemetry.Logger
	if logger == nil {
		logger = telemetry.NewSlogLogger(os.Stderr)
	}
	service := string(domain) + "-api"
	telemetry.EmitLifecycle(ctx, logger, telemetry.LifecycleEvent{Service: service, Event: "process.started", Outcome: "ok"})

	runtime, closeIdentity, err := identityruntime.OpenFromEnvForRole(ctx, string(domain))
	if err != nil {
		telemetry.EmitLifecycle(context.Background(), logger, telemetry.LifecycleEvent{Service: service, Event: "process.failed", Outcome: "error", Fields: map[string]string{"error_kind": "identity_bootstrap"}})
		return err
	}
	defer closeIdentity()
	var svc *identity.Service
	var transactions Transactions
	if runtime != nil {
		svc = runtime.Identity
		transactions = runtime.Transactions
	}

	routerOptions, err := buildDependenciesFromEnv(domain, BuildOptions{Identity: svc, Transactions: transactions, Telemetry: options.Telemetry})
	if err != nil {
		telemetry.EmitLifecycle(context.Background(), logger, telemetry.LifecycleEvent{Service: service, Event: "process.failed", Outcome: "error", Fields: map[string]string{"error_kind": "dependency_bootstrap"}})
		return err
	}
	var handler http.Handler
	if domain == identity.Admin {
		handler = NewAdminRouter(routerOptions)
	} else {
		handler = NewMerchantRouter(routerOptions)
	}
	server := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: time.Minute}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-runCtx.Done()
		shutdownCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err := server.Shutdown(shutdownCtx); err != nil {
			telemetry.EmitLifecycle(context.Background(), logger, telemetry.LifecycleEvent{Service: service, Event: "process.shutdown", Outcome: "error", Fields: map[string]string{"error_kind": "shutdown_timeout"}})
		} else {
			telemetry.EmitLifecycle(context.Background(), logger, telemetry.LifecycleEvent{Service: service, Event: "process.shutdown", Outcome: "ok"})
		}
	}()
	if svc == nil {
		telemetry.EmitLifecycle(ctx, logger, telemetry.LifecycleEvent{Service: service, Event: "process.bootstrap_unconfigured", Outcome: "ok"})
	} else {
		telemetry.EmitLifecycle(ctx, logger, telemetry.LifecycleEvent{Service: service, Event: "process.ready", Outcome: "ok"})
	}
	listener := options.Listener
	if listener == nil {
		listener, err = net.Listen("tcp", addr)
		if err != nil {
			cancel()
			<-stopped
			telemetry.EmitLifecycle(context.Background(), logger, telemetry.LifecycleEvent{Service: service, Event: "process.failed", Outcome: "error", Fields: map[string]string{"error_kind": "listen"}})
			return err
		}
	}
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		cancel()
		<-stopped
		telemetry.EmitLifecycle(context.Background(), logger, telemetry.LifecycleEvent{Service: service, Event: "process.failed", Outcome: "error", Fields: map[string]string{"error_kind": "serve"}})
		return err
	}
	cancel()
	<-stopped
	telemetry.EmitLifecycle(context.Background(), logger, telemetry.LifecycleEvent{Service: service, Event: "process.stopped", Outcome: "ok"})
	return nil
}
