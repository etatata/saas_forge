package testutil_test

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"testing"

	"saasforge.local/backend/internal/testutil"
	migrations "saasforge.local/backend/migrations-saasforge"
)

func TestMigratedDatabaseIsolatesWritesAndPreservesRawFixture(t *testing.T) {
	raw := testutil.Database(t)
	template := os.Getenv("TEST_DATABASE_TEMPLATE")
	var root, rawSchema string
	if err := raw.QueryRow("SELECT current_database(), current_schema()").Scan(&root, &rawSchema); err != nil {
		t.Fatal(err)
	}
	var empty bool
	if err := raw.QueryRow("SELECT to_regclass('schema_migrations') IS NULL").Scan(&empty); err != nil || !empty {
		t.Fatal("raw fixture must start without a migration ledger", err)
	}
	if template != "" {
		var connectionsAllowed bool
		if err := raw.QueryRow("SELECT datallowconn FROM pg_database WHERE datname=$1", template).Scan(&connectionsAllowed); err != nil || connectionsAllowed {
			t.Fatal("disposable template must be closed to connections", err)
		}
	}

	a := testutil.MigratedDatabase(t)
	if _, err := a.Exec("CREATE TABLE fixture_observation (n integer PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	// Reopen exactly as the independent Worker does, and read the committed write.
	u, err := url.Parse(testutil.ReconnectURL(t, a))
	if err != nil {
		t.Fatal("invalid fixture reconnection URL")
	}
	var first, schema string
	if err := a.QueryRow("SELECT current_database(), current_schema()").Scan(&first, &schema); err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	otherConnection, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer otherConnection.Close()
	if _, err := a.Exec("INSERT INTO fixture_observation VALUES (1)"); err != nil {
		t.Fatal(err)
	}
	var seen int
	if err := otherConnection.QueryRow("SELECT n FROM fixture_observation").Scan(&seen); err != nil || seen != 1 {
		t.Fatal("reconnection missed the fixture's committed row", err)
	}

	var second, secondSchema string
	t.Run("independent_fixture", func(t *testing.T) {
		b := testutil.MigratedDatabase(t)
		if err := b.QueryRow("SELECT current_database(), current_schema(), to_regclass('fixture_observation') IS NULL").Scan(&second, &secondSchema, &empty); err != nil || !empty {
			t.Fatal("second fixture saw another fixture's writes", err)
		}
		if template != "" && (first == root || second == root || first == second || first == template || second == template) {
			t.Fatal("each fixture must have an independent clone")
		}
		if template == "" && (first != root || second != root || schema == secondSchema || schema == rawSchema || secondSchema == rawSchema) {
			t.Fatal("schema mode must use independent schemas in the original database")
		}
		files, err := fs.ReadDir(migrations.Files, ".")
		if err != nil {
			t.Fatal(err)
		}
		var count int
		if err := b.QueryRow("SELECT count(*) FROM schema_migrations").Scan(&count); err != nil || count != len(files) {
			t.Fatal("fixture does not have the full migration ledger", count, err)
		}
		for _, file := range files {
			content, err := migrations.Files.ReadFile(file.Name())
			if err != nil {
				t.Fatal(err)
			}
			var checksum string
			if err := b.QueryRow("SELECT checksum FROM schema_migrations WHERE version = $1", file.Name()).Scan(&checksum); err != nil || checksum != fmt.Sprintf("%x", sha256.Sum256(content)) {
				t.Fatal("fixture ledger does not match current migrations", file.Name(), err)
			}
		}
	})
	var exists bool
	query, name := "SELECT EXISTS (SELECT FROM pg_database WHERE datname=$1)", second
	if template == "" {
		query, name = "SELECT EXISTS (SELECT FROM pg_namespace WHERE nspname=$1)", secondSchema
	}
	if err := raw.QueryRow(query, name).Scan(&exists); err != nil || exists {
		t.Fatal("completed fixture still exists", err)
	}
}
