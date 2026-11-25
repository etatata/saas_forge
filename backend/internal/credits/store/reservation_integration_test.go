//go:build integration

package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"saasforge.local/backend/internal/credits"
	"saasforge.local/backend/internal/database"
	migrations "saasforge.local/backend/migrations-saasforge"
)

func TestConcurrentReservationsSerializeOnCreditAccount(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	testDSN, cleanupDatabase := isolatedDatabase(t, dsn)
	defer cleanupDatabase()
	sqlDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err := database.Migrate(ctx, sqlDB, migrations.Files); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, testDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}

	var workspaceID string
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces (name, slug) VALUES ('credits integration', 'credits-integration-' || gen_random_uuid()::text) RETURNING id::text`).Scan(&workspaceID); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DELETE FROM workspaces WHERE id = $1::uuid`, workspaceID)
	if _, err := pool.Exec(ctx, `INSERT INTO credit_accounts (workspace_id, balance) VALUES ($1::uuid, 5)`, workspaceID); err != nil {
		t.Fatal(err)
	}

	results := make(chan error, 2)
	start := make(chan struct{})
	var group sync.WaitGroup
	for index := 0; index < 2; index++ {
		group.Add(1)
		go func(index int) {
			defer group.Done()
			<-start
			tx, beginErr := pool.Begin(ctx)
			if beginErr != nil {
				results <- beginErr
				return
			}
			_, reserveErr := New(pool).Reserve(ctx, tx, workspaceID, 5, "integration-reservation-"+string(rune('a'+index)), []byte(`{"source":"integration"}`))
			if reserveErr != nil {
				_ = tx.Rollback(ctx)
				results <- reserveErr
				return
			}
			results <- tx.Commit(ctx)
		}(index)
	}
	close(start)
	group.Wait()
	close(results)

	successes := 0
	insufficient := 0
	for result := range results {
		switch {
		case result == nil:
			successes++
		case result == credits.ErrInsufficient:
			insufficient++
		default:
			t.Fatalf("unexpected reservation result: %v", result)
		}
	}
	if successes != 1 || insufficient != 1 {
		t.Fatalf("successes=%d insufficient=%d", successes, insufficient)
	}
	var balance, ledgerRows, reservations int64
	if err := pool.QueryRow(ctx, `SELECT balance FROM credit_accounts WHERE workspace_id = $1::uuid`, workspaceID).Scan(&balance); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM credit_ledger WHERE workspace_id = $1::uuid`, workspaceID).Scan(&ledgerRows); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM credit_reservations WHERE workspace_id = $1::uuid`, workspaceID).Scan(&reservations); err != nil {
		t.Fatal(err)
	}
	if balance != 0 || ledgerRows != 1 || reservations != 1 {
		t.Fatalf("balance=%d ledger=%d reservations=%d", balance, ledgerRows, reservations)
	}
}

func TestReservationRollbackRestoresBalanceAndLedger(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	testDSN, cleanupDatabase := isolatedDatabase(t, dsn)
	defer cleanupDatabase()
	sqlDB, err := sql.Open("pgx", testDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if err := database.Migrate(ctx, sqlDB, migrations.Files); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, testDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var workspaceID string
	if err := pool.QueryRow(ctx, `INSERT INTO workspaces (name, slug) VALUES ('credits rollback', 'credits-rollback-' || gen_random_uuid()::text) RETURNING id::text`).Scan(&workspaceID); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(context.Background(), `DELETE FROM workspaces WHERE id = $1::uuid`, workspaceID)
	if _, err := pool.Exec(ctx, `INSERT INTO credit_accounts (workspace_id, balance) VALUES ($1::uuid, 5)`, workspaceID); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(pool).Reserve(ctx, tx, workspaceID, 5, "rollback-reservation", []byte(`{"source":"rollback"}`)); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var balance, ledgerRows, reservations int64
	if err := pool.QueryRow(ctx, `SELECT balance FROM credit_accounts WHERE workspace_id = $1::uuid`, workspaceID).Scan(&balance); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM credit_ledger WHERE workspace_id = $1::uuid`, workspaceID).Scan(&ledgerRows); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM credit_reservations WHERE workspace_id = $1::uuid`, workspaceID).Scan(&reservations); err != nil {
		t.Fatal(err)
	}
	if balance != 5 || ledgerRows != 0 || reservations != 0 {
		t.Fatalf("balance=%d ledger=%d reservations=%d", balance, ledgerRows, reservations)
	}
}

func isolatedDatabase(t *testing.T, dsn string) (string, func()) {
	t.Helper()
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	name := "credits_integration_" + strings.TrimPrefix(fmt.Sprintf("%x", time.Now().UnixNano()), "-")
	adminURL := *parsed
	adminURL.Path = "/postgres"
	admin, err := sql.Open("pgx", adminURL.String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(`CREATE DATABASE "` + name + `"`); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	testURL := *parsed
	testURL.Path = "/" + name
	return testURL.String(), func() {
		_ = admin.Close()
		admin, err := sql.Open("pgx", adminURL.String())
		if err == nil {
			_, _ = admin.Exec(`DROP DATABASE IF EXISTS "` + name + `" WITH (FORCE)`)
			_ = admin.Close()
		}
	}
}
