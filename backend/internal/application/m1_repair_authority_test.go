package application

import (
	"context"
	"database/sql"
	"maps"
	"reflect"
	"strings"
	"testing"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	creationstore "dianying.local/backend/internal/creation/store"
)

// Removing the transactional issuer must leave no usable native authority.
// The existing source fixture uses synthetic HTTP and a real isolated renderer.
func TestM1RepairStartFreezesNativeAuthorityWithoutSpending(t *testing.T) {
	f, cfg, admin, version, event := marketingRepairFixture(t)
	ctx := context.Background()
	var p ai.ExecutionBudgetPolicy
	var used ai.ExecutionBudgetUsage
	if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var e error
		p, e = aistore.New(tx).ReadExecutionBudgetPolicy(ctx, cfg.Budget.Reference)
		if e != nil {
			return e
		}
		_, used, e = aistore.New(tx).LockExecutionBudget(ctx, p)
		return e
	}); e != nil {
		t.Fatal(e)
	}
	plan := M1RepairNativePlan{Budget: p, Models: cfg.Models, ExpectedCalls: used.Calls, ExpectedMicros: used.Micros}
	before := marketingRepairFinancialSnapshot(t, f)
	execution, e := startAuthorizedNativeRepairFixture(t, f, admin, version, event, "native-authorized-repair", plan)
	if e != nil {
		t.Fatal(e)
	}
	var authority ai.RepairExecutionAuthority
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var found bool
		var e error
		authority, found, e = aistore.New(tx).FindRepairExecutionAuthority(ctx, f.wid, execution.Receipt.Request.ID)
		if e == nil && !found {
			t.Error("repair run has no native authority")
		}
		return e
	}); e != nil {
		t.Fatal(e)
	}
	if t.Failed() {
		return
	}
	if authority.TaskID != execution.Run.VideoTaskID || authority.RunID != execution.Run.ID || authority.RequestID != execution.Run.RequestID || authority.UnitID != execution.Run.UnitID || authority.Reference != p.Reference || authority.ProfileDigest == p.ProfileDigest || authority.SourceDigest != execution.Receipt.Request.Source.ScopeDigest || authority.CompilerRule != "shot-compiler-v1" || authority.ExpectedCalls != used.Calls || authority.ExpectedMicros != used.Micros || len(authority.Stages) != 2 {
		t.Fatal("native authority lost child, parent or source binding")
	}
	for n, want := range []struct {
		capability string
		micros     int64
	}{{"image.generate", 200000}, {"video.image_to_video", 3600000}} {
		stage := authority.Stages[n]
		if stage.Selection.CapabilityCode != want.capability || stage.MaxMicros != want.micros || stage.ConstraintSourceDigest == "" || stage.ConstraintsDigest != "" || stage.VerificationID == "" {
			t.Fatal("authority lacks bounded catalog source", stage)
		}
	}
	again, e := startAuthorizedNativeRepairFixture(t, f, admin, version, event, "native-authorized-repair", plan)
	if e != nil || !reflect.DeepEqual(execution, again) {
		t.Fatal("native start replay changed identity", e)
	}
	if !reflect.DeepEqual(before, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("authorization spent credits or native calls")
	}
	if _, e = f.db.Exec(`UPDATE platform_capabilities SET status='disabled' WHERE code='image.generate'`); e != nil {
		t.Fatal(e)
	}
	again, e = startAuthorizedNativeRepairFixture(t, f, admin, version, event, "native-authorized-repair", plan)
	if e != nil || !reflect.DeepEqual(execution, again) {
		t.Fatal("ordinary disable rewrote or lost frozen native replay", e)
	}
	if _, e = f.db.Exec(`UPDATE platform_capabilities SET status='active' WHERE code='image.generate'`); e != nil {
		t.Fatal(e)
	}
}

