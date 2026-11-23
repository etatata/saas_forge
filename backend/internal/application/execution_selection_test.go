package application

import (
	"context"
	"database/sql"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
	"dianying.local/backend/internal/kernel"
	"errors"
	"testing"
)

func TestExecutionSelectionUsesExactPublishedSpecsAndRejectsDisabledRoute(t *testing.T) {
	f, in := attemptFixture(t)
	ctx := context.Background()
	s := in.Selection
	read := func() error {
		return f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
			got, e := catalogreadmodel.New(tx).ReadExecutionSelection(ctx, s.CapabilityVersionID, s.TierVersionID, s.Provider, s.AccountRef, s.Region)
			if e == nil && (got.Model != s.Model || got.RouteVersionID != s.RouteVersionID || got.TierVersionID != s.TierVersionID) {
				t.Fatal("selected current draft or another tier")
			}
			return e
		})
	}
	if e := read(); e != nil {
		t.Fatal(e)
	}
	if _, e := f.db.Exec(`UPDATE platform_routes SET status='disabled' WHERE id=$1`, s.RouteID); e != nil {
		t.Fatal(e)
	}
	if e := read(); !errors.Is(e, kernel.ErrNotFound) {
		t.Fatal("disabled route selected for a new paid call", e)
	}
}
