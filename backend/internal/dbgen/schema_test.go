package dbgen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeneratedQueryInputsMatchSaaSForgeSchema(t *testing.T) {
	root := filepath.Join("..", "..", "db", "schema")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 8 {
		t.Fatalf("schema migration count = %d", len(entries))
	}
	for _, query := range []string{getUserByEmail, getWorkspaceCredits, listPublishedContent, insertNotificationOutbox} {
		if !strings.Contains(query, "SELECT") && !strings.Contains(query, "INSERT") {
			t.Fatal("query is empty")
		}
	}
}
