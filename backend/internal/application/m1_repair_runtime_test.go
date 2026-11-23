package application

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"net/http"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// If the repair root reuses the normal script stage or replaces the commercial
// budget/profile, this end-to-end local preparation must fail.
func TestM1RepairRootInstallsFrozenLocalGraphWithoutScriptAttempt(t *testing.T) {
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
	execution, e := startAuthorizedNativeRepairFixture(t, f, admin, version, event, "local-repair-root", M1RepairNativePlan{Budget: p, Models: cfg.Models, ExpectedCalls: used.Calls, ExpectedMicros: used.Micros})
	if e != nil {
		t.Fatal(e)
	}
	before := marketingRepairFinancialSnapshot(t, f)
	document, e := f.creation.GetDocument(ctx, f.session, f.wid, f.project)
	if e != nil {
		t.Fatal(e)
	}
	cfg.TaskID = execution.Run.VideoTaskID
	cfg.RepairID = execution.Receipt.Request.ID
	cfg.Budget = p
	var calls atomic.Int64
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, errors.New("local repair root attempted provider I/O")
	})}
	runtime, e := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal("repair runtime must preserve the parent profile", e)
	}
	backend, e := NewTaskScopedWorkflowExecutionBackend(f.transactions, f.creation, f.wid, cfg.TaskID, f.now)
	if e != nil {
		t.Fatal(e)
	}
	if e = runtime.Reconcile(ctx); e != nil {
		t.Fatal("repair pre-claim maintenance", e)
	}
	var root WorkflowStageHandler
	for _, handler := range runtime.Handlers {
		if handler.Route.Kind == "stage_start" {
			root = handler
		}
	}
	job, found, e := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{root.Route}, time.Minute)
	if e != nil || !found {
		t.Fatal("repair root claim", e)
	}
	in, e := backend.Load(ctx, job)
	if e != nil {
		t.Fatal(e)
	}
	result, e := root.Execute(ctx, in)
	if e != nil {
		t.Fatal(e)
	}
	// Hold the actor before completion starts. The result transaction must wait
	// here without first taking the job lock, matching execution's lock order.
	locker, e := f.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer locker.Rollback()
	var lockerPID int
	if e = locker.QueryRow(`SELECT pg_backend_pid()`).Scan(&lockerPID); e != nil {
		t.Fatal(e)
	}
	if _, e = locker.Exec(`SELECT id FROM merchant_users WHERE id=$1 FOR UPDATE`, f.session.UserID); e != nil {
		t.Fatal(e)
	}
	completeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	completed := make(chan error, 1)
	action := kernel.NewID()
	go func() { completed <- backend.Complete(completeCtx, job, action, result) }()
	blocked := false
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		if e = f.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND $1=ANY(pg_blocking_pids(pid)))`, lockerPID).Scan(&blocked); e != nil {
			t.Fatal(e)
		}
		if blocked {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !blocked {
		t.Fatal("completion never waited for original actor")
	}
	_, lockError := locker.Exec(`SELECT id FROM workflow_jobs WHERE id=$1 FOR UPDATE NOWAIT`, job.JobID)
	_ = locker.Rollback()
	if e = <-completed; e != nil {
		t.Fatal("repair root completion", e)
	}
	if lockError != nil {
		t.Fatal("repair publication locked job before original actor", lockError)
	}
	if e = backend.Complete(ctx, job, action, result); e != nil {
		t.Fatal("repair root result replay", e)
	}
	if e = runtime.Reconcile(ctx); e != nil {
		t.Fatal("local repair root reconciliation", e)
	}
	if calls.Load() != 0 || !reflect.DeepEqual(before, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("local preparation called or charged the provider")
	}
	after, e := f.creation.GetDocument(ctx, f.session, f.wid, f.project)
	if e != nil || !reflect.DeepEqual(document, after) {
		t.Fatal("repair root changed the confirmed shared document", e)
	}
	var rootAttempts, nodes, frames, videos, composes, edges, outputs int
	e = f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_attempts WHERE run_id=$1), (SELECT count(*) FROM workflow_dag_nodes n JOIN workflow_dags g ON g.workspace_id=n.workspace_id AND g.id=n.graph_id WHERE g.root_job_id=$2), (SELECT count(*) FROM workflow_jobs WHERE run_id=$1 AND kind='keyframe'), (SELECT count(*) FROM workflow_jobs WHERE run_id=$1 AND kind='video'), (SELECT count(*) FROM workflow_jobs WHERE run_id=$1 AND kind='compose'), (SELECT count(*) FROM workflow_dag_edges e JOIN workflow_dags g ON g.workspace_id=e.workspace_id AND g.id=e.graph_id WHERE g.root_job_id=$2), (SELECT count(*) FROM creation_stage_outputs WHERE task_id=$3)`, execution.Run.ID, execution.Run.JobID, cfg.TaskID).Scan(&rootAttempts, &nodes, &frames, &videos, &composes, &edges, &outputs)
	if e != nil || rootAttempts != 0 || nodes != 3 || frames != 1 || videos != 1 || composes != 1 || edges != 2 || outputs != 0 {
		t.Fatal("repair root fabricated output or installed the wrong graph", rootAttempts, nodes, frames, videos, composes, edges, outputs, e)
	}
	// Installed dependencies keep native work from skipping the fresh frame.
	if _, found, e := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "video"}}, time.Minute); e != nil || found {
		t.Fatal("video escaped its keyframe dependency", found, e)
	}
	for _, handler := range runtime.Handlers {
		if handler.Route.Kind != "keyframe" {
			continue
		}
		frame, found, e := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{handler.Route}, time.Minute)
		if e != nil || !found {
			t.Fatal(e)
		}
		frameIn, e := backend.Load(ctx, frame)
		if e != nil {
			t.Fatal(e)
		}
		ordinary := cfg
		ordinary.RepairID = ""
		ordinary.Budget.ProfileDigest = ""
		unscoped, e := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, ordinary)
		if e != nil {
			t.Fatal(e)
		}
		for _, candidate := range unscoped.Handlers {
			if candidate.Route.Kind == "keyframe" {
				if _, e = candidate.Execute(ctx, frameIn); !errors.Is(e, kernel.ErrForbidden) {
					t.Fatal("ordinary runtime borrowed covered source", e)
				}
			}
		}
	}
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		graph, found, e := workflowstore.New(tx).FindDAGByRoot(ctx, f.wid, execution.Run.JobID)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrConflict
		}
		if graph.Scope.CommandKind != "stage_start" || graph.Scope.TaskID != cfg.TaskID || graph.Scope.UnitID != execution.Run.UnitID {
			t.Error("repair graph lost its distinct command scope")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}

