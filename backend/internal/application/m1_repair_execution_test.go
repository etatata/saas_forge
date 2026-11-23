package application

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// These are counter/provenance integration fixtures. Native responses used to
// establish the source are synthetic; new attempts perform no provider I/O.
func repairExecutionDatabaseFixture(t *testing.T) (admissionFixture, ai.ExecutionBudgetPolicy, ai.ExecutionControlPolicy, ai.RepairExecutionAuthority, []ai.Attempt) {
	t.Helper()
	f, cfg, admin, version, event := marketingRepairFixture(t, func(c *M1GenerationConfig) { c.Budget.MaxCalls = 6 })
	return repairExecutionForSource(t, f, cfg, admin, version, event, "repair-native-budget", false)
}

func repairExecutionForSource(t *testing.T, f admissionFixture, cfg M1GenerationConfig, admin identity.Session, version media.WorkVersion, event media.AssessmentEvent, business string, sourceProof bool, prepareVideo ...bool) (admissionFixture, ai.ExecutionBudgetPolicy, ai.ExecutionControlPolicy, ai.RepairExecutionAuthority, []ai.Attempt) {
	t.Helper()
	ctx := context.Background()
	execution, e := startNativeRepairFixture(t, f, admin, version, event, business)
	if e != nil {
		t.Fatal(e)
	}
	var command workflow.PlatformRepairCommand
	var outputs []creationstore.PublishedStageOutput
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var found bool
		var e error
		command, found, e = workflowstore.New(tx).FindPlatformRepairRun(ctx, f.wid, execution.Receipt.Request.ID)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrConflict
		}
		outputs, e = creationstore.New(tx, creationstore.References{}).ListTaskStageOutputs(ctx, f.wid, version.TaskID)
		return e
	}); e != nil {
		t.Fatal(e)
	}
	backend, e := NewTaskScopedWorkflowExecutionBackend(f.transactions, f.creation, f.wid, execution.Run.VideoTaskID, f.now)
	if e != nil {
		t.Fatal(e)
	}
	root, found, e := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, time.Minute)
	if e != nil || !found {
		t.Fatal(e)
	}
	// Both nodes are local synthetic preparation identities. No native handler,
	// result publication or generated media is claimed by this budget fixture.
	plan := workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "frame_0", Kind: "keyframe", InputDigest: m1Digest([]string{command.Digest, "frame"}), SpecDigest: strings.Repeat("a", 64)}, {Key: "video_0", Kind: "video", InputDigest: m1Digest([]string{command.Digest, "video"}), SpecDigest: strings.Repeat("b", 64), Parents: []string{"frame_0"}}}}
	var graph workflow.DAG
	if e = backend.Complete(ctx, root, kernel.NewID(), WorkflowStageResult{Status: "succeeded", Publish: func(ctx context.Context, tx *sql.Tx, r workflow.JobResult) error {
		var e error
		graph, e = workflow.InstallDAGTx(ctx, workflowstore.New(tx), r, plan)
		return e
	}}); e != nil {
		t.Fatal(e)
	}
	p := cfg.Budget
	if e = f.db.QueryRow(`SELECT profile_digest FROM ai_execution_budgets WHERE reference=$1`, p.Reference).Scan(&p.ProfileDigest); e != nil {
		t.Fatal(e)
	}
	authority := ai.RepairExecutionAuthority{ID: execution.Receipt.Request.ID, WorkspaceID: f.wid, TaskID: execution.Run.VideoTaskID, RequestID: execution.Run.RequestID, RunID: execution.Run.ID, UnitID: execution.Run.UnitID, Reference: p.Reference, ProfileDigest: m1Digest([]string{"synthetic-repair-profile", execution.Run.VideoTaskID}), SourceDigest: execution.Receipt.Request.Source.ScopeDigest, CompilerRule: command.CompilerRule}
	attempts := []ai.Attempt{}
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := aistore.New(tx)
		_, used, e := store.LockExecutionBudget(ctx, p)
		if e != nil {
			return e
		}
		authority.ExpectedCalls = used.Calls
		authority.ExpectedMicros = used.Micros
		for n, kind := range []string{"keyframe", "video"} {
			var original ai.Attempt
			for _, pub := range outputs {
				if pub.Output.Kind != kind {
					continue
				}
				var found bool
				original, found, e = store.LockAttempt(ctx, f.wid, pub.Output.AttemptID)
				if e != nil {
					return e
				}
				if !found {
					return kernel.ErrConflict
				}
			}
			if original.ID == "" {
				return kernel.ErrConflict
			}
			stage := ai.RepairExecutionStage{Selection: original.Selection, VerificationID: original.Metadata.ExecutionVerificationID, ConstraintsDigest: original.Metadata.ExecutionConstraintsDigest, MaxMicros: []int64{200000, 3600000}[n]}
			if sourceProof {
				stage.ConstraintSourceDigest = original.Metadata.ExecutionSourceDigest
				stage.ConstraintsDigest = ""
				if stage.ConstraintSourceDigest == "" {
					return kernel.ErrConflict
				}
			}
			authority.Stages = append(authority.Stages, stage)
			if n == 1 && len(prepareVideo) == 1 && !prepareVideo[0] {
				continue
			}
			var job string
			if e = tx.QueryRowContext(ctx, `SELECT job_id::text FROM workflow_dag_cycle_nodes WHERE workspace_id=$1 AND graph_id=$2 AND node_key=$3`, f.wid, graph.ID, []string{"frame_0", "video_0"}[n]).Scan(&job); e != nil {
				return e
			}
			requestDigest := original.Metadata.ExecutionConstraintsDigest
			if sourceProof {
				requestDigest = m1Digest([]string{"synthetic-new-frame-request", authority.ID, kind})
			}
			a, e := ai.PrepareAttemptTx(ctx, store, ai.AttemptInput{WorkspaceID: f.wid, RunID: execution.Run.ID, JobID: job, UnitID: execution.Run.UnitID, Number: 1, Selection: stage.Selection, Metadata: ai.AttemptMetadata{InputDigest: m1Digest([]string{authority.ID, job}), CompilationRule: authority.CompilerRule, CompilationDigest: m1Digest([]string{command.Digest, kind}), ExecutionVerificationID: stage.VerificationID, ExecutionConstraintsDigest: requestDigest, ExecutionSourceDigest: original.Metadata.ExecutionSourceDigest}}, f.now())
			if e != nil {
				return e
			}
			attempts = append(attempts, a)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	return f, p, *cfg.Controls, authority, attempts
}

