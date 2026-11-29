package store

import (
	"context"
	"database/sql"
	"errors"
	"saasforge.local/backend/internal/database"
	migrations "saasforge.local/backend/migrations-saasforge"
)

func (s *Store) CheckReady(ctx context.Context) error {
	var ready bool
	if err := s.q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations) AND to_regclass('users') IS NOT NULL AND to_regclass('admin_users') IS NOT NULL").Scan(&ready); err != nil {
		return err
	}
	if !ready {
		return errors.New("identity schema unavailable")
	}
	db, ok := s.q.(*sql.DB)
	if !ok {
		return errors.New("identity readiness requires pool reader")
	}
	return database.CheckMigrations(ctx, db, migrations.Files)
}