// Old exact-request authorities stay exact when the transactional issuer
// resumes their existing business key; a replay cannot convert proof modes.
func TestM1RepairNativeIssuerReplaysLegacyExactAuthority(t *testing.T) {
	f, cfg, admin, version, event := marketingRepairFixture(t)
	ctx := context.Background()
	execution, e := startNativeRepairFixture(t, f, admin, version, event, "legacy-native-authority")
	if e != nil {
		t.Fatal(e)
	}
	var plan M1RepairNativePlan
	var legacy ai.RepairExecutionAuthority
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := aistore.New(tx)
		p, e := store.ReadExecutionBudgetPolicy(ctx, cfg.Budget.Reference)
		if e != nil {
			return e
		}
		_, used, e := store.LockExecutionBudget(ctx, p)
		if e != nil {
			return e
		}
		plan = M1RepairNativePlan{Budget: p, Models: cfg.Models, ExpectedCalls: used.Calls, ExpectedMicros: used.Micros}
		legacy = ai.RepairExecutionAuthority{ID: execution.Receipt.Request.ID, WorkspaceID: f.wid, TaskID: execution.Run.VideoTaskID, RequestID: execution.Run.RequestID, RunID: execution.Run.ID, UnitID: execution.Run.UnitID, Reference: p.Reference, ProfileDigest: m1ExecutionProfile(f.wid, execution.Run.VideoTaskID, cfg.Models), SourceDigest: execution.Receipt.Request.Source.ScopeDigest, CompilerRule: "shot-compiler-v1", ExpectedCalls: used.Calls, ExpectedMicros: used.Micros}
		outputs, e := creationstore.New(tx, creationstore.References{}).ListTaskStageOutputs(ctx, f.wid, version.TaskID)
		if e != nil {
			return e
		}
		for n, kind := range []string{"keyframe", "video"} {
			for _, pub := range outputs {
				if pub.Output.Kind != kind {
					continue
				}
				a, found, e := store.FindAttempt(ctx, f.wid, pub.Output.JobID, 1)
				if e != nil {
					return e
				}
				if !found {
					t.Fatal("legacy original attempt absent")
				}
				legacy.Stages = append(legacy.Stages, ai.RepairExecutionStage{Selection: a.Selection, VerificationID: a.Metadata.ExecutionVerificationID, ConstraintsDigest: a.Metadata.ExecutionConstraintsDigest, MaxMicros: []int64{200000, 3600000}[n]})
			}
		}
		// Synthetic compatibility setup only; the production issuer below must
		// run its registered source verifier on this persisted old authority.
		return ai.AuthorizeRepairExecutionTx(ctx, store, p, legacy, func(context.Context, ai.RepairExecutionAuthority) error { return nil })
	}); e != nil {
		t.Fatal(e)
	}
	again, e := startAuthorizedNativeRepairFixture(t, f, admin, version, event, "legacy-native-authority", plan)
	if e != nil || !reflect.DeepEqual(execution, again) {
		t.Fatal("legacy exact authority cannot resume", e)
	}
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		saved, found, e := aistore.New(tx).FindRepairExecutionAuthority(ctx, f.wid, legacy.ID)
		if e == nil && (!found || !reflect.DeepEqual(saved, legacy)) {
			t.Error("legacy proof changed")
		}
		return e
	}); e != nil {
		t.Fatal(e)
	}
}

