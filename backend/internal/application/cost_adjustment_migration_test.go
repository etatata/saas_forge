package application

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/testutil"
	"dianying.local/backend/migrations"
	"github.com/jackc/pgx/v5/pgconn"
)

func beforeCostAdjustmentConsolidation(t *testing.T) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() >= "0114_" {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		out[entry.Name()] = &fstest.MapFile{Data: raw}
	}
	return out
}

// Only the historical-schema fixture writes the retired companion relation.
// The real store still writes the original receipt, head and action atomically.
type historicalCostAdjustmentStore struct {
	billing.CostStore
	tx *sql.Tx
}

func (s historicalCostAdjustmentStore) AppendCostReceipt(ctx context.Context, r billing.CostReceipt, expected int64) error {
	if err := s.CostStore.AppendCostReceipt(ctx, r, expected); err != nil {
		return err
	}
	if r.Kind == "adjustment" {
		_, err := s.tx.ExecContext(ctx, `INSERT INTO billing_cost_adjustments(workspace_id,event_id,receipt_id,previous_revision,previous_currency,previous_actual,reason_code) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, r.Event.Origin.WorkspaceID, r.Event.ID, r.ID, r.Revision-1, r.PreviousCurrency, r.PreviousActual, r.ReasonCode)
		return err
	}
	return nil
}

type costAdjustmentHistory struct {
	db       *sql.DB
	origin   billing.CostOrigin
	commands []billing.CostCommand
	proofs   map[string]billing.VerifiedCost
	receipts []billing.CostReceipt
}

func (f costAdjustmentHistory) record(command billing.CostCommand, historical bool) (billing.CostReceipt, error) {
	var out billing.CostReceipt
	err := database.WithinTx(context.Background(), f.db, func(tx *sql.Tx) error {
		var store billing.CostStore = billingstore.New(tx)
		if historical {
			store = historicalCostAdjustmentStore{CostStore: store, tx: tx}
		}
		var err error
		out, err = billing.RecordCostTx(context.Background(), store, command, func(_ context.Context, in billing.CostCommand) (billing.VerifiedCost, error) {
			return f.proofs[in.EvidenceID], nil
		})
		return err
	})
	return out, err
}

func costAdjustmentHistoryFixture(t *testing.T) costAdjustmentHistory {
	t.Helper()
	db := testutil.Database(t)
	if err := database.Migrate(context.Background(), db, beforeCostAdjustmentConsolidation(t)); err != nil {
		t.Fatal(err)
	}
	wid := kernel.NewID()
	if _, err := db.Exec(`INSERT INTO workspaces(id,name) VALUES($1,'cost adjustment migration')`, wid); err != nil {
		t.Fatal(err)
	}
	f := costAdjustmentHistory{db: db, origin: billing.CostOrigin{WorkspaceID: wid, SourceKind: "labor", SourceID: kernel.NewID(), Provider: "test:labor", AccountRef: "test:account", Region: "test:region", RequestKey: kernel.NewID(), Component: "review", OccurredAt: time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC)}, proofs: map[string]billing.VerifiedCost{}}
	for _, step := range []struct{ currency, state, amount, kind string }{
		{"CNY", "unknown", "", "observation"},
		{"CNY", "provider_reported", "3.4", "observation"},
		{"CNY", "provider_reported", "2.9", "adjustment"},
		{"CNY", "reconciled", "2.9", "observation"},
		{"USD", "reconciled", "0.4", "adjustment"},
	} {
		command := billing.CostCommand{WorkspaceID: wid, SourceKind: f.origin.SourceKind, SourceID: f.origin.SourceID, Component: f.origin.Component, ActionID: kernel.NewID(), EvidenceID: kernel.NewID(), ExpectedRevision: int64(len(f.commands)), Kind: step.kind}
		if step.kind == "adjustment" {
			command.ReasonCode = "invoice_correction"
		}
		proof := billing.VerifiedCost{Origin: f.origin, PolicyRef: "test:cost-v1", CostObservation: billing.CostObservation{Currency: step.currency, State: step.state, Unit: "review", PriceRef: "test:price", SourceRef: "test:invoice", EvidenceID: command.EvidenceID, OccurredAt: f.origin.OccurredAt}}
		if step.amount != "" {
			amount := step.amount
			proof.Actual = &amount
		}
		f.proofs[command.EvidenceID] = proof
		receipt, err := f.record(command, true)
		if err != nil {
			t.Fatal("create historical adjustment chain", err)
		}
		f.commands = append(f.commands, command)
		f.receipts = append(f.receipts, receipt)
	}
	return f
}

func costAdjustmentSnapshot(t *testing.T, db *sql.DB, includeRetired bool) map[string]string {
	t.Helper()
	tables := []string{"billing_cost_events", "billing_cost_revisions", "billing_cost_heads", "billing_cost_actions", "billing_cost_external_ids", "billing_cost_allocations", "billing_cost_allocation_shares", "billing_wallets", "billing_ledger"}
	if includeRetired {
		tables = append(tables, "billing_cost_adjustments", "schema_migrations")
	}
	out := map[string]string{}
	for _, table := range tables {
		var raw string
		projection := "to_jsonb(x)"
		if table == "billing_cost_revisions" {
			projection += "-'previous_revision'"
		}
		if err := db.QueryRow(`SELECT COALESCE(jsonb_agg(` + projection + ` ORDER BY to_jsonb(x)::text),'[]')::text FROM ` + table + ` x`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		out[table] = raw
	}
	return out
}

func TestCostAdjustmentConsolidationPreservesHistoryAndReplays(t *testing.T) {
	f := costAdjustmentHistoryFixture(t)
	before := costAdjustmentSnapshot(t, f.db, false)
	for n := 0; n < 2; n++ {
		if err := database.Migrate(context.Background(), f.db, migrations.Files); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(before, costAdjustmentSnapshot(t, f.db, false)) {
		t.Fatal("consolidation changed original cost receipts or financial history")
	}
	var retired sql.NullString
	if err := f.db.QueryRow(`SELECT to_regclass(current_schema()||'.billing_cost_adjustments')::text`).Scan(&retired); err != nil || retired.Valid {
		t.Fatal("duplicate adjustment relation remains after consolidation", retired, err)
	}
	for i, command := range f.commands {
		replayed, err := f.record(command, false)
		if err != nil || !reflect.DeepEqual(replayed, f.receipts[i]) {
			t.Fatal("historical action lost exact receipt", i, err)
		}
	}
	var sameCurrency, crossCurrency, observations int
	if err := f.db.QueryRow(`SELECT count(*) FILTER(WHERE revision=3 AND previous_revision=2 AND previous_currency='CNY' AND previous_actual=3.4 AND delta=-0.5),count(*) FILTER(WHERE revision=5 AND previous_revision=4 AND previous_currency='CNY' AND previous_actual=2.9 AND currency='USD' AND actual_amount=0.4 AND delta IS NULL),count(*) FILTER(WHERE kind='observation' AND previous_revision IS NULL) FROM billing_cost_revisions`).Scan(&sameCurrency, &crossCurrency, &observations); err != nil || sameCurrency != 1 || crossCurrency != 1 || observations != 3 {
		t.Fatal("exact previous costs or unknown history changed", sameCurrency, crossCurrency, observations, err)
	}
	command := f.commands[4]
	command.ActionID, command.EvidenceID, command.ExpectedRevision = kernel.NewID(), kernel.NewID(), 5
	proof := f.proofs[f.commands[4].EvidenceID]
	amount := "0.3"
	proof.EvidenceID, proof.Actual = command.EvidenceID, &amount
	f.proofs[command.EvidenceID] = proof
	added, err := f.record(command, false)
	if err != nil || added.Revision != 6 || added.Delta == nil || *added.Delta != "-0.1" {
		t.Fatal("new adjustment still needs retired companion or loses delta", err)
	}
}

func TestCostAdjustmentConsolidationRejectsInconsistentHistoryAtomically(t *testing.T) {
	for _, tc := range []struct{ name, corrupt string }{
		{"missing companion", `ALTER TABLE billing_cost_adjustments DISABLE TRIGGER cost_immutable; DELETE FROM billing_cost_adjustments WHERE previous_revision=2; ALTER TABLE billing_cost_adjustments ENABLE TRIGGER cost_immutable`},
		{"conflicting reason", `ALTER TABLE billing_cost_adjustments DISABLE TRIGGER cost_immutable; UPDATE billing_cost_adjustments SET reason_code='finance_correction' WHERE previous_revision=2; ALTER TABLE billing_cost_adjustments ENABLE TRIGGER cost_immutable`},
		{"wrong previous revision", `ALTER TABLE billing_cost_adjustments DISABLE TRIGGER cost_immutable; UPDATE billing_cost_adjustments SET previous_revision=3 WHERE previous_revision=4; ALTER TABLE billing_cost_adjustments ENABLE TRIGGER cost_immutable`},
		{"observation companion", `ALTER TABLE billing_cost_adjustments DISABLE TRIGGER billing_cost_adjustment_complete; INSERT INTO billing_cost_adjustments SELECT workspace_id,event_id,id,3,'CNY',2.9,'' FROM billing_cost_revisions WHERE revision=4; ALTER TABLE billing_cost_adjustments ENABLE TRIGGER billing_cost_adjustment_complete`},
		{"stale head", `ALTER TABLE billing_cost_heads DISABLE TRIGGER billing_cost_head_sequence; ALTER TABLE billing_cost_heads DISABLE TRIGGER billing_cost_head_complete; UPDATE billing_cost_heads h SET revision=4,receipt_id=r.id FROM billing_cost_revisions r WHERE r.workspace_id=h.workspace_id AND r.event_id=h.event_id AND r.revision=4; ALTER TABLE billing_cost_heads ENABLE TRIGGER billing_cost_head_sequence; ALTER TABLE billing_cost_heads ENABLE TRIGGER billing_cost_head_complete`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := costAdjustmentHistoryFixture(t)
			if _, err := f.db.Exec(tc.corrupt); err != nil {
				t.Fatal("test-only corruption fixture", err)
			}
			before := costAdjustmentSnapshot(t, f.db, true)
			err := database.Migrate(context.Background(), f.db, migrations.Files)
			if err == nil || !strings.Contains(err.Error(), "COST_ADJUSTMENT_CONSOLIDATION_REQUIRED") {
				t.Fatal("inconsistent history accepted or wrong failure", err)
			}
			if !reflect.DeepEqual(before, costAdjustmentSnapshot(t, f.db, true)) {
				t.Fatal("failed upgrade changed original facts or migration ledger")
			}
		})
	}
}

func TestCostAdjustmentConsolidationEnforcesPreviousFactWithoutCompanion(t *testing.T) {
	f := costAdjustmentHistoryFixture(t)
	if err := database.Migrate(context.Background(), f.db, migrations.Files); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, previousCurrency, previous, delta, wantCode string
	}{
		{"wrong previous amount", "USD", "0.5", "-0.2", "23503"},
		{"missing previous amount", "USD", "", "-0.2", "23514"},
		{"missing previous currency", "", "0.4", "", "23514"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := costAdjustmentSnapshot(t, f.db, false)
			err := database.WithinTx(context.Background(), f.db, func(tx *sql.Tx) error {
				// Isolate the replacement FK/CHECK from the existing semantic trigger.
				// This DDL rolls back with the intentionally rejected insertion.
				if _, err := tx.Exec(`ALTER TABLE billing_cost_revisions DISABLE TRIGGER billing_cost_revision_shape`); err != nil {
					return err
				}
				r := f.receipts[4]
				r.ID, r.EvidenceID, r.Revision = kernel.NewID(), kernel.NewID(), 6
				r.Currency, r.PreviousCurrency = "USD", tc.previousCurrency
				actual := "0.3"
				r.Actual, r.Delta = &actual, nil
				if tc.delta != "" {
					delta := tc.delta
					r.Delta = &delta
				}
				r.PreviousActual = nil
				if tc.previous != "" {
					previous := tc.previous
					r.PreviousActual = &previous
				}
				return billingstore.New(tx).AppendCostReceipt(context.Background(), r, 5)
			})
			var pg *pgconn.PgError
			if !errors.As(err, &pg) || pg.Code != tc.wantCode {
				t.Fatal("previous cost relation not enforced by database", err)
			}
			if !reflect.DeepEqual(before, costAdjustmentSnapshot(t, f.db, false)) {
				t.Fatal("rejected cost source changed facts")
			}
		})
	}
}
