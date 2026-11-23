package filevault

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/testutil"
	"dianying.local/backend/migrations"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestFilevaultMigrationPreservesReferencesAndReadOnlyViews(t *testing.T) {
	ctx := context.Background()
	db := testutil.Database(t)
	prior := fstest.MapFS{}
	throughExtraction := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() <= "0039_filevault_read_views.sql" {
			data, err := fs.ReadFile(migrations.Files, entry.Name())
			if err != nil {
				t.Fatal(err)
			}
			throughExtraction[entry.Name()] = &fstest.MapFile{Data: data}
		}
		if entry.Name() < "0039_filevault_read_views.sql" {
			data, err := fs.ReadFile(migrations.Files, entry.Name())
			if err != nil {
				t.Fatal(err)
			}
			prior[entry.Name()] = &fstest.MapFile{Data: data}
		}
	}
	if err := database.Migrate(ctx, db, prior); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`INSERT INTO merchant_users(id,email,password_hash) VALUES('00000000-0000-0000-0000-000000000001','vault-migration@example.test','unused-test-hash')`,
		`INSERT INTO workspaces(id,name) VALUES('00000000-0000-0000-0000-000000000002','vault migration')`,
		`INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES('00000000-0000-0000-0000-000000000003','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000001','preserved.png',now())`,
		`INSERT INTO file_versions(id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at) VALUES('00000000-0000-0000-0000-000000000004','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000003','ready',repeat('a',64),3,'{"kind":"image"}','dev-media-v1',now())`,
		`INSERT INTO file_replicas(id,workspace_id,version_id,provider,storage_key,sha256,byte_size,state,created_at,backend_id,storage_bucket,storage_region) VALUES('00000000-0000-0000-0000-000000000005','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000004','r2','preserved/exact-object',repeat('a',64),3,'ready',now(),'existing-backend','existing-bucket','auto')`,
		`INSERT INTO upload_sessions(id,workspace_id,file_id,version_id,user_id,idempotency_key,payload_hash,content_type,rights_basis,expected_sha256,expected_bytes,state,staging_key,expires_at,created_at) VALUES('00000000-0000-0000-0000-000000000006','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000003','00000000-0000-0000-0000-000000000004','00000000-0000-0000-0000-000000000001','preserve','fingerprint','image/png','synthetic',repeat('a',64),3,'ready','private-staging',now()+interval '1 hour',now())`,
		`INSERT INTO asset_licenses(id,workspace_id,subject_type,subject_id,purpose,region,starts_at,expires_at,evidence_ref,rights_basis,scope,created_by) VALUES('00000000-0000-0000-0000-000000000007','00000000-0000-0000-0000-000000000002','file','00000000-0000-0000-0000-000000000004','marketing','CN',now(),now()+interval '1 year','preserved synthetic reference','synthetic','workspace','00000000-0000-0000-0000-000000000001')`,
		`INSERT INTO system_asset_files(id,provider,storage_key,content_type,sha256,byte_size,media,policy_version,created_at) VALUES('00000000-0000-0000-0000-000000000008','local-development','00000000-0000-0000-0000-000000000009','image/png',repeat('b',64),4,'{"kind":"image"}','dev-media-v1',now())`,
		`INSERT INTO system_assets(id,name,kind,file_id,rights_basis,evidence_ref,browsable,previewable,generation_purposes,created_by,created_at,updated_at) VALUES('00000000-0000-0000-0000-000000000010','preserved platform','image','00000000-0000-0000-0000-000000000008','synthetic','preserved platform reference',true,true,ARRAY['marketing'],'test:operator',now(),now())`,
		`INSERT INTO merchant_avatar_versions(id,user_id,sha256,byte_size) VALUES('00000000-0000-0000-0000-000000000011','00000000-0000-0000-0000-000000000001',repeat('c',64),5)`,
	} {
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	tables := []string{"files", "file_versions", "file_replicas", "upload_sessions", "asset_licenses", "system_asset_files", "system_assets", "merchant_avatar_versions"}
	snapshot := func(table string) string {
		t.Helper()
		var out string
		if err := db.QueryRowContext(ctx, `SELECT jsonb_agg(to_jsonb(r) ORDER BY id)::text FROM `+table+` r`).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := map[string]string{}
	for _, table := range tables {
		before[table] = snapshot(table)
	}
	// Keep the original extraction's full-row preservation assertion. Later
	// contract migrations have their own upgrade tests and may remove columns.
	if err := database.Migrate(ctx, db, throughExtraction); err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if after := snapshot(table); after != before[table] {
			t.Fatalf("migration changed %s references or metadata", table)
		}
	}
	for view, table := range map[string]string{"filevault_files": "files", "filevault_versions": "file_versions", "filevault_replicas": "file_replicas", "filevault_platform_files": "system_asset_files"} {
		if got := snapshot(view); got != before[table] {
			t.Fatalf("%s lost original metadata", view)
		}
	}
	var upload, version string
	if err := db.QueryRowContext(ctx, `SELECT id::text,version_id::text FROM filevault_uploads`).Scan(&upload, &version); err != nil || upload != "00000000-0000-0000-0000-000000000006" || version != "00000000-0000-0000-0000-000000000004" {
		t.Fatal("upload identity lost", err)
	}
	for _, view := range []string{"filevault_files", "filevault_versions", "filevault_replicas", "filevault_platform_files", "filevault_uploads"} {
		_, err := db.ExecContext(ctx, `UPDATE `+view+` SET id=id WHERE false`)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "55000" {
			t.Fatalf("%s is not read-only: %v", view, err)
		}
	}
	var privateColumns int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='filevault_uploads' AND column_name IN ('staging_key','validation_token','lease_until','payload_hash')`).Scan(&privateColumns); err != nil || privateColumns != 0 {
		t.Fatal("upload view exposes validation internals", err)
	}
	var mixed bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM filevault_versions v JOIN filevault_platform_files f ON f.id=v.id)`).Scan(&mixed); err != nil || mixed {
		t.Fatal("platform and workspace identity mixed", err)
	}
	// The existing cross-scope FK still refuses a platform file as a workspace version.
	_, err = db.ExecContext(ctx, `INSERT INTO upload_sessions(id,workspace_id,file_id,version_id,user_id,idempotency_key,payload_hash,content_type,rights_basis,expected_sha256,expected_bytes,state,expires_at,created_at) VALUES('00000000-0000-0000-0000-000000000012','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000003','00000000-0000-0000-0000-000000000008','00000000-0000-0000-0000-000000000001','invalid-platform-reference','fingerprint','image/png','synthetic',repeat('b',64),4,'awaiting_upload',now(),now())`)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "23503" {
		t.Fatalf("platform file accepted as workspace version: %v", err)
	}
}
