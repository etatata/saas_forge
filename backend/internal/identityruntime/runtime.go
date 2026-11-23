package identityruntime

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"errors"
	_ "github.com/jackc/pgx/v5/stdlib"
	"os"
	"time"
)

// Runtime exposes the core and its SQL transaction owner explicitly to composition roots.
// It contains no global lookup or implicit service-to-pool registry.
type Runtime struct {
	Identity     *identity.Service
	Transactions identityinfra.Transactions
}

// OpenFromEnv preserves a liveness-only bootstrap when DATABASE_URL is absent.
// It never migrates the database or logs configuration secrets.
func OpenFromEnv(ctx context.Context) (*Runtime, func(), error) {
	return OpenFromEnvForRole(ctx, "command")
}

func OpenFromEnvForRole(ctx context.Context, role string) (*Runtime, func(), error) {
	noop := func() {}
	limit, err := identity.PoolLimit(role)
	if err != nil {
		return nil, noop, err
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return nil, noop, nil
	}
	cfg, err := identity.ConfigFromEnv()
	if err != nil {
		return nil, noop, err
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, noop, errors.New("invalid database configuration")
	}
	db.SetMaxOpenConns(limit)
	db.SetMaxIdleConns(min(limit, 5))
	db.SetConnMaxLifetime(30 * time.Minute)
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err = db.PingContext(pingCtx); err != nil {
		db.Close()
		return nil, noop, errors.New("identity database unavailable")
	}
	cfg.AllowedPermissions = accesspolicy.All()
	runtime, err := configure(db, cfg)
	if err != nil {
		db.Close()
		return nil, noop, err
	}
	return runtime, func() { db.Close() }, nil
}

func configure(db *sql.DB, cfg identity.Config) (*Runtime, error) {
	core, err := identity.New(identityinfra.Configure(db, cfg))
	if err != nil {
		return nil, err
	}
	return &Runtime{Identity: core, Transactions: identityinfra.Transactions{DB: db, Identity: core}}, nil
}