func TestRepairNativeAuthorityPersistsTwoScopedCallsInOriginalBudget(t *testing.T) {
	f, p, controls, a, attempts := repairExecutionDatabaseFixture(t)
	ctx := context.Background()
	before := marketingRepairFinancialSnapshot(t, f)
	delete(before, "native")
	verify := func(context.Context, ai.RepairExecutionAuthority) error { return nil }
	txcall := func(fn func(*sql.Tx) error) error { return f.transactions.WithinTx(ctx, fn) }
	if e := txcall(func(tx *sql.Tx) error { return ai.AuthorizeRepairExecutionTx(ctx, aistore.New(tx), p, a, verify) }); e != nil {
		t.Fatal(e)
	}
	for n, attempt := range attempts {
		r := ai.ExecutionReservation{WorkspaceID: f.wid, AttemptID: attempt.ID, Reference: p.Reference, Micros: a.Stages[n].MaxMicros}
		operation := ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, Kind: "submit", Micros: r.Micros}
		if e := txcall(func(tx *sql.Tx) error {
			store := aistore.New(tx)
			if _, e := ai.QueueExecutionTx(ctx, store, controls, p, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: attempt.ID, ItemKey: a.ID, QuerySupported: n == 1}); e != nil {
				return e
			}
			d, e := ai.StepRepairExecutionTx(ctx, store, controls, p, a.ID, a.ProfileDigest, operation)
			if e == nil && d.Action != "submit" {
				return kernel.ErrConflict
			}
			return e
		}); e != nil {
			t.Fatal("controlled repair admission", e)
		}
		if e := txcall(func(tx *sql.Tx) error {
			d, e := ai.StepRepairExecutionTx(ctx, aistore.New(tx), controls, p, a.ID, a.ProfileDigest, operation)
			if e == nil && d.Action != "duplicate" {
				return kernel.ErrConflict
			}
			return e
		}); e != nil {
			t.Fatal("duplicate permit", e)
		}
		if e := txcall(func(tx *sql.Tx) error {
			return ai.ReserveRepairExecutionTx(ctx, aistore.New(tx), p, a.ID, a.ProfileDigest, r)
		}); e != nil {
			t.Fatal("replay", e)
		}
		// A known terminal failure frees the account; uncertainty must not.
		if e := txcall(func(tx *sql.Tx) error {
			return ai.ObserveSubmissionTx(ctx, aistore.New(tx), ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, State: "failed", ObservedAt: time.Now().UTC()})
		}); e != nil {
			t.Fatal(e)
		}
	}
	if e := txcall(func(tx *sql.Tx) error { return ai.AuthorizeRepairExecutionTx(ctx, aistore.New(tx), p, a, verify) }); e != nil {
		t.Fatal("authority replay", e)
	}
	if e := txcall(func(tx *sql.Tx) error {
		saved, used, e := aistore.New(tx).LockExecutionBudget(ctx, p)
		if e != nil {
			return e
		}
		if saved != p || used.Calls != a.ExpectedCalls+2 || used.Micros != a.ExpectedMicros+3800000 {
			return kernel.ErrConflict
		}
		return nil
	}); e != nil {
		t.Fatal("parent budget reset or changed", e)
	}
	after := marketingRepairFinancialSnapshot(t, f)
	delete(after, "native")
	if !reflect.DeepEqual(before, after) {
		t.Fatal("native repair changed Credits")
	}
	var count int
	if e := f.db.QueryRow(`SELECT count(*) FROM ai_repair_execution_consumptions`).Scan(&count); e != nil || count != 2 {
		t.Fatal(count, e)
	}
	for _, query := range []string{`DELETE FROM ai_repair_execution_authorities`, `UPDATE ai_repair_execution_authorities SET profile_digest=profile_digest`, `TRUNCATE ai_repair_execution_consumptions`} {
		if _, e := f.db.Exec(query); e == nil {
			t.Fatal("native authority mutable")
		}
	}
}

