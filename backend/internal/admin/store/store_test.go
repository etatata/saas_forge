package store

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	adminusecase "saasforge.local/backend/internal/admin/usecase"
)

func TestStoreRequiresCanonicalAdminRepository(t *testing.T) {
	if err := New(nil).AppendAudit(context.Background(), AuditRecord{ActorUserID: "actor", Action: "config.update", ResourceType: "ai_provider"}); err == nil {
		t.Fatal("expected missing repository error")
	}
}

func TestStoreRecordsIdempotentAdminOperation(t *testing.T) {
	queryer := &fakeQueryer{}
	if err := New(queryer).RecordOperation(context.Background(), adminusecase.OperationRecord{ActorUserID: "actor", Action: "provider.activate", ResourceType: "ai_provider", ResourceID: "replicate", IdempotencyKey: "op-1"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(queryer.query, "admin_operations") || !strings.Contains(queryer.query, "ON CONFLICT") {
		t.Fatalf("unexpected operation query: %s", queryer.query)
	}
}

type fakeQueryer struct{ query string }

func (f *fakeQueryer) Exec(_ context.Context, query string, _ ...any) (pgconn.CommandTag, error) {
	f.query = query
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}
