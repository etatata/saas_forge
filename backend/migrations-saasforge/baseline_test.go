package saasforgemigrations

import (
	"strings"
	"testing"
)

func TestBaselineContainsCoreAndRiverMigrations(t *testing.T) {
	entries, err := Files.ReadDir(".")
	if err != nil { t.Fatal(err) }
	if len(entries) < 8 { t.Fatalf("migration count = %d, want at least 8", len(entries)) }
	contents := make([]string, 0, len(entries))
	for _, entry := range entries {
		data, err := Files.ReadFile(entry.Name())
		if err != nil { t.Fatal(err) }
		contents = append(contents, string(data))
	}
	joined := strings.Join(contents, "\n")
	for _, table := range []string{"users", "workspaces", "credit_ledger", "ai_runs", "notification_outbox", "river_job"} {
		if !strings.Contains(joined, table) { t.Fatalf("migration baseline does not mention %s", table) }
	}
}