// A caller cannot reuse an ordinary shot key and accidentally inherit or
// contaminate the original billing unit's control history.
func TestRepairNativeAuthorityRejectsUnscopedControlAdmission(t *testing.T) {
	f, p, controls, a, attempts := repairExecutionDatabaseFixture(t)
	ctx := context.Background()
	if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		return ai.AuthorizeRepairExecutionTx(ctx, aistore.New(tx), p, a, func(context.Context, ai.RepairExecutionAuthority) error { return nil })
	}); e != nil {
		t.Fatal(e)
	}
	unexpected := errors.New("unscoped admission accepted")
	e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		s := aistore.New(tx)
		attempt := attempts[0]
		if _, e := ai.QueueExecutionTx(ctx, s, controls, p, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: attempt.ID, ItemKey: "frame_0"}); e != nil {
			return e
		}
		now, e := s.ControlNow(ctx)
		if e != nil {
			return e
		}
		if e = s.AppendExecutionControlEvent(ctx, ai.ExecutionControlEvent{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, Kind: "admitted", Operation: "submit", Micros: a.Stages[0].MaxMicros, At: now}); e != nil {
			return e
		}
		if e = ai.ReserveRepairExecutionTx(ctx, s, p, a.ID, a.ProfileDigest, ai.ExecutionReservation{WorkspaceID: f.wid, AttemptID: attempt.ID, Reference: p.Reference, Micros: a.Stages[0].MaxMicros}); e != nil {
			return e
		}
		return unexpected
	})
	if e == nil || errors.Is(e, unexpected) {
		t.Fatal("repair borrowed ordinary control item", e)
	}
	if !strings.Contains(e.Error(), "AI_REPAIR_ATTEMPT_SCOPE_MISMATCH") {
		t.Fatal("wrong rejection", e)
	}
}