// If native authorization fails, no responsibility allowance, child lineage or
// runnable work may survive. Each rejected plan starts from the same source.
func TestM1RepairNativeAuthorizationRollsBackAllResponsibility(t *testing.T) {
	f, cfg, admin, version, event := marketingRepairFixture(t)
	ctx := context.Background()
	var p ai.ExecutionBudgetPolicy
	var used ai.ExecutionBudgetUsage
	if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var e error
		p, e = aistore.New(tx).ReadExecutionBudgetPolicy(ctx, cfg.Budget.Reference)
		if e != nil {
			return e
		}
		_, used, e = aistore.New(tx).LockExecutionBudget(ctx, p)
		return e
	}); e != nil {
		t.Fatal(e)
	}
	before := marketingRepairFinancialSnapshot(t, f)
	assertUnchanged := func(t *testing.T) {
		t.Helper()
		if !reflect.DeepEqual(before, marketingRepairFinancialSnapshot(t, f)) {
			t.Fatal("rejected native plan changed financial facts")
		}
		var requests, children, runs, authorities int
		e := f.db.QueryRow(`SELECT (SELECT count(*) FROM ops_platform_repair_requests), (SELECT count(*) FROM creation_task_repair_origins), (SELECT count(*) FROM workflow_runs WHERE funding_kind='platform_repair'), (SELECT count(*) FROM ai_repair_execution_authorities)`).Scan(&requests, &children, &runs, &authorities)
		if e != nil || requests != 0 || children != 0 || runs != 0 || authorities != 0 {
			t.Fatal("partial repair authorization survived", requests, children, runs, authorities, e)
		}
	}
	for _, tc := range []struct {
		name   string
		change func(*M1RepairNativePlan)
	}{
		{"stale calls", func(p *M1RepairNativePlan) { p.ExpectedCalls++ }},
		{"stale money", func(p *M1RepairNativePlan) { p.ExpectedMicros++ }},
		{"different parent profile", func(p *M1RepairNativePlan) { p.Budget.ProfileDigest = strings.Repeat("a", 64) }},
		{"different parent account", func(p *M1RepairNativePlan) { p.Budget.AccountRef = "another-account" }},
		{"changed money ceiling", func(p *M1RepairNativePlan) { p.Budget.LimitMicros-- }},
		{"wrong model", func(p *M1RepairNativePlan) {
			b := p.Models["image.generate"]
			b.Model = "unapproved"
			p.Models["image.generate"] = b
		}},
		{"wrong spec", func(p *M1RepairNativePlan) {
			b := p.Models["image.generate"]
			b.SpecDigest = strings.Repeat("a", 64)
			p.Models["image.generate"] = b
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := M1RepairNativePlan{Budget: p, Models: maps.Clone(cfg.Models), ExpectedCalls: used.Calls, ExpectedMicros: used.Micros}
			tc.change(&plan)
			if _, e := startAuthorizedNativeRepairFixture(t, f, admin, version, event, "rejected-native-repair", plan); e == nil {
				t.Fatal("invalid native plan authorized")
			}
			assertUnchanged(t)
		})
	}
	plan := M1RepairNativePlan{Budget: p, Models: cfg.Models, ExpectedCalls: used.Calls, ExpectedMicros: used.Micros}
	t.Run("disabled new execution", func(t *testing.T) {
		if _, e := f.db.Exec(`UPDATE platform_capabilities SET status='disabled' WHERE code='image.generate'`); e != nil {
			t.Fatal(e)
		}
		if _, e := startAuthorizedNativeRepairFixture(t, f, admin, version, event, "disabled-native-repair", plan); e == nil {
			t.Fatal("disabled capability granted new repair authority")
		}
		assertUnchanged(t)
		if _, e := f.db.Exec(`UPDATE platform_capabilities SET status='active' WHERE code='image.generate'`); e != nil {
			t.Fatal(e)
		}
	})
	t.Run("native insert fault", func(t *testing.T) {
		if _, e := f.db.Exec(`CREATE FUNCTION repair_native_fault() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic repair native fault'; END $$; CREATE TRIGGER repair_native_fault BEFORE INSERT ON ai_repair_execution_authorities FOR EACH ROW EXECUTE FUNCTION repair_native_fault()`); e != nil {
			t.Fatal(e)
		}
		if _, e := startAuthorizedNativeRepairFixture(t, f, admin, version, event, "fault-native-repair", plan); e == nil {
			t.Fatal("native persistence failure accepted")
		}
		assertUnchanged(t)
		if _, e := f.db.Exec(`DROP TRIGGER repair_native_fault ON ai_repair_execution_authorities`); e != nil {
			t.Fatal(e)
		}
	})
	if _, e := startAuthorizedNativeRepairFixture(t, f, admin, version, event, "after-native-rejections", plan); e != nil {
		t.Fatal("rollback consumed original repair allowance", e)
	}
}