func TestM1RepairRootRejectsMissingAuthorityAndCurrentPublicationRevocation(t *testing.T) {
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
	execution, e := startNativeRepairFixture(t, f, admin, version, event, "guarded-local-root")
	if e != nil {
		t.Fatal(e)
	}
	cfg.TaskID = execution.Run.VideoTaskID
	cfg.RepairID = execution.Receipt.Request.ID
	cfg.Budget = p
	var expired atomic.Bool
	cfg.Clock = func() time.Time {
		at := f.now()
		if expired.Load() {
			return at.Add(2 * time.Hour)
		}
		return at
	}
	var calls atomic.Int64
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) {
		calls.Add(1)
		return nil, errors.New("local repair root attempted provider I/O")
	})}
	runtime, e := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	var root WorkflowStageHandler
	for _, handler := range runtime.Handlers {
		if handler.Route.Kind == "stage_start" {
			root = handler
		}
	}
	backend, e := NewTaskScopedWorkflowExecutionBackend(f.transactions, f.creation, f.wid, cfg.TaskID, f.now)
	if e != nil {
		t.Fatal(e)
	}
	job, found, e := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{root.Route}, time.Minute)
	if e != nil || !found {
		t.Fatal(e)
	}
	in, e := backend.Load(ctx, job)
	if e != nil {
		t.Fatal(e)
	}
	before := marketingRepairFinancialSnapshot(t, f)
	assertNoPublication := func() {
		t.Helper()
		var results, graphs, attempts int
		e := f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_job_results WHERE job_id=$1),(SELECT count(*) FROM workflow_dags WHERE root_job_id=$1),(SELECT count(*) FROM ai_attempts WHERE run_id=$2)`, job.JobID, job.RunID).Scan(&results, &graphs, &attempts)
		if e != nil || results != 0 || graphs != 0 || attempts != 0 || calls.Load() != 0 || !reflect.DeepEqual(before, marketingRepairFinancialSnapshot(t, f)) {
			t.Fatal("rejected repair root published or spent", results, graphs, attempts, e)
		}
	}
	if _, e = root.Execute(ctx, in); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("root without native source authority executed", e)
	}
	assertNoPublication()
	if _, e = startAuthorizedNativeRepairFixture(t, f, admin, version, event, "guarded-local-root", M1RepairNativePlan{Budget: p, Models: cfg.Models, ExpectedCalls: used.Calls, ExpectedMicros: used.Micros}); e != nil {
		t.Fatal(e)
	}
	wrong := cfg
	wrong.Models = maps.Clone(cfg.Models)
	bound := wrong.Models["image.generate"]
	bound.MaxRequestMicros++
	wrong.Models["image.generate"] = bound
	wrongRuntime, e := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, wrong)
	if e != nil {
		t.Fatal(e)
	}
	for _, handler := range wrongRuntime.Handlers {
		if handler.Route.Kind == "stage_start" {
			if _, e = handler.Execute(ctx, in); !errors.Is(e, kernel.ErrConflict) {
				t.Fatal("unfrozen repair profile executed", e)
			}
		}
	}
	assertNoPublication()
	result, e := root.Execute(ctx, in)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.db.Exec(`UPDATE merchant_users SET status='disabled' WHERE id=$1`, f.session.UserID); e != nil {
		t.Fatal(e)
	}
	if e = backend.Complete(ctx, job, kernel.NewID(), result); !errors.Is(e, errM1GenerationSuspended) {
		t.Fatal("publication ignored revoked source actor", e)
	}
	assertNoPublication()
	if _, e = f.db.Exec(`UPDATE merchant_users SET status='active' WHERE id=$1`, f.session.UserID); e != nil {
		t.Fatal(e)
	}
	expired.Store(true)
	if e = backend.Complete(ctx, job, kernel.NewID(), result); e == nil {
		t.Fatal("publication ignored expired source licenses")
	}
	assertNoPublication()
	expired.Store(false)
	stale := job
	stale.Fence++
	if e = backend.Complete(ctx, stale, kernel.NewID(), result); !errors.Is(e, workflow.ErrLeaseLost) {
		t.Fatal("stale repair root published", e)
	}
	assertNoPublication()
	if _, e = f.db.Exec(`UPDATE asset_licenses SET status='revoked' WHERE workspace_id=$1`, f.wid); e != nil {
		t.Fatal(e)
	}
	if e = backend.Complete(ctx, job, kernel.NewID(), result); e == nil {
		t.Fatal("publication ignored current license revocation")
	}
	assertNoPublication()
	if calls.Load() != 0 || !reflect.DeepEqual(before, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("guarded repair root spent or called provider")
	}
}
