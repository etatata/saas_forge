package platformruntime

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"saasforge.local/backend/internal/database"
	"saasforge.local/backend/internal/queue"
	migrations "saasforge.local/backend/migrations-saasforge"
)

type Runtime struct {
	DB             *pgxpool.Pool
	Modules        Modules
	WorkerHandlers queue.WorkerHandlers
	Config         Config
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
	runtime := &Runtime{DB: pool, Modules: modules, Config: config}
	runtime.WorkerHandlers = runtime.defaultWorkerHandlers()
	return runtime, nil
}

func (r *Runtime) defaultWorkerHandlers() queue.WorkerHandlers {
	return queue.WorkerHandlers{
		AI: func(context.Context, queue.AIJobArgs) error {
			return queue.ErrHandlerUnavailable
		},
		Email: func(ctx context.Context, args queue.EmailJobArgs) error {
			if r.Modules.PostgresNotifications == nil || args.MessageID == "" {
				return queue.ErrHandlerUnavailable
			}
			return r.Modules.PostgresNotifications.RecordDelivery(ctx, args.MessageID, "")
		},
		Payment: func(context.Context, queue.PaymentReconciliationJobArgs) error {
			return queue.ErrHandlerUnavailable
		},
		Subscription: func(context.Context, queue.SubscriptionReconciliationJobArgs) error {
			return queue.ErrHandlerUnavailable
		},
		R2: func(context.Context, queue.R2BackupJobArgs) error {
			return queue.ErrHandlerUnavailable
		},
	}
}

func (r *Runtime) Close() {
	if r != nil && r.DB != nil {
		r.DB.Close()
	}
}

func (r *Runtime) Ready(ctx context.Context) error {
	if r == nil || r.DB == nil {
		return fmt.Errorf("runtime database is unavailable")
	}
	if err := r.DB.Ping(ctx); err != nil {
		return err
	}
	if err := database.CheckMigrationsPgx(ctx, r.DB, migrations.Files); err != nil {
		return err
	}
	return database.CheckCanonicalTablesPgx(ctx, r.DB)
}
