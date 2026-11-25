package database

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"sort"

	"github.com/jackc/pgx/v5"
)

type PgxReadinessQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

var canonicalReadinessTables = []string{
	"users",
	"sessions",
	"workspace_members",
	"credit_accounts",
	"credit_ledger",
	"credit_reservations",
	"payment_orders",
	"payment_webhook_events",
	"notification_outbox",
	"content_entries",
	"storage_objects",
	"audit_events",
	"admin_operations",
	"ai_runs",
	"ai_attempts",
}

// CheckCanonicalTablesPgx verifies that every repository table required by the
// running SaaSForge modules exists in the public schema.
func CheckCanonicalTablesPgx(ctx context.Context, q PgxReadinessQuerier) error {
	if q == nil {
		return errors.New("pgx readiness querier is required")
	}
	for _, table := range canonicalReadinessTables {
		var available bool
		if err := q.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&available); err != nil {
			return fmt.Errorf("check canonical table %s: %w", table, err)
		}
		if !available {
			return fmt.Errorf("canonical table is unavailable: %s", table)
		}
	}
	return nil
}

// CheckMigrationsPgx validates the canonical migration history without
// writing to the database. It is used by API and worker readiness probes.
func CheckMigrationsPgx(ctx context.Context, q PgxReadinessQuerier, files fs.FS) error {
	if q == nil {
		return errors.New("pgx readiness querier is required")
	}
	if files == nil {
		return errors.New("migration filesystem is required")
	}
	var available bool
	if err := q.QueryRow(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL AND to_regclass('users') IS NOT NULL`).Scan(&available); err != nil {
		return err
	}
	if !available {
		return errors.New("canonical schema is unavailable")
	}
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !migrationName.MatchString(entry.Name()) {
			return fmt.Errorf("invalid migration manifest: %s", entry.Name())
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		var checksum string
		if err := q.QueryRow(ctx, `SELECT checksum FROM schema_migrations WHERE version = $1`, name).Scan(&checksum); err != nil {
			return err
		}
		if checksum != fmt.Sprintf("%x", sha256.Sum256(data)) {
			return fmt.Errorf("required migration checksum mismatch: %s", name)
		}
	}
	return nil
}
