package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
)

var migrationName = regexp.MustCompile(`^[0-9]{4}_[a-z0-9_]+\.sql$`)

// Migrate is explicit: API/Worker startup never calls it. The full invocation is
// transactional and serialized by a transaction-scoped PostgreSQL advisory lock.
func Migrate(ctx context.Context, db *sql.DB, files fs.FS) error {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	names := make([]string, 0, len(entries))
	checksums := map[string]string{}
	contents := map[string][]byte{}
	for _, entry := range entries {
		if entry.IsDir() || !migrationName.MatchString(entry.Name()) {
			return fmt.Errorf("invalid migration name: %s", entry.Name())
		}
		b, err := fs.ReadFile(files, entry.Name())
		if err != nil {
			return fmt.Errorf("read %s: %w", entry.Name(), err)
		}
		names = append(names, entry.Name())
		checksums[entry.Name()] = fmt.Sprintf("%x", sha256.Sum256(b))
		contents[entry.Name()] = b
	}
	sort.Strings(names)
	return WithinTx(ctx, db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(719124623011)"); err != nil {
			return fmt.Errorf("lock migrations: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version text PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now()
		)`); err != nil {
			return fmt.Errorf("create migration tracking: %w", err)
		}
		rows, err := tx.QueryContext(ctx, "SELECT version, checksum FROM schema_migrations ORDER BY version")
		if err != nil {
			return err
		}
		applied := map[string]string{}
		for rows.Next() {
			var name, checksum string
			if err := rows.Scan(&name, &checksum); err != nil {
				rows.Close()
				return err
			}
			applied[name] = checksum
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for name, checksum := range applied {
			if expected, ok := checksums[name]; !ok || expected != checksum {
				return fmt.Errorf("applied migration missing or changed: %s", name)
			}
		}
		lastApplied := ""
		for name := range applied {
			if name > lastApplied {
				lastApplied = name
			}
		}
		for _, name := range names {
			if _, ok := applied[name]; ok {
				continue
			}
			if name < lastApplied {
				return fmt.Errorf("new migration precedes applied history: %s", name)
			}
			if _, err := tx.ExecContext(ctx, string(contents[name])); err != nil {
				return fmt.Errorf("apply %s: %w", name, err)
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations(version,checksum) VALUES ($1,$2)", name, checksums[name]); err != nil {
				return err
			}
		}
		return nil
	})
}
