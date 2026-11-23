package filevault

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/testutil"
	"dianying.local/backend/migrations"
	"github.com/jackc/pgx/v5/pgconn"
)

const organizationCleanupMigration = "0113_file_version_organization_cleanup.sql"

func organizationMigrationFiles(t *testing.T, includeCleanup bool) fs.FS {
	t.Helper()
	files := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() > organizationCleanupMigration || (!includeCleanup && entry.Name() == organizationCleanupMigration) {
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

func organizationSQL(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), query); err != nil {
		t.Fatal(err)
	}
}

func organizationScalar(t *testing.T, db *sql.DB, query string) string {
	t.Helper()
	var value string
	if err := db.QueryRowContext(context.Background(), query).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func organizationBaseline(t *testing.T) *sql.DB {
	t.Helper()
	db := testutil.Database(t)
	if err := database.Migrate(context.Background(), db, organizationMigrationFiles(t, false)); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`INSERT INTO merchant_users(id,email,password_hash) VALUES('00000000-0000-0000-0000-000000000001','organization-migration@example.test','unused-test-hash')`,
		`INSERT INTO workspaces(id,name) VALUES('00000000-0000-0000-0000-000000000002','organization migration')`,
		`INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES('00000000-0000-0000-0000-000000000003','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000001','preserved.png',now())`,
		`INSERT INTO file_versions(id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at) VALUES('00000000-0000-0000-0000-000000000004','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000003','ready',repeat('a',64),3,'{"kind":"image"}','dev-media-v1',now())`,
		`INSERT INTO file_replicas(id,workspace_id,version_id,provider,storage_key,sha256,byte_size,state,created_at,backend_id,storage_bucket,storage_region) VALUES('00000000-0000-0000-0000-000000000005','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000004','r2','preserved/exact-object',repeat('a',64),3,'ready',now(),'existing-backend','existing-bucket','auto')`,
		`INSERT INTO upload_sessions(id,workspace_id,file_id,version_id,user_id,idempotency_key,payload_hash,content_type,rights_basis,expected_sha256,expected_bytes,state,staging_key,expires_at,created_at) VALUES('00000000-0000-0000-0000-000000000006','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000003','00000000-0000-0000-0000-000000000004','00000000-0000-0000-0000-000000000001','preserve','fingerprint','image/png','synthetic',repeat('a',64),3,'ready','private-staging',now()+interval '1 hour',now())`,
		`INSERT INTO asset_licenses(id,workspace_id,subject_type,subject_id,purpose,region,starts_at,expires_at,evidence_ref,rights_basis,scope,created_by) VALUES('00000000-0000-0000-0000-000000000007','00000000-0000-0000-0000-000000000002','file','00000000-0000-0000-0000-000000000004','marketing','CN',now(),now()+interval '1 year','preserved synthetic reference','synthetic','workspace','00000000-0000-0000-0000-000000000001')`,
		`INSERT INTO asset_folders(id,workspace_id,name,created_by) VALUES('00000000-0000-0000-0000-000000000008','00000000-0000-0000-0000-000000000002','current folder','00000000-0000-0000-0000-000000000001')`,
		`INSERT INTO asset_organizations(workspace_id,version_id,folder_id,revision) VALUES('00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000004','00000000-0000-0000-0000-000000000008',7)`,
	} {
		organizationSQL(t, db, query)
	}
	return db
}

// The fixture has an authoritative, non-default directory, while the legacy
// file columns remain empty. Cleanup must never overwrite that directory.
func organizationFacts(t *testing.T, db *sql.DB, includeLegacy bool) string {
	t.Helper()
	version := "to_jsonb(v)-'folder_id'-'organization_revision'"
	if includeLegacy {
		version = "to_jsonb(v)"
	}
	return organizationScalar(t, db, `SELECT jsonb_build_object(
	 'files',(SELECT jsonb_agg(to_jsonb(f) ORDER BY id) FROM files f),
	 'versions',(SELECT jsonb_agg(`+version+` ORDER BY id) FROM file_versions v),
	 'replicas',(SELECT jsonb_agg(to_jsonb(r) ORDER BY id) FROM file_replicas r),
	 'uploads',(SELECT jsonb_agg(to_jsonb(u) ORDER BY id) FROM upload_sessions u),
	 'licenses',(SELECT jsonb_agg(to_jsonb(l) ORDER BY id) FROM asset_licenses l),
	 'folders',(SELECT jsonb_agg(to_jsonb(f) ORDER BY id) FROM asset_folders f),
	 'organizations',(SELECT jsonb_agg(to_jsonb(o) ORDER BY workspace_id,version_id) FROM asset_organizations o))::text`)
}

