package identity

import (
	"context"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"saasforge.local/backend/internal/database"
	"saasforge.local/backend/internal/testutil"
	migrations "saasforge.local/backend/migrations-saasforge"
)

func TestReadinessRejectsIncompleteOrChangedMigrations(t *testing.T) {
	db := testutil.Database(t)
	early := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() < "0003" {
			b, err := fs.ReadFile(migrations.Files, entry.Name())
			if err != nil {
				t.Fatal(err)
			}
			early[entry.Name()] = &fstest.MapFile{Data: b}
		}
	}
	ctx := context.Background()
	if err := database.Migrate(ctx, db, early); err != nil {
		t.Fatal(err)
	}
	s, err := newSQLFixtureService(t, db, Config{AllowedPermissions: []string{"admin.manage", "catalog.read", "content.read"}, Key: []byte(strings.Repeat("K", 32)), MerchantOrigin: "https://merchant.test", AdminOrigin: "https://admin.test"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CheckReady(ctx); err == nil {
		t.Fatal("old schema with basic identity tables was declared ready")
	}
	if err := database.Migrate(ctx, db, migrations.Files); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckReady(ctx); err != nil {
		t.Fatal("fully migrated database not ready", err)
	}
	// A later additive migration must not force already-running compatible binaries out of service.
	if _, err := db.Exec("INSERT INTO schema_migrations(version,checksum) VALUES ('9999_future_expand.sql','future')"); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckReady(ctx); err != nil {
		t.Fatal("future expand history rejected", err)
	}
	if _, err := db.Exec("UPDATE schema_migrations SET checksum='changed' WHERE version LIKE '0002%'"); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckReady(ctx); err == nil {
		t.Fatal("changed migration was declared ready")
	}
}
