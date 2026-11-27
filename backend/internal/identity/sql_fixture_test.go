package identity

import (
	"context"
	"database/sql"
	"saasforge.local/backend/internal/database"
	"saasforge.local/backend/internal/identity/store"
	"sync"
	"testing"
)

// Test-only fixture association. Production never discovers pools via a registry.
var fixtureDatabases sync.Map

func fixtureDB(t testing.TB, s *Service) *sql.DB {
	t.Helper()
	db, ok := fixtureDatabases.Load(s)
	if !ok {
		t.Fatal("identity SQL fixture was not registered")
	}
	return db.(*sql.DB)
}
func registerFixtureDB(t testing.TB, s *Service, db *sql.DB) {
	t.Helper()
	fixtureDatabases.Store(s, db)
	t.Cleanup(func() { fixtureDatabases.Delete(s) })
}

func bindFixtureDB(t testing.TB, s *Service, db *sql.DB) {
	t.Helper()
	fixtureDatabases.Store(s, db)
	s.cfg.Store = store.New(db)
	s.cfg.Transact = func(ctx context.Context, fn func(Store) error) error {
		return database.WithinTx(ctx, db, func(tx *sql.Tx) error { return fn(store.New(tx)) })
	}
}
func newSQLFixtureService(t testing.TB, db *sql.DB, cfg Config) (*Service, error) {
	t.Helper()
	cfg.Store = store.New(db)
	cfg.Transact = func(ctx context.Context, fn func(Store) error) error {
		return database.WithinTx(ctx, db, func(tx *sql.Tx) error { return fn(store.New(tx)) })
	}
	s, err := New(cfg)
	if err == nil {
		registerFixtureDB(t, s, db)
	}
	return s, err
}
