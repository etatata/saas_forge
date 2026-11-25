package database

import (
	"context"
	"testing"
)

func TestCheckMigrationsPgxRequiresQuerier(t *testing.T) {
	if err := CheckMigrationsPgx(context.Background(), nil, nil); err == nil {
		t.Fatal("expected missing pgx readiness querier error")
	}
}
