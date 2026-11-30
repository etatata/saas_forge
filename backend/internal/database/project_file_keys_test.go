package database_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/testutil"
	migrations "saasforge.local/backend/migrations-saasforge"
)

func TestProjectFileKeyBackfill(t *testing.T) {
	db := testutil.MigratedDatabase(t)
	var wid string
	require.NoError(t, db.QueryRow("INSERT INTO workspaces(name,slug) VALUES ('Files','files') RETURNING id").Scan(&wid))
	const digest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	base := "workspaces/" + wid + "/"
	var cfg string
	require.NoError(t, db.QueryRow(`INSERT INTO platform_config_versions(namespace,revision,schema_version,state,payload,idempotency_key) VALUES ('storage',1,1,'published','{"provider":"r2","bucket":"test-archive","region":"auto","prefix":"old/"}','files-test') RETURNING id`).Scan(&cfg))
	_, err := db.Exec("INSERT INTO platform_config_current(namespace,revision,version_id) VALUES ('storage',1,$1)", cfg)
	require.NoError(t, err)
	var ids []string
	for _, key := range []string{base + "direct", "old/" + base + "known", base + "collision", "old/" + base + "collision", "other/" + base + "ambiguous", base + "../escape"} {
		var id string
		require.NoError(t, db.QueryRow("INSERT INTO storage_objects(workspace_id,purpose,object_key,version) VALUES ($1,'attachment',$2,'v1') RETURNING id", wid, key).Scan(&id))
		ids = append(ids, id)
		if strings.HasPrefix(key, "old/") {
			_, err = db.Exec(`INSERT INTO storage_object_placements(storage_object_id,placement_status,provider,backend_id,bucket,region,object_key,sha256,byte_size) VALUES ($1,'known','r2','active','test-archive','auto',$2,$3,19)`, id, key, digest)
		} else {
			_, err = db.Exec(`INSERT INTO storage_object_placements(storage_object_id,placement_status,object_key) VALUES ($1,'unknown',$2)`, id, key)
		}
		require.NoError(t, err)
	}
	sql, err := migrations.Files.ReadFile("0026_project_file_keys.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.Exec(string(sql))
		require.NoError(t, err)
	}
	want := []string{base + "direct", base + "known", "", "", "", ""}
	for i, id := range ids {
		var key, sha string
		require.NoError(t, db.QueryRow("SELECT COALESCE(logical_key,''),COALESCE(content_sha256,'') FROM storage_objects WHERE id=$1", id).Scan(&key, &sha))
		require.Equal(t, want[i], key)
		if i == 1 {
			require.Equal(t, digest, sha)
		}
	}
}
