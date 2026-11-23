package assets

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/testutil"
	"dianying.local/backend/migrations"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestCloudReplicaMigrationPreservesHistoryAndRejectsIncompleteNewLocations(t *testing.T) {
	db := testutil.Database(t)
	prior := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() < "0023_cloud_replica_locations.sql" {
			data, err := fs.ReadFile(migrations.Files, entry.Name())
			if err != nil {
				t.Fatal(err)
			}
			prior[entry.Name()] = &fstest.MapFile{Data: data}
		}
	}
	if err = database.Migrate(context.Background(), db, prior); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"INSERT INTO merchant_users(id,email,password_hash) VALUES('00000000-0000-0000-0000-000000000001','migration@example.test','unused-test-hash')",
		"INSERT INTO workspaces(id,name) VALUES('00000000-0000-0000-0000-000000000002','migration')",
		"INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES('00000000-0000-0000-0000-000000000003','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000001','old',now())",
		"INSERT INTO file_versions(id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at) VALUES('00000000-0000-0000-0000-000000000004','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000003','ready',repeat('a',64),3,'{}','dev-media-v1',now())",
		"INSERT INTO file_replicas(id,workspace_id,version_id,provider,storage_key,sha256,byte_size,state,created_at) VALUES('00000000-0000-0000-0000-000000000005','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000004','oss','legacy-key',repeat('a',64),3,'ready',now())",
	} {
		if _, err = db.Exec(sql); err != nil {
			t.Fatal(err)
		}
	}
	if err = database.Migrate(context.Background(), db, migrations.Files); err != nil {
		t.Fatal(err)
	}
	var preserved bool
	if err = db.QueryRow("SELECT storage_key='legacy-key' AND backend_id IS NULL AND storage_bucket IS NULL AND storage_region IS NULL FROM file_replicas WHERE provider='oss'").Scan(&preserved); err != nil || !preserved {
		t.Fatal("historical cloud location was invented or lost", err)
	}
	insert := "INSERT INTO file_replicas(id,workspace_id,version_id,provider,storage_key,sha256,byte_size,state,created_at,backend_id,storage_bucket,storage_region) VALUES($1,'00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000004','r2',$2,repeat('a',64),3,'ready',now(),$3,$4,$5)"
	for _, values := range [][]any{{nil, "private", "auto"}, {"r2-verified", nil, "auto"}, {"r2-verified", "private", nil}} {
		_, err = db.Exec(insert, identity.NewID(), "verification/"+identity.NewID(), values[0], values[1], values[2])
		var constraint *pgconn.PgError
		if !errors.As(err, &constraint) || constraint.Code != "23514" || constraint.ConstraintName != "file_replica_location_complete" {
			t.Fatal("incomplete cloud location was not rejected by location constraint", err)
		}
	}
	if _, err = db.Exec(insert, identity.NewID(), "verification/"+identity.NewID(), "r2-verified", "private", "auto"); err != nil {
		t.Fatal("complete location rejected", err)
	}
	if _, err = db.Exec("UPDATE file_replicas SET backend_id='invented' WHERE provider='oss'"); err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Fatal("historical location was silently rebound", err)
	}
	for _, provider := range []string{"oss", "r2"} {
		t.Run(provider+" replica cannot be deleted", func(t *testing.T) {
			_, err := db.Exec("DELETE FROM file_replicas WHERE provider=$1", provider)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Message != "published file replica is immutable" {
				t.Fatalf("direct deletion of a ready replica was not rejected: %v", err)
			}
		})
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM file_replicas").Scan(&count); err != nil || count != 2 {
		t.Fatalf("ready replica records were lost: count=%d, err=%v", count, err)
	}
}
