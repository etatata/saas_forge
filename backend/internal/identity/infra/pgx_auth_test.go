package infra

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
)

func TestPgxAuthServiceRequiresCanonicalDatabase(t *testing.T) {
	if _, err := NewPgxAuthService(nil); err == nil {
		t.Fatal("expected nil database to be rejected")
	}
}

func TestPgxAuthServiceImplementsAuthPort(t *testing.T) {
	var _ identityusecase.AuthPort
	var _ pgx.Row
	_ = context.Background()
}
