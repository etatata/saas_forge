package store

import (
	"context"
	"testing"
)

func TestStoreRequiresCanonicalAdminRepository(t *testing.T) {
	if err := New(nil).AppendAudit(context.Background(), AuditRecord{ActorUserID: "actor", Action: "config.update", ResourceType: "ai_provider"}); err == nil {
		t.Fatal("expected missing repository error")
	}
}
