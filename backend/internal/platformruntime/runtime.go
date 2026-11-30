package platformruntime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"saasforge.local/backend/internal/database"
	identityinfra "saasforge.local/backend/internal/identity/infra"
	"saasforge.local/backend/internal/notification"
	"saasforge.local/backend/internal/platformconfig"
	"saasforge.local/backend/internal/queue"
	migrations "saasforge.local/backend/migrations-saasforge"
)

type notificationOutbox interface {
	Get(context.Context, string) (notification.Message, error)
	RecordDelivery(context.Context, string, string) error
}

type mailDelivery func(context.Context, notification.Message) error

func deliverEmail(ctx context.Context, outbox notificationOutbox, send mailDelivery, messageID string) error {
	if outbox == nil || send == nil || messageID == "" {
		return queue.ErrHandlerUnavailable
	}
	message, err := outbox.Get(ctx, messageID)
	if err != nil {
		return err
	}
	template, ok := notification.RenderMessage(message)
	if !ok {
		err = fmt.Errorf("notification template is unavailable: %s", message.Kind)
	} else {
		err = send(ctx, notification.Message{
			ID: message.ID, Kind: message.Kind, Locale: message.Locale,
			Recipient: message.Recipient, Payload: message.Payload,
			Attempts: message.Attempts, Subject: template.Subject, Body: template.Body,
		})
	}
	if err != nil {
		return errors.Join(err, outbox.RecordDelivery(ctx, message.ID, err.Error()))
	}
	return outbox.RecordDelivery(ctx, message.ID, "")
}

type Runtime struct {
	DB             *pgxpool.Pool
	Modules        Modules
	WorkerHandlers queue.WorkerHandlers
	Config         Config
	ConfigRegistry *platformconfig.RuntimeRegistry
	ConfigPoller   *platformconfig.RevisionPoller
	stopRefresh    context.CancelFunc
}

func NewRuntime(ctx context.Context, config Config) (*Runtime, error) {
	pool, err := pgxpool.New(ctx, config.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	modules, err := NewPersistentModules(pool)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("build runtime modules: %w", err)
	}
	if config.ServiceName == "admin-api" || (config.ServiceName == "worker" && os.Getenv("ADMIN_AUTH_KEY") != "") {
		cfg, err := adminIdentityConfig(modules.Mail)
		if err != nil {
			pool.Close()
			return nil, err
		}
		modules.AdminAuth, err = identityinfra.NewAdminAuthService(pool, cfg)
		if err != nil {
			pool.Close()
			return nil, fmt.Errorf("configure admin identity: %w", err)
		}
	}
	// Upload locks span remote I/O and may issue other database queries. Their
	// bounded pool never borrows a connection from those business operations.
	lockConfig := pool.Config()
	lockConfig.MinConns, lockConfig.MinIdleConns = 0, 0
	lockConfig.MaxConns = min(4, lockConfig.MaxConns)
	modules.fileLocks, err = pgxpool.NewWithConfig(ctx, lockConfig)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("configure project file locks: %w", err)
	}
	configRegistry := platformconfig.NewRuntimeRegistry(func(_ string, payload map[string]any) (any, error) {
		return payload, nil
	})
	configPoller := platformconfig.NewRevisionPoller(configRegistry, platformconfig.PostgresSnapshotLoader{DB: pool}.Load, []string{"storage", "mail", "oauth", "platform"})
	refreshCtx, stopRefresh := context.WithCancel(ctx)
	runtime := &Runtime{DB: pool, Modules: modules, Config: config, ConfigRegistry: configRegistry, ConfigPoller: configPoller, stopRefresh: stopRefresh}
	runtime.WorkerHandlers = runtime.defaultWorkerHandlers()
	go configPoller.Run(refreshCtx, 5*time.Second)
	return runtime, nil
}

func (r *Runtime) defaultWorkerHandlers() queue.WorkerHandlers {
	return queue.WorkerHandlers{
		Files: func(ctx context.Context) error {
			svc := r.Modules.fileService()
			if svc == nil {
				return queue.ErrHandlerUnavailable
			}
			return svc.RunPending(ctx)
		},
		AI: func(ctx context.Context, args queue.AIJobArgs) error {
			return executeAIJob(ctx, r.DB, r.Modules.AIProviders, args)
		},
		Email: func(ctx context.Context, args queue.EmailJobArgs) error {
			return deliverEmail(ctx, r.Modules.PostgresNotifications, r.Modules.Mail, args.MessageID)
		},
		Payment: func(ctx context.Context, args queue.PaymentReconciliationJobArgs) error {
			if r.Modules.PaymentService == nil || r.Modules.PaymentProvider == nil || args.Provider == "" {
				return queue.ErrHandlerUnavailable
			}
			return r.Modules.PaymentService.Reconcile(ctx, args.Provider, r.Modules.PaymentProvider)
		},
		Subscription: func(ctx context.Context, args queue.SubscriptionReconciliationJobArgs) error {
			if r.Modules.SubscriptionService == nil || r.Modules.SubscriptionProvider == nil || args.SubscriptionID == "" {
				return queue.ErrHandlerUnavailable
			}
			_, _, err := r.Modules.SubscriptionService.ReconcileFromProvider(ctx, args.SubscriptionID, r.Modules.SubscriptionProvider)
			return err
		},
		R2: func(ctx context.Context, args queue.R2BackupJobArgs) error {
			return backupR2Job(ctx, r.Modules.R2, args)
		},
	}
}

func (r *Runtime) Close() {
	if r == nil {
		return
	}
	if r.stopRefresh != nil {
		r.stopRefresh()
	}
	if r.Modules.fileLocks != nil {
		r.Modules.fileLocks.Close()
	}
	if r.DB != nil {
		r.DB.Close()
	}
}

func (r *Runtime) Ready(ctx context.Context) error {
	if r == nil || r.DB == nil {
		return fmt.Errorf("runtime database is unavailable")
	}
	if err := r.Config.ValidateExternalDependencies(r.Modules.Mail != nil, r.Modules.R2 != nil); err != nil {
		return err
	}
	if r.Modules.PostgresCredits == nil || r.Modules.PostgresNotifications == nil || r.Modules.PostgresContent == nil || r.Modules.PostgresAdmin == nil || r.Modules.PaymentService == nil || r.Modules.SubscriptionService == nil || r.Modules.ProviderManager == nil || r.Modules.PricePublisher == nil {
		return fmt.Errorf("runtime repository composition is incomplete")
	}
	if err := r.DB.Ping(ctx); err != nil {
		return err
	}
	if err := database.CheckMigrationsPgx(ctx, r.DB, migrations.Files); err != nil {
		return err
	}
	return database.CheckCanonicalTablesPgx(ctx, r.DB)
}
