package database

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestCheckMigrationsPgxRequiresQuerier(t *testing.T) {
	if err := CheckMigrationsPgx(context.Background(), nil, nil); err == nil {
		t.Fatal("expected missing pgx readiness querier error")
	}
}

func TestCheckCanonicalTablesPgxChecksEveryRequiredRepositoryTable(t *testing.T) {
	q := &readinessRows{values: []bool{true, true}}
	if err := CheckCanonicalTablesPgx(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	if len(q.queries) != len(canonicalReadinessTables) {
		t.Fatalf("checked %d tables, want %d", len(q.queries), len(canonicalReadinessTables))
	}
}

type readinessRows struct {
	values  []bool
	queries []string
}

func (r *readinessRows) QueryRow(_ context.Context, query string, _ ...any) pgx.Row {
	r.queries = append(r.queries, query)
	value := true
	if len(r.values) > 0 {
		value = r.values[0]
		r.values = r.values[1:]
	}
	return readinessRow{value: value}
}

type readinessRow struct{ value bool }

func (r readinessRow) Scan(dest ...any) error {
	if len(dest) != 1 {
		return errors.New("unexpected readiness scan")
	}
	target, ok := dest[0].(*bool)
	if !ok {
		return errors.New("unexpected readiness destination")
	}
	*target = r.value
	return nil
}
