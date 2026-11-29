package saasforgemigrations

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBaselineContainsCoreAndRiverMigrations(t *testing.T) {
	entries, err := Files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 8 {
		t.Fatalf("migration count = %d, want at least 8", len(entries))
	}
	contents := make([]string, 0, len(entries))
	for _, entry := range entries {
		data, err := Files.ReadFile(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		contents = append(contents, string(data))
	}
	joined := strings.Join(contents, "\n")
	for _, table := range []string{"users", "workspaces", "credit_ledger", "ai_runs", "notification_outbox", "river_job"} {
		if !strings.Contains(joined, table) {
			t.Fatalf("migration baseline does not mention %s", table)
		}
	}
}

func TestCanonicalSchemaMirrorMatchesRuntimeMigrations(t *testing.T) {
	entries, err := Files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		runtimeMigration, err := Files.ReadFile(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		schemaPath := filepath.Join("..", "db", "schema", entry.Name())
		schemaMigration, err := os.ReadFile(schemaPath)
		if err != nil {
			t.Fatalf("read canonical schema mirror %s: %v", schemaPath, err)
		}
		if string(runtimeMigration) != string(schemaMigration) {
			t.Fatalf("canonical schema mirror differs from runtime migration %s", entry.Name())
		}
	}
}

func TestCanonicalSchemaDoesNotContainUnembeddedMigrations(t *testing.T) {
	runtimeEntries, err := Files.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	runtimeNames := make(map[string]struct{}, len(runtimeEntries))
	for _, entry := range runtimeEntries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			runtimeNames[entry.Name()] = struct{}{}
		}
	}
	schemaEntries, err := os.ReadDir(filepath.Join("..", "db", "schema"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range schemaEntries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		if _, ok := runtimeNames[entry.Name()]; !ok {
			t.Fatalf("canonical schema migration %s is not embedded in runtime migrations", entry.Name())
		}
	}
}

func TestSqlcUsesCanonicalPgxGeneration(t *testing.T) {
	config, err := os.ReadFile(filepath.Join("..", "sqlc.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(config)
	for _, required := range []string{
		`schema: "db/schema"`,
		`queries: "db/query"`,
		`package: "dbgen"`,
		`out: "internal/dbgen"`,
		`sql_package: "pgx/v5"`,
	} {
		if !strings.Contains(text, required) {
			t.Fatalf("sqlc configuration is missing %s", required)
		}
	}
}
