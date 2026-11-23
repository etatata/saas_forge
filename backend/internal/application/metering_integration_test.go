package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"io/fs"
	"testing"
	"testing/fstest"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/migrations"
)

type m1MeteringFixture struct {
	VideoUnit          string
	LegacyQuantity     bool
	VideoSpec          json.RawMessage
	ScriptTierSpec     json.RawMessage
	SampleScopeFixture bool
}

// Legacy data is created on the real pre-0110 schema, then upgraded through
// the normal migration runner before its first repair. No old fact is rewritten.
func meteringMigrationSources(t *testing.T, legacy bool) []fs.FS {
	t.Helper()
	if !legacy {
		return nil
	}
	source := fstest.MapFS{}
	files, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.Name() >= "0110" {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, file.Name())
		if err != nil {
			t.Fatal(err)
		}
		source[file.Name()] = &fstest.MapFile{Data: raw, Mode: 0444}
	}
	return []fs.FS{source}
}

func upgradeMeteringSchema(t *testing.T, f admissionFixture) {
	t.Helper()
	// Remove the test-only capture columns before replaying the actual migration
	// history. Original evidence, billing records and their identities stay put.
	if _, err := f.db.Exec(`ALTER TABLE ai_attempt_evidence
		DROP COLUMN recorded_at, DROP COLUMN transport_call_id, DROP COLUMN transport_started_at,
		DROP COLUMN transport_finished_at, DROP COLUMN provider_wait_state;
		ALTER TABLE ai_submission_observations DROP COLUMN recorded_at`); err != nil {
		t.Fatal("remove provider timing fixture columns", err)
	}
	if err := database.Migrate(context.Background(), f.db, migrations.Files); err != nil {
		t.Fatal("upgrade original metering schema", err)
	}
}

func prepareLegacyMeteringEvidence(t *testing.T, db *sql.DB) {
	t.Helper()
	// Run the current synthetic worker against the original billing schema.
	// This additive fixture DDL is removed before the normal migration replay.
	source, err := fs.ReadFile(migrations.Files, "0147_ai_provider_timing_evidence.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(source)); err != nil {
		t.Fatal("prepare provider timing fixture columns", err)
	}
}

// Exercise published quote, execution, settlement and actual repair handlers.
// Provider responses are synthetic; PostgreSQL and decoder/compositor are real.
func TestM1CountMeteringQuoteExecutionSettlementAndRepair(t *testing.T) {
	for _, unit := range []string{"shot", "request"} {
		t.Run(unit, func(t *testing.T) { testRepairHandlersWithMetering(t, nil, m1MeteringFixture{VideoUnit: unit}) })
	}
}

func TestM1HistoricalCountSettlementRepairKeepsOriginalQuantity(t *testing.T) {
	testRepairHandlersWithMetering(t, nil, m1MeteringFixture{VideoUnit: "shot", LegacyQuantity: true})
}

// Record a valid pre-consolidation fact once, through the billing transaction
// API. The old reconciler charged actual seconds even for the frozen shot unit.
// No persisted quote, completion, authorization or cost is later rewritten.
func recordHistoricalVideoQuantity(t *testing.T, f admissionFixture, cfg M1GenerationConfig) {
	t.Helper()
	g, e := newM1Generator(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	e = g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
		if _, e := g.taskPolicy(ctx, tx); e != nil {
			return e
		}
		creates := creationstore.New(tx, creationstore.References{})
		outputs, e := creates.ListTaskStageOutputs(ctx, f.wid, cfg.TaskID)
		if e != nil {
			return e
		}
		store := billingstore.New(tx)
		budget, found, e := store.ReadMarketingBudget(ctx, f.wid, cfg.TaskID, false)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrNotFound
		}
		line, e := m1StageLine(budget.Lines, "video.image_to_video")
		if e != nil {
			return e
		}
		if line.Unit != "shot" || line.MaxQuantity != "6" {
			return kernel.ErrConflict
		}
		quote, e := store.GenerationQuoteID(ctx, f.wid, budget.BaseUnitID)
		if e != nil {
			return e
		}
		for _, pub := range outputs {
			out := pub.Output
			if out.Kind != "video" {
				continue
			}
			usage, e := m1OutputUsage(ctx, tx, out)
			if e != nil {
				return e
			}
			if usage.VideoSeconds != 6 || usage.VideoCount != 1 {
				return kernel.ErrConflict
			}
			_, e = billing.New(nil, f.now).ApplySettlementTx(ctx, store, f.wid, quote, line.Key, pub.ResultID, pub.ResultID, func(ctx context.Context, wid, unit, key, proof string) (billing.SettlementFact, error) {
				if wid != out.WorkspaceID || unit != budget.BaseUnitID || key != line.Key || proof != pub.ResultID {
					return billing.SettlementFact{}, kernel.ErrConflict
				}
				id, found, e := creates.FindStagePublication(ctx, wid, out.JobID)
				if e != nil {
					return billing.SettlementFact{}, e
				}
				if !found || id != proof {
					return billing.SettlementFact{}, kernel.ErrConflict
				}
				if e = g.requireControlCharge(ctx, tx, out); e != nil {
					return billing.SettlementFact{}, e
				}
				return billing.SettlementFact{Kind: "complete", Reason: "initial", LogicalUnitID: out.ID, OutputID: out.ID, OutputDigest: out.Digest, Quantity: "6", PolicyVersion: billing.M1SettlementPolicy, ProofID: proof, RepairScopeID: budget.ID}, nil
			})
			if e != nil {
				return e
			}
			return creates.ConsumeStageOutput(ctx, out, pub.ResultID)
		}
		return kernel.ErrNotFound
	})
	if e != nil {
		t.Fatal("historical completion fixture", e)
	}
}