func assertOrganizationCleanup(t *testing.T, db *sql.DB) {
	t.Helper()
	if got := organizationScalar(t, db, `SELECT count(*)::text FROM information_schema.columns WHERE table_schema=current_schema() AND table_name IN ('file_versions','filevault_versions') AND column_name IN ('folder_id','organization_revision')`); got != "0" {
		t.Fatalf("legacy organization columns remain: %s", got)
	}
	if got := organizationScalar(t, db, `SELECT count(*)::text FROM pg_class WHERE relnamespace=current_schema()::regnamespace AND relname='file_versions_folder_idx'`); got != "0" {
		t.Fatal("legacy organization index remains")
	}
	if got := organizationScalar(t, db, `SELECT count(*)::text FROM pg_constraint WHERE conrelid='file_versions'::regclass AND conname='file_versions_folder_fk'`); got != "0" {
		t.Fatal("legacy organization foreign key remains")
	}
	if got := organizationScalar(t, db, `SELECT string_agg(column_name,',' ORDER BY ordinal_position) FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='filevault_versions'`); got != "id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at" {
		t.Fatalf("unexpected controlled view columns: %s", got)
	}
	for _, query := range []string{
		`UPDATE filevault_versions SET id=id WHERE false`,
		`DELETE FROM filevault_versions WHERE false`,
		`INSERT INTO filevault_versions SELECT * FROM filevault_versions WHERE false`,
	} {
		_, err := db.ExecContext(context.Background(), query)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "55000" {
			t.Fatalf("file metadata view accepted a write: %v", err)
		}
	}
}

func TestFileOrganizationCleanupEmptyAndNonemptyUpgrade(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		db := testutil.Database(t)
		if err := database.Migrate(context.Background(), db, organizationMigrationFiles(t, true)); err != nil {
			t.Fatal(err)
		}
		assertOrganizationCleanup(t, db)
	})
	t.Run("preserve_current_directory_and_replay", func(t *testing.T) {
		db := organizationBaseline(t)
		before := organizationFacts(t, db, false)
		for i := 0; i < 2; i++ {
			if err := database.Migrate(context.Background(), db, organizationMigrationFiles(t, true)); err != nil {
				t.Fatal(err)
			}
			assertOrganizationCleanup(t, db)
			if after := organizationFacts(t, db, false); after != before {
				t.Fatal("cleanup changed file facts, references or current directory")
			}
			if got := organizationScalar(t, db, `SELECT count(*)::text FROM schema_migrations WHERE version='0113_file_version_organization_cleanup.sql'`); got != "1" {
				t.Fatal("cleanup migration was not recorded exactly once")
			}
		}
		if got := organizationScalar(t, db, `SELECT (SELECT jsonb_agg(to_jsonb(v) ORDER BY id) FROM filevault_versions v)=(SELECT jsonb_agg(to_jsonb(v) ORDER BY id) FROM file_versions v)`); got != "true" {
			t.Fatal("controlled view lost file metadata")
		}
		// New base-table columns must not silently expand the cross-domain view.
		organizationSQL(t, db, `ALTER TABLE file_versions ADD COLUMN synthetic_private_metadata text`)
		if got := organizationScalar(t, db, `SELECT count(*)::text FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='filevault_versions' AND column_name='synthetic_private_metadata'`); got != "0" {
			t.Fatal("controlled view exposed a new internal column")
		}
	})
}