func TestRepairNativeAuthorityAdmissionRollbackAndConcurrentReplay(t *testing.T) {
	f, p, controls, a, attempts := repairExecutionDatabaseFixture(t)
	ctx := context.Background()
	attempt := attempts[0]
	call := func(fn func(*sql.Tx) error) error { return f.transactions.WithinTx(ctx, fn) }
	if e := call(func(tx *sql.Tx) error {
		s := aistore.New(tx)
		if e := ai.AuthorizeRepairExecutionTx(ctx, s, p, a, func(context.Context, ai.RepairExecutionAuthority) error { return nil }); e != nil {
			return e
		}
		_, e := ai.QueueExecutionTx(ctx, s, controls, p, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: attempt.ID, ItemKey: a.ID})
		return e
	}); e != nil {
		t.Fatal(e)
	}
	rollback := errors.New("synthetic admission rollback")
	step := func(tx *sql.Tx) (ai.ExecutionControlDecision, error) {
		return ai.StepRepairExecutionTx(ctx, aistore.New(tx), controls, p, a.ID, a.ProfileDigest, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, Kind: "submit", Micros: a.Stages[0].MaxMicros})
	}
	if e := call(func(tx *sql.Tx) error {
		d, e := step(tx)
		if e != nil {
			return e
		}
		if d.Action != "submit" {
			return kernel.ErrConflict
		}
		return rollback
	}); !errors.Is(e, rollback) {
		t.Fatal(e)
	}
	for _, table := range []string{"ai_execution_control_events", "ai_submission_observations", "ai_execution_reservations", "ai_repair_execution_consumptions"} {
		var count int
		if e := f.db.QueryRow("SELECT count(*) FROM "+table+" WHERE workspace_id=$1 AND attempt_id=$2", f.wid, attempt.ID).Scan(&count); e != nil || count != 0 {
			t.Fatal("partial admission survived rollback", table, count, e)
		}
	}
	type result struct {
		decision ai.ExecutionControlDecision
		err      error
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for n := 0; n < 2; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var d ai.ExecutionControlDecision
			e := call(func(tx *sql.Tx) error { var e error; d, e = step(tx); return e })
			results <- result{d, e}
		}()
	}
	wg.Wait()
	close(results)
	permits := 0
	for r := range results {
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.decision.Action == "submit" {
			permits++
		}
	}
	if permits != 1 {
		t.Fatal("concurrent duplicate POST permits", permits)
	}
	// The first stage now holds an unknown native slot. The next stage may
	// queue but must not consume its distinct repair authority or cost hold.
	if e := call(func(tx *sql.Tx) error {
		s := aistore.New(tx)
		next := attempts[1]
		if _, e := ai.QueueExecutionTx(ctx, s, controls, p, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: next.ID, ItemKey: a.ID, QuerySupported: true}); e != nil {
			return e
		}
		d, e := ai.StepRepairExecutionTx(ctx, s, controls, p, a.ID, a.ProfileDigest, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: next.ID, Kind: "submit", Micros: a.Stages[1].MaxMicros})
		if e == nil && d.Action != "wait" {
			return kernel.ErrConflict
		}
		return e
	}); e != nil {
		t.Fatal("unknown account hold bypassed", e)
	}
	var count int
	if e := f.db.QueryRow(`SELECT count(*) FROM ai_repair_execution_consumptions WHERE workspace_id=$1 AND repair_id=$2`, f.wid, a.ID).Scan(&count); e != nil || count != 1 {
		t.Fatal("unknown or replay consumed extra authority", count, e)
	}
}

func TestRepairNativeAuthoritySeparatesSuccessiveRepairControlScopes(t *testing.T) {
	f, cfg, admin, version, event := marketingRepairFixture(t, func(c *M1GenerationConfig) { c.Budget.MaxCalls = 6 })
	ctx := context.Background()
	before := marketingRepairFinancialSnapshot(t, f)
	delete(before, "native")
	for repair := 0; repair < 2; repair++ {
		_, p, controls, a, attempts := repairExecutionForSource(t, f, cfg, admin, version, event, []string{"repair-control-first", "repair-control-second"}[repair], false)
		if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			return ai.AuthorizeRepairExecutionTx(ctx, aistore.New(tx), p, a, func(context.Context, ai.RepairExecutionAuthority) error { return nil })
		}); e != nil {
			t.Fatal(e)
		}
		for stage, attempt := range attempts {
			cancel := repair == 0 && stage == 1
			kind, micros := "submit", a.Stages[stage].MaxMicros
			if cancel {
				kind, micros = "cancel", 0
			}
			if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
				s := aistore.New(tx)
				if _, e := ai.QueueExecutionTx(ctx, s, controls, p, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: attempt.ID, ItemKey: a.ID, QuerySupported: stage == 1}); e != nil {
					return e
				}
				d, e := ai.StepRepairExecutionTx(ctx, s, controls, p, a.ID, a.ProfileDigest, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, Kind: kind, Micros: micros})
				want := "submit"
				if cancel {
					want = "canceled"
				}
				if e == nil && d.Action != want {
					return kernel.ErrConflict
				}
				return e
			}); e != nil {
				t.Fatal("another repair's attempt/closure contaminated this scope", repair, stage, e)
			}
			if !cancel {
				if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
					return ai.ObserveSubmissionTx(ctx, aistore.New(tx), ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, State: "failed", ObservedAt: time.Now().UTC()})
				}); e != nil {
					t.Fatal(e)
				}
			}
		}
	}
	after := marketingRepairFinancialSnapshot(t, f)
	delete(after, "native")
	if !reflect.DeepEqual(before, after) {
		t.Fatal("repair control changed original Credits")
	}
	var count int
	if e := f.db.QueryRow(`SELECT count(*) FROM ai_repair_execution_consumptions`).Scan(&count); e != nil || count != 3 {
		t.Fatal("wrong distinct repair consumption", count, e)
	}
}

