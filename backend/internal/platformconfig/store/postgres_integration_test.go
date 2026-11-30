//go:build integration

package platformstore

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand"
	"net/url"
	"os"
	"saasforge.local/backend/internal/platformconfig"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"saasforge.local/backend/internal/database"
	migrations "saasforge.local/backend/migrations-saasforge"
)

func TestPostgresManagerPersistsAndPublishesConfiguration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	testDSN, cleanup := isolatedPlatformConfigDatabase(t, dsn)
	defer cleanup()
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
	manager := NewPostgresManager(pool, platformconfig.NewRegistry())
	payload := map[string]any{"provider": "resend", "from": "noreply@example.test", "api_key": "secret"}
	draft, err := manager.SaveDraft(ctx, "mail", payload, "", "initial", "draft-1")
	if err != nil {
		t.Fatal(err)
	}
	if draft.State != "draft" || draft.Revision != 1 || draft.Payload["api_key"] != platformconfig.RedactedSecret {
		t.Fatalf("unexpected draft: %#v", draft)
	}
	published, err := manager.Publish(ctx, "mail", draft.Revision, 0, "", "publish", "publish-1")
	if err != nil {
		t.Fatal(err)
	}
	repeated, err := manager.Publish(ctx, "mail", draft.Revision, 0, "", "publish", "publish-1")
	if err != nil || repeated.Revision != published.Revision {
		t.Fatalf("idempotent publish = %#v, err=%v", repeated, err)
	}
	if _, err := manager.Publish(ctx, "mail", draft.Revision, 99, "", "stale", "publish-2"); err == nil {
		t.Fatal("stale publish should fail")
	}
	current, ok, err := manager.Current(ctx, "mail")
	if err != nil || !ok || current.Revision != published.Revision {
		t.Fatalf("current = %#v, ok=%v, err=%v", current, ok, err)
	}
	history, err := manager.History(ctx, "mail")
	if err != nil || len(history) != 1 {
		t.Fatalf("history = %#v, err=%v", history, err)
	}
}

func isolatedPlatformConfigDatabase(t *testing.T, dsn string) (string, func()) {
	t.Helper()
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("test_platform_config_%d", rand.Int63())
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	parsed, err := url.Parse(dsn)
	if err != nil {
		admin.Close()
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	return parsed.String(), func() {
		admin.Exec("DROP SCHEMA " + schema + " CASCADE")
		admin.Close()
	}
}