func TestFileOrganizationCleanupRejectsLegacyFacts(t *testing.T) {
	for _, tc := range []struct{ name, setup string }{
		{"folder_without_directory", `DELETE FROM asset_organizations; INSERT INTO file_versions(id,workspace_id,file_id,state,policy_version,created_at,folder_id) VALUES('00000000-0000-0000-0000-000000000009','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000003','pending','dev-media-v1',now(),'00000000-0000-0000-0000-000000000008')`},
		{"revision_without_folder", `INSERT INTO file_versions(id,workspace_id,file_id,state,policy_version,created_at,organization_revision) VALUES('00000000-0000-0000-0000-000000000009','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000003','pending','dev-media-v1',now(),4)`},
		{"matching_directory", `INSERT INTO file_versions(id,workspace_id,file_id,state,policy_version,created_at,folder_id,organization_revision) VALUES('00000000-0000-0000-0000-000000000009','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000003','pending','dev-media-v1',now(),'00000000-0000-0000-0000-000000000008',7); INSERT INTO asset_organizations(workspace_id,version_id,folder_id,revision) VALUES('00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000009','00000000-0000-0000-0000-000000000008',7)`},
		{"conflicting_directory", `INSERT INTO file_versions(id,workspace_id,file_id,state,policy_version,created_at,folder_id,organization_revision) VALUES('00000000-0000-0000-0000-000000000009','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000003','pending','dev-media-v1',now(),'00000000-0000-0000-0000-000000000008',7); INSERT INTO asset_organizations(workspace_id,version_id,folder_id,revision) VALUES('00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000009',NULL,8)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := organizationBaseline(t)
			organizationSQL(t, db, tc.setup)
			assertOrganizationRejected(t, db, "FILE_VERSION_ORGANIZATION_MAPPING_REQUIRED", "")
		})
	}
}

func organizationSchemaSnapshot(t *testing.T, db *sql.DB) string {
	t.Helper()
	return organizationScalar(t, db, `SELECT jsonb_build_object(
	 'ledger',(SELECT jsonb_agg(to_jsonb(m) ORDER BY version) FROM schema_migrations m),
	 'view',(SELECT jsonb_build_object('oid',c.oid,'owner',c.relowner,'acl',c.relacl,'options',c.reloptions,'comment',obj_description(c.oid,'pg_class'),'definition',pg_get_viewdef(c.oid)) FROM pg_class c WHERE c.oid='filevault_versions'::regclass),
	 'columns',(SELECT jsonb_agg(jsonb_build_object('name',a.attname,'acl',a.attacl,'options',a.attoptions,'comment',col_description(a.attrelid,a.attnum)) ORDER BY a.attnum) FROM pg_attribute a WHERE a.attrelid='filevault_versions'::regclass AND a.attnum>0 AND NOT a.attisdropped),
	 'column_defaults',(SELECT jsonb_agg(to_jsonb(d) ORDER BY oid) FROM pg_attrdef d WHERE d.adrelid='filevault_versions'::regclass),
	 'rules',(SELECT jsonb_agg(to_jsonb(r) ORDER BY oid) FROM pg_rewrite r WHERE r.ev_class='filevault_versions'::regclass),
	 'triggers',(SELECT jsonb_agg(to_jsonb(g) ORDER BY oid) FROM pg_trigger g WHERE g.tgrelid='filevault_versions'::regclass),
	 'base_columns',(SELECT jsonb_agg(jsonb_build_object('name',column_name,'default',column_default) ORDER BY ordinal_position) FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='file_versions'),
	 'base_indexes',(SELECT jsonb_agg(indexdef ORDER BY indexname) FROM pg_indexes WHERE schemaname=current_schema() AND tablename='file_versions'),
	 'base_constraints',(SELECT jsonb_agg(pg_get_constraintdef(oid) ORDER BY conname) FROM pg_constraint WHERE conrelid='file_versions'::regclass),
	 'defaults',(SELECT jsonb_agg(to_jsonb(d) ORDER BY oid) FROM pg_default_acl d WHERE d.defaclnamespace=current_schema()::regnamespace))::text`)
}

func assertOrganizationRejected(t *testing.T, db *sql.DB, message, code string) {
	t.Helper()
	facts, schema := organizationFacts(t, db, true), organizationSchemaSnapshot(t, db)
	err := database.Migrate(context.Background(), db, organizationMigrationFiles(t, true))
	if message != "" && (err == nil || !strings.Contains(err.Error(), message)) {
		t.Fatalf("expected %s, got %v", message, err)
	}
	if code != "" {
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != code {
			t.Fatalf("expected SQLSTATE %s, got %v", code, err)
		}
	}
	if organizationFacts(t, db, true) != facts || organizationSchemaSnapshot(t, db) != schema {
		t.Fatal("rejected migration changed data, view metadata, columns or ledger")
	}
}

func TestFileOrganizationCleanupRejectsViewCustomization(t *testing.T) {
	for _, tc := range []struct{ name, setup string }{
		{"owner", `ALTER VIEW filevault_versions OWNER TO pg_database_owner`},
		{"relation_acl", `GRANT SELECT ON filevault_versions TO PUBLIC`},
		{"column_acl", `GRANT SELECT(id) ON filevault_versions TO PUBLIC`},
		{"options", `ALTER VIEW filevault_versions SET (security_barrier=true)`},
		{"custom_projection", `CREATE OR REPLACE VIEW filevault_versions AS SELECT DISTINCT * FROM file_versions WHERE state='ready'`},
		{"relation_comment", `COMMENT ON VIEW filevault_versions IS 'preserve custom view comment'`},
		{"column_comment", `COMMENT ON COLUMN filevault_versions.folder_id IS 'preserve legacy column comment'`},
		{"column_default", `ALTER VIEW filevault_versions ALTER COLUMN state SET DEFAULT 'pending'`},
		{"custom_rule", `CREATE RULE preserve_rule AS ON DELETE TO filevault_versions DO INSTEAD NOTHING`},
		{"custom_trigger", `CREATE FUNCTION preserve_view_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$; CREATE TRIGGER preserve_view_write INSTEAD OF UPDATE ON filevault_versions FOR EACH ROW EXECUTE FUNCTION preserve_view_write()`},
		{"default_acl", `DO $$ BEGIN EXECUTE format('ALTER DEFAULT PRIVILEGES IN SCHEMA %I GRANT SELECT ON TABLES TO PUBLIC',current_schema()); END $$`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := organizationBaseline(t)
			organizationSQL(t, db, tc.setup)
			assertOrganizationRejected(t, db, "FILEVAULT_VIEW_METADATA_REVIEW_REQUIRED", "")
		})
	}
}

func TestFileOrganizationCleanupPreservesUnknownDependencies(t *testing.T) {
	t.Run("dependent_view", func(t *testing.T) {
		db := organizationBaseline(t)
		organizationSQL(t, db, `CREATE VIEW custom_file_directory AS SELECT id,folder_id FROM filevault_versions`)
		before := organizationScalar(t, db, `SELECT jsonb_agg(to_jsonb(v) ORDER BY id)::text FROM custom_file_directory v`)
		assertOrganizationRejected(t, db, "", "2BP01")
		if after := organizationScalar(t, db, `SELECT jsonb_agg(to_jsonb(v) ORDER BY id)::text FROM custom_file_directory v`); after != before {
			t.Fatal("dependent view was changed or removed")
		}
	})
	for _, tc := range []struct{ name, setup string }{
		{"custom_index", `CREATE INDEX custom_file_directory_idx ON file_versions(folder_id,organization_revision)`},
		{"custom_constraint", `ALTER TABLE file_versions ADD CONSTRAINT custom_directory_limit CHECK(organization_revision<100)`},
		{"custom_legacy_default", `ALTER TABLE file_versions ALTER COLUMN organization_revision SET DEFAULT 1`},
		{"same_name_cross_column_check", `ALTER TABLE file_versions DROP CONSTRAINT file_versions_organization_revision_check; ALTER TABLE file_versions ADD CONSTRAINT file_versions_organization_revision_check CHECK(organization_revision>=0 AND (byte_size IS NULL OR byte_size<=1048576))`},
		{"same_name_single_column_check", `ALTER TABLE file_versions DROP CONSTRAINT file_versions_organization_revision_check; ALTER TABLE file_versions ADD CONSTRAINT file_versions_organization_revision_check CHECK(organization_revision>=0 AND organization_revision<100)`},
		{"same_name_foreign_key_action", `ALTER TABLE file_versions DROP CONSTRAINT file_versions_folder_fk; ALTER TABLE file_versions ADD CONSTRAINT file_versions_folder_fk FOREIGN KEY(workspace_id,folder_id) REFERENCES asset_folders(workspace_id,id) ON DELETE CASCADE`},
		{"same_name_index_columns", `DROP INDEX file_versions_folder_idx; CREATE INDEX file_versions_folder_idx ON file_versions(workspace_id,folder_id,byte_size)`},
		{"same_name_index_expression", `DROP INDEX file_versions_folder_idx; CREATE INDEX file_versions_folder_idx ON file_versions(workspace_id,(coalesce(folder_id,workspace_id)))`},
		{"same_name_index_predicate", `DROP INDEX file_versions_folder_idx; CREATE INDEX file_versions_folder_idx ON file_versions(workspace_id,folder_id) WHERE state='ready'`},
		{"same_name_index_order", `DROP INDEX file_versions_folder_idx; CREATE INDEX file_versions_folder_idx ON file_versions(workspace_id,folder_id DESC)`},
		{"same_name_index_uniqueness", `DROP INDEX file_versions_folder_idx; CREATE UNIQUE INDEX file_versions_folder_idx ON file_versions(workspace_id,folder_id)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := organizationBaseline(t)
			organizationSQL(t, db, tc.setup)
			assertOrganizationRejected(t, db, "FILE_VERSION_ORGANIZATION_DEPENDENCY_REVIEW_REQUIRED", "")
		})
	}
}
