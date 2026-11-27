package database

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"testing"
	"testing/fstest"
	"time"

	migrations "saasforge.local/backend/migrations-saasforge"
	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func testDatabase(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set; run scripts/test-database.sh for PostgreSQL checks")
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	var id [12]byte
	if _, err := rand.Read(id[:]); err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("test_%x", id)
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		if _, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Error(err)
		}
		admin.Close()
	})
	return db
}

// Missing tenant foreign keys would permit associating facts with an unknown workspace.
func TestMigrationCreatesTenantConstraints(t *testing.T) {
	db := testDatabase(t)
	if err := Migrate(context.Background(), db, migrations.Files); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name IN ('workspaces','workspace_members','credit_ledger')").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("foundation table count = %d, want 3", count)
	}
	_, err := db.Exec(`INSERT INTO users(id,email) VALUES ('00000000-0000-0000-0000-000000000010','owner@example.test');
	INSERT INTO workspaces(id,name,slug) VALUES ('00000000-0000-0000-0000-000000000001','A','a');
	INSERT INTO workspace_members(workspace_id,user_id,role) VALUES ('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000010','owner');`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO credit_ledger(id,workspace_id,amount,reason,idempotency_key) VALUES ('00000000-0000-0000-0000-000000000020','00000000-0000-0000-0000-000000000003',1,'test','tenant-fk-invalid')`)
	if err == nil {
		t.Fatal("cross-workspace project association was accepted")
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23503" {
		t.Fatalf("expected tenant foreign key violation, got %v", err)
	}
	_, err = db.Exec(`INSERT INTO credit_ledger(id,workspace_id,amount,reason,idempotency_key) VALUES ('00000000-0000-0000-0000-000000000020','00000000-0000-0000-0000-000000000001',1,'test','tenant-fk-valid')`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO credit_ledger(id,workspace_id,amount,reason,idempotency_key) VALUES ('00000000-0000-0000-0000-000000000021','00000000-0000-0000-0000-000000000001',2,'test','tenant-fk-valid')`)
	if err == nil {
		t.Fatal("duplicate ledger identity was accepted")
	}
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		t.Fatalf("expected duplicate identity violation, got %v", err)
	}
}

// Replaying a deployment must not apply migration effects twice; editing applied SQL is drift.
func TestMigrationReplayAndDrift(t *testing.T) {
	db := testDatabase(t)
	ctx := context.Background()
	files := fstest.MapFS{"0001_probe.sql": {Data: []byte("CREATE TABLE replay_probe(id integer);")}}
	for range 2 {
		if err := Migrate(ctx, db, files); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("applied migrations = %d, want 1", count)
	}
	changed := fstest.MapFS{}
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := fs.ReadFile(files, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		changed[e.Name()] = &fstest.MapFile{Data: append(b, []byte("\n-- modified")...)}
	}
	if err := Migrate(ctx, db, changed); err == nil {
		t.Fatal("modified applied migration was accepted")
	}
	if err := Migrate(ctx, db, fstest.MapFS{}); err == nil {
		t.Fatal("missing applied migration was accepted")
	}
}

// A failed file must roll back all effects and tracking records from that invocation.
func TestMigrationFailureRollsBack(t *testing.T) {
	db := testDatabase(t)
	files := fstest.MapFS{
		"0001_good.sql": {Data: []byte("CREATE TABLE should_rollback(id integer);")},
		"0002_bad.sql":  {Data: []byte("SELECT * FROM table_that_does_not_exist;")},
	}
	if err := Migrate(context.Background(), db, files); err == nil {
		t.Fatal("invalid migration succeeded")
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM information_schema.tables WHERE table_schema=current_schema() AND table_name IN ('should_rollback','schema_migrations')").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("failed migration left partial schema")
	}
	files["0002_bad.sql"] = &fstest.MapFile{Data: []byte("INSERT INTO should_rollback VALUES (1);")}
	if err := Migrate(context.Background(), db, files); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("repaired migration count = %d, want 2", count)
	}
}

// Removing the migration lock must expose duplicate effects or a concurrent DDL error.
func TestConcurrentFirstMigrationIsAppliedOnce(t *testing.T) {
	db := testDatabase(t)
	db.SetMaxOpenConns(2)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	files := fstest.MapFS{"0001_probe.sql": {Data: []byte("CREATE TABLE probe(id integer); SELECT pg_sleep(0.05); INSERT INTO probe VALUES (1);")}}
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		go func() { <-start; results <- Migrate(ctx, db, files) }()
	}
	close(start)
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM probe").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("migration side effects = %d, want 1", count)
	}
	if err := db.QueryRow("SELECT count(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("migration tracking rows = %d, want 1", count)
	}
}

// A callback error must not commit a partial domain update.
func TestTransactionRollback(t *testing.T) {
	db := testDatabase(t)
	if _, err := db.Exec("CREATE TABLE changes(id integer PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	want := errors.New("domain rejected")
	err := WithinTx(context.Background(), db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO changes VALUES (1)"); err != nil {
			return err
		}
		return want
	})
	if !errors.Is(err, want) {
		t.Fatalf("error=%v, want domain error", err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM changes").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("failed domain operation committed")
	}
	if err := WithinTx(context.Background(), db, func(tx *sql.Tx) error { _, err := tx.Exec("INSERT INTO changes VALUES (2)"); return err }); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT count(*) FROM changes").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatal("successful domain operation not committed")
	}
}