func TestRepairNativeAuthorityKeepsControlLockOrder(t *testing.T) {
	f, p, controls, a, attempts := repairExecutionDatabaseFixture(t)
	ctx := context.Background()
	attempt := attempts[0]
	reservation := ai.ExecutionReservation{WorkspaceID: f.wid, AttemptID: attempt.ID, Reference: p.Reference, Micros: a.Stages[0].MaxMicros}
	if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		s := aistore.New(tx)
		if e := ai.AuthorizeRepairExecutionTx(ctx, s, p, a, func(context.Context, ai.RepairExecutionAuthority) error { return nil }); e != nil {
			return e
		}
		if _, e := ai.QueueExecutionTx(ctx, s, controls, p, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: attempt.ID, ItemKey: a.ID}); e != nil {
			return e
		}
		_, e := ai.StepRepairExecutionTx(ctx, s, controls, p, a.ID, a.ProfileDigest, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, Kind: "submit", Micros: reservation.Micros})
		return e
	}); e != nil {
		t.Fatal(e)
	}
	// A control operation already owns the attempt. A concurrent reservation
	// must wait there, without taking the budget this operation needs next.
	first, e := f.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer first.Rollback()
	if _, found, e := aistore.New(first).LockAttempt(ctx, f.wid, attempt.ID); e != nil || !found {
		t.Fatal(e)
	}
	pid := make(chan int, 1)
	done := make(chan error, 1)
	go func() {
		done <- f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			var id int
			if e := tx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&id); e != nil {
				pid <- 0
				return e
			}
			pid <- id
			return ai.ReserveRepairExecutionTx(ctx, aistore.New(tx), p, a.ID, a.ProfileDigest, reservation)
		})
	}()
	worker := <-pid
	if worker == 0 {
		t.Fatal(<-done)
	}
	blocked := false
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if e = f.db.QueryRowContext(ctx, `SELECT cardinality(pg_blocking_pids($1))>0`, worker).Scan(&blocked); e != nil {
			t.Fatal(e)
		}
		if blocked {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !blocked {
		t.Fatal("concurrent reservation did not reach its held attempt")
	}
	bounded, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	_, _, e = aistore.New(first).LockExecutionBudget(bounded, p)
	cancel()
	_ = first.Rollback()
	if e != nil {
		t.Fatal("reservation held the budget while waiting for its attempt", e)
	}
	select {
	case e := <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("reservation did not resume")
	}
}

func TestRepairNativeSourceAuthorityPersistsIndependentCatalogAndActualRequestProofs(t *testing.T) {
	f, cfg, admin, version, event := marketingRepairFixture(t, func(c *M1GenerationConfig) { c.Budget.MaxCalls = 6 })
	_, p, controls, a, attempts := repairExecutionForSource(t, f, cfg, admin, version, event, "repair-late-frame-proof", true)
	ctx := context.Background()
	call := func(fn func(*sql.Tx) error) error { return f.transactions.WithinTx(ctx, fn) }
	if e := call(func(tx *sql.Tx) error {
		return ai.AuthorizeRepairExecutionTx(ctx, aistore.New(tx), p, a, func(context.Context, ai.RepairExecutionAuthority) error { return nil })
	}); e != nil {
		t.Fatal(e)
	}
	for n, attempt := range attempts {
		if a.Stages[n].ConstraintsDigest != "" || a.Stages[n].ConstraintSourceDigest != attempt.Metadata.ExecutionSourceDigest || attempt.Metadata.ExecutionConstraintsDigest == "" {
			t.Fatal("predicted request proof required", n)
		}
		if e := call(func(tx *sql.Tx) error {
			s := aistore.New(tx)
			persisted, found, e := s.LockAttempt(ctx, f.wid, attempt.ID)
			if e != nil {
				return e
			}
			if !found || persisted.Metadata != attempt.Metadata {
				return kernel.ErrConflict
			}
			if _, e = ai.QueueExecutionTx(ctx, s, controls, p, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: attempt.ID, ItemKey: a.ID, QuerySupported: n == 1}); e != nil {
				return e
			}
			d, e := ai.StepRepairExecutionTx(ctx, s, controls, p, a.ID, a.ProfileDigest, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, Kind: "submit", Micros: a.Stages[n].MaxMicros})
			if e == nil && d.Action != "submit" {
				return kernel.ErrConflict
			}
			return e
		}); e != nil {
			t.Fatal("source-bound funding rejected independent exact request", e)
		}
		if e := call(func(tx *sql.Tx) error {
			return ai.ObserveSubmissionTx(ctx, aistore.New(tx), ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, State: "failed", ObservedAt: time.Now().UTC()})
		}); e != nil {
			t.Fatal(e)
		}
	}
	for _, q := range []string{`UPDATE ai_attempts SET execution_source_digest=repeat('f',64) WHERE id=$1`, `UPDATE ai_attempts SET execution_constraints_digest=repeat('f',64) WHERE id=$1`} {
		if _, e := f.db.Exec(q, attempts[1].ID); e == nil {
			t.Fatal("frozen source/request proof mutable")
		}
	}
}