func assertM1VideoMetering(t *testing.T, f admissionFixture, task string, m m1MeteringFixture) string {
	t.Helper()
	want := "1"
	if m.VideoUnit == "second" || m.LegacyQuantity {
		want = "6"
	}
	var document, quantity, unit, maximum string
	if e := f.transactions.WithinTx(context.Background(), func(tx *sql.Tx) error {
		budget, found, e := billingstore.New(tx).ReadMarketingBudget(context.Background(), f.wid, task, false)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrNotFound
		}
		line, e := m1StageLine(budget.Lines, "video.image_to_video")
		if e != nil {
			return e
		}
		unit, maximum = line.Unit, line.MaxQuantity
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if e := f.db.QueryRow(`SELECT a.document::text,a.document->'Fact'->>'Quantity' FROM billing_settlement_actions a JOIN creation_stage_outputs o ON o.workspace_id=a.workspace_id AND o.id::text=a.document->'Fact'->>'OutputID' WHERE o.task_id=$1 AND o.kind='video' AND a.kind='complete'`, task).Scan(&document, &quantity); e != nil {
		t.Fatal(e)
	}
	if quantity != want || unit != m.VideoUnit || maximum != want {
		t.Fatalf("quote/settlement meter: unit=%s maximum=%s quantity=%s want=%s", unit, maximum, quantity, want)
	}
	var amount, costQuantity, costUnit, state string
	if e := f.db.QueryRow(`SELECT r.estimated_amount::text,r.quantity::text,r.unit,r.state FROM billing_cost_events e JOIN billing_cost_revisions r ON r.workspace_id=e.workspace_id AND r.event_id=e.id JOIN creation_stage_outputs o ON o.workspace_id=e.workspace_id AND o.attempt_id=e.source_id WHERE o.task_id=$1 AND o.kind='video' AND r.revision=2`, task).Scan(&amount, &costQuantity, &costUnit, &state); e != nil {
		t.Fatal(e)
	}
	if amount != "3.600000000000000000" || costQuantity != "6.000000000000000000" || costUnit != "second" || state != "unknown" {
		t.Fatal("native cost was coupled to Credits meter", amount, costQuantity, costUnit, state)
	}
	return document
}

func assertM1RepairMetering(t *testing.T, f admissionFixture, sourceTask, repair string, m m1MeteringFixture, original string) {
	t.Helper()
	if current := assertM1VideoMetering(t, f, sourceTask, m); current != original {
		t.Fatal("original completion fact was rewritten")
	}
	want := "1"
	if m.VideoUnit == "second" || m.LegacyQuantity {
		want = "6"
	}
	var quantity, metered string
	if e := f.db.QueryRow(`SELECT a.document->'Fact'->>'Quantity',a.document->>'MeteredQuantity' FROM billing_settlement_actions a JOIN billing_platform_repair_stages s ON s.workspace_id=a.workspace_id AND s.id::text=a.document->'Fact'->>'AuthorizationID' WHERE s.request_id=$1 AND s.capability_code='video.image_to_video' AND a.kind='complete'`, repair).Scan(&quantity, &metered); e != nil || quantity != want || metered != "0" {
		t.Fatal("repair did not inherit exact source quantity at zero extra Credits", quantity, metered, e)
	}
}
