package testutil

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"testing"
	"time"

	"saasforge.local/backend/internal/database"
	migrations "saasforge.local/backend/migrations-saasforge"
)

const clonedSchema = "test_000000000000000000000000"

var fixtureTemplateName = regexp.MustCompile(`^fixture_[0-9a-f]{24}$`)

// MigratedDatabase is for fixtures that only need the current complete schema.
// Tests of migration behavior start with Database and migrate explicitly.
func MigratedDatabase(t testing.TB) *sql.DB {
	t.Helper()
	template := os.Getenv("TEST_DATABASE_TEMPLATE")
	if template == "" {
		db := Database(t)
		finish := FixturePhase(t, "database.migrate")
		defer finish()
		if err := database.Migrate(context.Background(), db, migrations.Files); err != nil {
			t.Fatal(err)
		}
		return db
	}
	dsn, err := disposableFixtureTarget(os.Getenv("TEST_DATABASE_URL"), template)
	if err != nil {
		t.Fatal(err)
	}
	return cloneDatabase(t, dsn, template)
}

func disposableFixtureTarget(raw, template string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err == nil && u.User != nil {
		port, portErr := strconv.Atoi(u.Port())
		password, hasPassword := u.User.Password()
		if fixtureTemplateName.MatchString(template) && u.Scheme == "postgres" &&
			u.Hostname() == "127.0.0.1" && portErr == nil && port >= 1 && port <= 65535 &&
			u.User.Username() == "saasforge" && hasPassword && password == "local-test-only" &&
			u.Path == "/saasforge" && u.RawQuery == "sslmode=disable" && u.Fragment == "" {
			return u, nil
		}
	}
	return nil, fmt.Errorf("database clone requires the disposable script database and template")
}

func cloneDatabase(t testing.TB, source *url.URL, template string) *sql.DB {
	t.Helper()
	finish := FixturePhase(t, "database.clone")
	defer finish()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := sql.Open("pgx", source.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := admin.Close(); err != nil {
			t.Error(err)
		}
	})
	name := fixtureName(t)
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+name+" TEMPLATE "+template); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		finish := FixturePhase(t, "database.cleanup")
		defer finish()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(ctx, "DROP DATABASE "+name); err != nil {
			t.Error(err)
		}
	})

	dsn := *source
	dsn.Path = "/" + name
	query := dsn.Query()
	query.Set("search_path", clonedSchema)
	dsn.RawQuery = query.Encode()
	db, err := sql.Open("pgx", dsn.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	return db
}

// ReconnectURL targets the same logical database as the fixture. Callers that
// reopen the connection also carry the existing test schema search path.
func ReconnectURL(t testing.TB, db *sql.DB) string {
	t.Helper()
	var name string
	if err := db.QueryRow("SELECT current_database()").Scan(&name); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("invalid test database URL")
	}
	u.Path = "/" + name
	u.RawPath = ""
	return u.String()
}
