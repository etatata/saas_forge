package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io/fs"
)

// CheckMigrations verifies this binary's required history without writing schema.
// Additional migration rows are allowed for compatible expand/rolling deployments.
func CheckMigrations(ctx context.Context, db *sql.DB, files fs.FS) error {
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !migrationName.MatchString(entry.Name()) {
			return fmt.Errorf("invalid migration manifest")
		}
		data, err := fs.ReadFile(files, entry.Name())
		if err != nil {
			return err
		}
		var checksum string
		if err := db.QueryRowContext(ctx, "SELECT checksum FROM schema_migrations WHERE version=$1", entry.Name()).Scan(&checksum); err != nil {
			return err
		}
		if checksum != fmt.Sprintf("%x", sha256.Sum256(data)) {
			return fmt.Errorf("required migration checksum mismatch")
		}
	}
	return nil
}
