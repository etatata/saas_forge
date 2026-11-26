package database

import (
	"context"
	"io/fs"
	"testing"
	"testing/fstest"

	migrations "saasforge.local/backend/migrations-saasforge"
)

func migrationFilesWithout(t *testing.T, excluded ...string) fstest.MapFS {
	t.Helper()
	excludedSet := make(map[string]struct{}, len(excluded))
	for _, name := range excluded {
		excludedSet[name] = struct{}{}
	}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{}
	for _, entry := range entries {
		if _, ok := excludedSet[entry.Name()]; ok {
			continue
		}
		data, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = &fstest.MapFile{Data: data}
	}
	return files
}

func TestLegacyConversionAuditMapsRowsAndReplays(t *testing.T) {
	db := testDatabase(t)
	ctx := context.Background()

	// Apply the canonical baseline first. The source relations are introduced
	// before the historical conversion migrations to model a legacy database.
	if err := Migrate(ctx, db, migrationFilesWithout(t,
		"0010_legacy_to_canonical.sql",
		"0011_payment_idempotency.sql",
		"0012_admin_operations.sql",
		"0013_legacy_media_ai_snapshot.sql",
		"0014_legacy_conversion_audit.sql",
	)); err != nil {
		t.Fatal(err)
	}
	_, err := db.Exec(`
CREATE TABLE merchant_users (id uuid, email text, password_hash text, email_verified_at timestamptz);
CREATE TABLE workspace_memberships (workspace_id uuid, user_id uuid, role text);
CREATE TABLE file_replicas (workspace_id uuid, storage_key text);
CREATE TABLE system_asset_files (object_key text);
CREATE TABLE generation_reserves (id uuid, workspace_id uuid, amount bigint, status text, idempotency_key text);
CREATE TABLE ai_calls (id uuid, workspace_id uuid, capability_id uuid, status text, input jsonb);
CREATE TABLE ai_generations (id uuid, run_id uuid, status text, provider_request_id text, cost_minor bigint);
CREATE TABLE files (id uuid);
CREATE TABLE file_versions (id uuid);
CREATE TABLE upload_sessions (id uuid);

INSERT INTO users (id, email) VALUES ('00000000-0000-0000-0000-000000000010', 'canonical@example.test');
INSERT INTO workspaces (id, name, slug) VALUES ('00000000-0000-0000-0000-000000000001', 'Canonical', 'canonical');
INSERT INTO ai_capabilities (id, key, media_type) VALUES ('00000000-0000-0000-0000-000000000030', 'legacy-capability', 'text');

INSERT INTO merchant_users (id, email, password_hash) VALUES ('00000000-0000-0000-0000-000000000011', 'legacy@example.test', 'hash');
INSERT INTO workspace_memberships (workspace_id, user_id, role) VALUES ('00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000011', 'member');
INSERT INTO file_replicas (workspace_id, storage_key) VALUES ('00000000-0000-0000-0000-000000000001', 'legacy/object');
INSERT INTO system_asset_files (object_key) VALUES ('system/object');
INSERT INTO generation_reserves (id, workspace_id, amount, status, idempotency_key) VALUES ('00000000-0000-0000-0000-000000000040', '00000000-0000-0000-0000-000000000001', 7, 'reserved', 'legacy-reserve');
INSERT INTO ai_calls (id, workspace_id, capability_id, status, input) VALUES ('00000000-0000-0000-0000-000000000050', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000030', 'queued', '{"prompt":"hello"}');
INSERT INTO ai_generations (id, run_id, status, provider_request_id, cost_minor) VALUES ('00000000-0000-0000-0000-000000000051', '00000000-0000-0000-0000-000000000050', 'succeeded', 'provider-1', 3);
INSERT INTO files (id) VALUES ('00000000-0000-0000-0000-000000000060');
INSERT INTO file_versions (id) VALUES ('00000000-0000-0000-0000-000000000061');
INSERT INTO upload_sessions (id) VALUES ('00000000-0000-0000-0000-000000000062');
`)
	if err != nil {
		t.Fatal(err)
	}

	if err := Migrate(ctx, db, migrations.Files); err != nil {
		t.Fatal(err)
	}

	assertConversionRun := func(source, status string, sourceCount, converted, unresolved int) {
		t.Helper()
		var gotStatus string
		var gotSource, gotConverted, gotUnresolved int
		if err := db.QueryRow(`SELECT status, source_count, converted_count, unresolved_count FROM legacy_conversion_runs WHERE source_table = $1`, source).
			Scan(&gotStatus, &gotSource, &gotConverted, &gotUnresolved); err != nil {
			t.Fatal(err)
		}
		if gotStatus != status || gotSource != sourceCount || gotConverted != converted || gotUnresolved != unresolved {
			t.Fatalf("%s conversion = %s/%d/%d/%d, want %s/%d/%d/%d", source, gotStatus, gotSource, gotConverted, gotUnresolved, status, sourceCount, converted, unresolved)
		}
	}
	assertConversionRun("merchant_users", "converted", 1, 1, 0)
	assertConversionRun("workspace_memberships", "converted", 1, 1, 0)
	assertConversionRun("file_replicas", "converted", 1, 1, 0)
	assertConversionRun("system_asset_files", "converted", 1, 1, 0)
	assertConversionRun("generation_reserves", "converted", 1, 1, 0)
	assertConversionRun("ai_calls", "converted", 1, 1, 0)
	assertConversionRun("ai_generations", "converted", 1, 1, 0)
	assertConversionRun("files", "partial", 1, 0, 1)
	assertConversionRun("file_versions", "partial", 1, 0, 1)
	assertConversionRun("upload_sessions", "partial", 1, 0, 1)

	var issues int
	if err := db.QueryRow(`SELECT count(*) FROM legacy_conversion_issues`).Scan(&issues); err != nil {
		t.Fatal(err)
	}
	if issues != 3 {
		t.Fatalf("conversion issues = %d, want 3", issues)
	}

	var before int
	if err := db.QueryRow(`SELECT count(*) FROM storage_objects`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version = '0014_legacy_conversion_audit.sql'`); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db, migrations.Files); err != nil {
		t.Fatal(err)
	}
	var after int
	if err := db.QueryRow(`SELECT count(*) FROM storage_objects`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("storage objects after conversion replay = %d, want %d", after, before)
	}
	assertConversionRun("files", "partial", 1, 0, 1)
}