func TestRepairNativeSourceAuthorityDatabaseRejectsDifferentCatalogProof(t *testing.T) {
	f, cfg, admin, version, event := marketingRepairFixture(t, func(c *M1GenerationConfig) { c.Budget.MaxCalls = 6 })
	_, p, controls, a, attempts := repairExecutionForSource(t, f, cfg, admin, version, event, "repair-source-mismatch", true)
	ctx := context.Background()
	// Corrupt synthetic issuer input to independently exercise the SQL guard;
	// this fixture supplies no registered production source verifier or HTTP.
	a.Stages[0].ConstraintSourceDigest = strings.Repeat("f", 64)
	if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		return ai.AuthorizeRepairExecutionTx(ctx, aistore.New(tx), p, a, func(context.Context, ai.RepairExecutionAuthority) error { return nil })
	}); e != nil {
		t.Fatal(e)
	}
	unexpected := errors.New("mismatched source accepted")
	e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		s := aistore.New(tx)
		attempt := attempts[0]
		if _, e := ai.QueueExecutionTx(ctx, s, controls, p, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: attempt.ID, ItemKey: a.ID}); e != nil {
			return e
		}
		now, e := s.ControlNow(ctx)
		if e != nil {
			return e
		}
		if e = s.AppendExecutionControlEvent(ctx, ai.ExecutionControlEvent{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt.ID, Kind: "admitted", Operation: "submit", Micros: a.Stages[0].MaxMicros, At: now}); e != nil {
			return e
		}
		if e = s.InsertRepairExecutionConsumption(ctx, ai.RepairExecutionConsumption{WorkspaceID: f.wid, AuthorityID: a.ID, AttemptID: attempt.ID, CapabilityCode: attempt.Selection.CapabilityCode}); e != nil {
			return e
		}
		return unexpected
	})
	if e == nil || errors.Is(e, unexpected) || !strings.Contains(e.Error(), "AI_REPAIR_ATTEMPT_SCOPE_MISMATCH") {
		t.Fatal("database source guard missing", e)
	}
}

func TestM1RevalidationPreparationRetainsComputedCatalogSource(t *testing.T) {
	f, cfg, _, _, _ := marketingRepairFixture(t, func(c *M1GenerationConfig) { c.Budget.InitialCalls = 4 })
	v, e := NewM1Revalidation(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	if e = v.AmendBudget(context.Background(), kernel.NewID(), strings.Repeat("a", 64), 7); e != nil {
		t.Fatal(e)
	}
	cfg.Budget.MaxCalls = 9
	v, e = NewM1Revalidation(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	scope, e := v.prepare(context.Background(), "image.generate")
	if e != nil {
		t.Fatal(e)
	}
	if scope.policy == nil || scope.attempt.Metadata.ExecutionSourceDigest == "" || scope.attempt.Metadata.ExecutionSourceDigest != scope.policy.SourceDigest {
		t.Fatal("operator validation lost its computed catalog proof")
	}
	again, e := v.prepare(context.Background(), "image.generate")
	if e != nil || again.attempt != scope.attempt {
		t.Fatal("operator prepared identity changed on replay", e)
	}
}
