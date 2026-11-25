package platformruntime

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"saasforge.local/backend/internal/database"
	migrations "saasforge.local/backend/migrations-saasforge"
)

type Runtime struct {
	DB      *pgxpool.Pool
	Modules Modules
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
	return &Runtime{DB: pool, Modules: modules}, nil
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
	return database.CheckMigrationsPgx(ctx, r.DB, migrations.Files)
}
