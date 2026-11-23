package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/creation"
	creationreadmodel "dianying.local/backend/internal/creation/readmodel"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/media"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func reconcileTask(t *testing.T, f admissionFixture, task string, source TaskOutcomeTrigger) creation.TaskOutcome {
	t.Helper()
	var out creation.TaskOutcome
	err := f.transactions.WithinTx(context.Background(), func(tx *sql.Tx) error {
		var e error
		out, e = f.service.ReconcileTaskOutcomeTx(context.Background(), tx, f.wid, task, source)
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTaskOutcomeLocalFailureKeepsOriginalTaskWithoutAttempt(t *testing.T) {
	f, q, admitted, _ := confirmationFixture(t)
	ctx := context.Background()
	q.ID = "outcome-total"
	q.Quantity = "3"
	q.Scope = json.RawMessage(`{"kind":"marketing_total"}`)
	if _, err := f.service.CreateQuote(ctx, f.session, q); err != nil {
		t.Fatal(err)
	}
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "outcome-grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, q.ID, "outcome-confirm"); err != nil {
		t.Fatal(err)
	}
	leases := workflowstore.NewLeases(f.transactions)
	j, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	r, err := NewJobResults(f.transactions, f.creation).FailLocally(ctx, j.Proof(), LocalJobFailure{CompletionID: identity.NewID(), ReasonCode: "EXECUTION_PREPARATION_FAILED"})
	if err != nil {
		t.Fatal(err)
	}
	out := reconcileTask(t, f, admitted.VideoTaskID, TaskOutcomeTrigger{})
	if out.Status != "failed" || out.ScopeID != j.JobID {
		t.Fatal("original task not failed", out)
	}
	var attempts, tasks, events int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_attempts),(SELECT count(*) FROM creation_video_tasks),(SELECT count(*) FROM creation_task_events WHERE job_result_id=$1 AND kind='local_execution_failed')`, r.ID).Scan(&attempts, &tasks, &events); err != nil || attempts != 0 || tasks != 1 || events != 1 {
		t.Fatal(attempts, tasks, events, err)
	}
	again := reconcileTask(t, f, admitted.VideoTaskID, TaskOutcomeTrigger{})
	if again != out {
		t.Fatal("reconciliation changed terminal receipt")
	}
}

func TestTaskFailureFilterKeepsProvenDAGCauseInItsOriginalCycle(t *testing.T) {
	f, leases, graph := dagFixture(t)
	ctx := context.Background()
	reconcileGraph := func() {
		t.Helper()
		err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			_, err := workflow.ReconcileDAGTx(ctx, workflowstore.New(tx), f.wid, graph.ID)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	frame := claimDAGNode(t, leases)
	finishDAGNode(t, f, frame, "succeeded")
	reconcileGraph()
	shot := claimDAGNode(t, leases)
	reason := "EXECUTION_PREPARATION_FAILED"
	if _, err := NewJobResults(f.transactions, f.creation).FailLocally(ctx, shot.Proof(),
		LocalJobFailure{CompletionID: identity.NewID(), ReasonCode: reason}); err != nil {
		t.Fatal(err)
	}
	reconcileGraph()
	taskID := graph.Scope.TaskID
	failed := reconcileTask(t, f, taskID, TaskOutcomeTrigger{})
	if failed.Status != "failed" || failed.Cycle != 1 {
		t.Fatalf("first cycle did not fail: %+v", failed)
	}
	var from, cutoff time.Time
	if err := f.db.QueryRow(`SELECT t.created_at,e.recorded_at FROM creation_video_tasks t
 JOIN creation_task_outcome_events e ON e.workspace_id=t.workspace_id AND e.video_task_id=t.id
 WHERE t.id=$1 AND e.revision=$2`, taskID, failed.Revision).Scan(&from, &cutoff); err != nil {
		t.Fatal(err)
	}
	filters := creation.TaskFilters{TaskID: &taskID, FailureReason: &reason}
	assertFiltered := func(live, historical int) {
		t.Helper()
		err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			query := creationreadmodel.TaskQueries(tx)
			page, err := query.ListTasks(ctx, creation.TaskListQuery{WorkspaceID: f.wid, Filters: filters, Limit: 2})
			if err != nil {
				return err
			}
			rows, err := query.TaskOutcomeRows(ctx, f.wid, []creation.TaskCreationWindow{{From: from, Before: cutoff.Add(time.Hour)}},
				&cutoff, page.ReadAt, 2, filters)
			if err != nil {
				return err
			}
			if len(page.Items) != live || len(rows) != historical {
				t.Fatalf("filtered jobs = %d live, %d historical, want %d and %d", len(page.Items), len(rows), live, historical)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	assertFiltered(1, 1)
	if _, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, DAGRecoveryInput{
		GraphID: graph.ID, ActionID: identity.NewID(), SourceCycle: 1,
	}, reusableLocalCheckpoint); err != nil {
		t.Fatal(err)
	}
	shot = claimDAGNode(t, leases)
	finishDAGNode(t, f, shot, "failed")
	reconcileGraph()
	if failed := reconcileTask(t, f, taskID, TaskOutcomeTrigger{}); failed.Status != "failed" || failed.Cycle != 2 {
		t.Fatalf("recovered cycle did not reach its independent failure: %+v", failed)
	}
	assertFiltered(0, 1)
}

func publishFinalOutcome(t *testing.T, f admissionFixture, g workflow.DAG, declare bool) (media.WorkVersion, workflow.JobResult) {
	return publishFinalOutcomeNode(t, f, g, "compose", declare)
}
func publishFinalOutcomeNode(t *testing.T, f admissionFixture, g workflow.DAG, key string, declare bool) (media.WorkVersion, workflow.JobResult) {
	t.Helper()
	ctx := context.Background()
	v, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, WorkVersionInput{GraphID: g.ID, NodeKey: key})
	if err != nil {
		t.Fatal(err)
	}
	file, version := workMetadataFileFixture(t, f)
	j := claimCompose(t, f)
	resultID := identity.NewID()
	cfg := axesConfig()
	base := cfg.VerifyTechnical
	cfg.VerifyTechnical = func(ctx context.Context, tx *sql.Tx, v media.WorkVersionView, in media.AssessmentInput) (media.AssessmentEvidence, error) {
		p, e := base(ctx, tx, v, in)
		p.TechnicalResultID = resultID
		return p, e
	}
	a := NewWorkAssessments(f.transactions, f.service, cfg)
	var saved workflow.JobResult
	err = workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		var e error
		saved, e = workflow.CompleteJobTx(ctx, workflowstore.New(tx), j.Proof(), workflow.JobCompletion{ID: resultID, Status: "succeeded"}, func(ctx context.Context, r workflow.JobResult) error {
			if e := workflow.SaveDAGCheckpointTx(ctx, workflowstore.New(tx), r, strings.Repeat("c", 64)); e != nil {
				return e
			}
			o, e := BindComposedOutputTx(ctx, tx, r, v.ID, media.FileReference{FileID: file, VersionID: version})
			if e != nil {
				return e
			}
			if _, e = a.RecordTechnicalTx(ctx, tx, r, axesInput(v, o, media.TechnicalStream, "succeeded", "SPEC_CONFIRMED", 0)); e != nil {
				return e
			}
			if declare {
				return DeclareFinalTaskOutputTx(ctx, tx, r, v.ID)
			}
			return nil
		})
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	return v, saved
}

func TestTaskOutcomeFinalDeclarationIsRequiredAndReviewIsIndependent(t *testing.T) {
	for _, declare := range []bool{false, true} {
		t.Run(map[bool]string{false: "no_final_declaration", true: "explicit_final"}[declare], func(t *testing.T) {
			f, g := workVersionGraphFixture(t)
			ctx := context.Background()
			before := reconcileTask(t, f, g.Scope.TaskID, TaskOutcomeTrigger{})
			if before.Status == "succeeded" {
				t.Fatal("root falsely completed video")
			}
			v, r := publishFinalOutcome(t, f, g, declare)
			got := reconcileTask(t, f, g.Scope.TaskID, TaskOutcomeTrigger{})
			want := "running"
			if declare {
				want = "succeeded"
			}
			if got.Status != want {
				t.Fatal(got.Status, want)
			}
			if declare {
				a := NewWorkAssessments(f.transactions, f.service, axesConfig())
				output := readWorkOutput(t, f, v.ID)
				rejected, err := a.RecordMachineReview(ctx, f.wid, axesInput(v, output, media.MachineReviewStream, "rejected", "POLICY_REJECTED", 0))
				if err != nil {
					t.Fatal(err)
				}
				if out := reconcileTask(t, f, g.Scope.TaskID, TaskOutcomeTrigger{}); out.Status != "succeeded" {
					t.Fatal("review rewrote technical success")
				}
				if _, err = a.RecordMachineReview(ctx, f.wid, axesInput(v, output, media.MachineReviewStream, "passed", "POLICY_CONFIRMED", 1)); err != nil {
					t.Fatal(err)
				}
				if _, err = a.RecordAcceptance(ctx, f.session, f.wid, f.project, axesInput(v, output, media.AcceptanceStream, "accepted", "EXPLICIT_ACCEPTANCE", 0)); err != nil {
					t.Fatal(err)
				}
				for _, sample := range []struct {
					cutoff                     *time.Time
					passed, rejected, accepted int64
				}{{&rejected.RecordedAt, 0, 1, 0}, {nil, 1, 0, 1}} {
					var counts creation.TaskOutcomeCounts
					err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
						var err error
						counts, err = creationreadmodel.TaskQueries(tx).CountTaskOutcomes(ctx, f.wid, []creation.TaskCreationWindow{{
							From: f.now().Add(-24 * time.Hour), Before: f.now().Add(24 * time.Hour),
						}}, sample.cutoff, nil, creation.TaskFilters{TaskID: &g.Scope.TaskID})
						return err
					})
					if err != nil {
						t.Fatal(err)
					}
					raw, err := json.Marshal(counts)
					var result struct {
						VersionMetrics struct {
							Total         int64
							MachineReview struct{ Passed, Rejected int64 }
							ManualReview  struct{ Passed, Rejected int64 }
							Acceptance    struct{ Accepted int64 }
						}
					}
					if err != nil || json.Unmarshal(raw, &result) != nil || counts.Succeeded != 1 ||
						result.VersionMetrics.Total != 1 ||
						result.VersionMetrics.MachineReview.Passed != sample.passed ||
						result.VersionMetrics.MachineReview.Rejected != sample.rejected ||
						result.VersionMetrics.ManualReview.Passed+result.VersionMetrics.ManualReview.Rejected != 0 ||
						result.VersionMetrics.Acceptance.Accepted != sample.accepted {
						t.Fatalf("independent version metrics at %v: %s", sample.cutoff, raw)
					}
				}
			}
			if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error { return DeclareFinalTaskOutputTx(ctx, tx, r, v.ID) }); !errors.Is(e, workflow.ErrLeaseLost) {
				t.Fatal("committed result declared final after publication", e)
			}
		})
	}
}

func readWorkOutput(t *testing.T, f admissionFixture, id string) media.WorkOutput {
	t.Helper()
	v, e := f.service.ReadWorkVersion(context.Background(), f.session, f.wid, f.project, id)
	if e != nil || v.Output == nil {
		t.Fatal(e)
	}
	return *v.Output
}

func TestTaskOutcomeRejectsStatusOnlySQL(t *testing.T) {
	f, g := workVersionGraphFixture(t)
	if _, err := f.db.Exec(`UPDATE creation_video_tasks SET status='succeeded' WHERE id=$1`, g.Scope.TaskID); err == nil {
		t.Fatal("SQL invented success without transition event/outbox")
	}
}

func multiComposeOutcomeFixture(t *testing.T, extraNodes ...workflow.DAGNodeSpec) (admissionFixture, workflow.DAG) {
	t.Helper()
	f, q, _, _ := confirmationFixture(t)
	ctx := context.Background()
	if e := f.service.billing.Grant(ctx, f.session, f.wid, "multi-compose-grant", 100); e != nil {
		t.Fatal(e)
	}
	if e := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, q.ID, "multi-compose"); e != nil {
		t.Fatal(e)
	}
	j, found, e := workflowstore.NewLeases(f.transactions).Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if e != nil || !found {
		t.Fatal(found, e)
	}
	var g workflow.DAG
	if e := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		_, e := workflow.CompleteJobTx(ctx, workflowstore.New(tx), j.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, r workflow.JobResult) error {
			var e error
			g, e = workflow.InstallDAGTx(ctx, workflowstore.New(tx), r, workflow.DAGPlan{Nodes: append([]workflow.DAGNodeSpec{{Key: "compose", Kind: "compose", InputDigest: strings.Repeat("a", 64), SpecDigest: strings.Repeat("b", 64)}, {Key: "later", Kind: "compose", InputDigest: strings.Repeat("a", 64), SpecDigest: strings.Repeat("b", 64)}}, extraNodes...)})
			return e
		})
		return e
	}); e != nil {
		t.Fatal(e)
	}
	orderOutcomeComposeJobs(t, f)
	return f, g
}

func orderOutcomeComposeJobs(t *testing.T, f admissionFixture) {
	t.Helper()
	if _, e := f.db.Exec(`UPDATE workflow_jobs SET next_run_at=CASE WHEN job_key LIKE '%:compose' THEN clock_timestamp()-interval '2 seconds' ELSE clock_timestamp()-interval '1 second' END WHERE status='queued' AND kind='compose'`); e != nil {
		t.Fatal(e)
	}
}

func TestTaskOutcomeRecoveryCanSelectNewFinalVersionWithoutErasingOld(t *testing.T) {
	f, g := multiComposeOutcomeFixture(t)
	ctx := context.Background()
	first, _ := publishFinalOutcome(t, f, g, true)
	j := claimCompose(t, f)
	if _, e := workflowstore.NewLeases(f.transactions).Complete(ctx, j.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "failed"}); e != nil {
		t.Fatal(e)
	}
	if out := reconcileTask(t, f, g.Scope.TaskID, TaskOutcomeTrigger{}); out.Status != "failed" {
		t.Fatal(out)
	}
	if _, e := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, DAGRecoveryInput{GraphID: g.ID, ActionID: identity.NewID(), SourceCycle: 1}, func(context.Context, *sql.Tx, workflow.DAGReuseCandidate) (bool, error) { return false, nil }); e != nil {
		t.Fatal(e)
	}
	orderOutcomeComposeJobs(t, f)
	// Re-executed compose is a generic success; this cycle explicitly selects
	// the other final node/version instead of inheriting its previous selection.
	j = claimCompose(t, f)
	if _, e := workflowstore.NewLeases(f.transactions).Complete(ctx, j.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}); e != nil {
		t.Fatal(e)
	}
	second, _ := publishFinalOutcomeNode(t, f, g, "later", true)
	out := reconcileTask(t, f, g.Scope.TaskID, TaskOutcomeTrigger{})
	if out.Status != "succeeded" || out.Cycle != 2 || second.ID == first.ID {
		t.Fatal(out)
	}
	var declarations int
	if e := f.db.QueryRow(`SELECT count(*) FROM creation_task_final_outputs WHERE scope_id=$1`, g.RootJobID).Scan(&declarations); e != nil || declarations != 2 {
		t.Fatal("old declaration lost", declarations, e)
	}
}

func TestTaskOutcomePreviewCompletesAtConfirmationAndDraftDoesNotSupersede(t *testing.T) {
	f, q, a, _ := confirmationFixture(t)
	ctx := context.Background()
	q.ID = "preview-total"
	q.Quantity = "3"
	q.Scope = json.RawMessage(`{"kind":"marketing_total"}`)
	if _, e := f.service.CreateQuote(ctx, f.session, q); e != nil {
		t.Fatal(e)
	}
	if e := f.service.billing.Grant(ctx, f.session, f.wid, "preview-grant", 100); e != nil {
		t.Fatal(e)
	}
	if e := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, q.ID, "preview-confirm"); e != nil {
		t.Fatal(e)
	}
	leases := workflowstore.NewLeases(f.transactions)
	j, found, e := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if e != nil || !found {
		t.Fatal(found, e)
	}
	e = workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		_, e := workflow.CompleteJobTx(ctx, workflowstore.New(tx), j.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, r workflow.JobResult) error {
			_, e := workflow.InstallDAGTx(ctx, workflowstore.New(tx), r, workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "script", Kind: "local_fixture", InputDigest: strings.Repeat("a", 64), SpecDigest: strings.Repeat("b", 64)}}})
			return e
		})
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	finishDAGNode(t, f, claimDAGNode(t, leases), "succeeded")
	out := reconcileTask(t, f, a.VideoTaskID, TaskOutcomeTrigger{})
	if out.Status != "awaiting_confirmation" {
		t.Fatal(out)
	}
	var waitID string
	if e := f.db.QueryRow(`SELECT id::text FROM creation_task_waits WHERE workspace_id=$1 AND video_task_id=$2
 AND scope_id=$3 AND cycle=$4 AND task_revision=$5 AND kind='storyboard'`, f.wid, a.VideoTaskID, out.ScopeID, out.Cycle, out.Revision).Scan(&waitID); e != nil {
		t.Fatal("successful preview did not open the storyboard wait", e)
	}
	var nextIntent creation.StageIntent
	if e := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var e error
		nextIntent, e = f.creation.BeginNextConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, creation.IntentInput{ProjectRef: f.project, VideoTaskID: a.VideoTaskID, Stage: "production", Key: "unconfirmed-next"})
		return e
	}); e != nil {
		t.Fatal(e)
	}
	if again := reconcileTask(t, f, a.VideoTaskID, TaskOutcomeTrigger{}); again != out {
		t.Fatal("draft intent changed executing scope")
	}
	var waitCount int
	if e := f.db.QueryRow(`SELECT count(*) FROM creation_task_waits WHERE workspace_id=$1 AND video_task_id=$2 AND kind='storyboard'`, f.wid, a.VideoTaskID).Scan(&waitCount); e != nil || waitCount != 1 {
		t.Fatal("reconciliation created another storyboard wait", waitCount, e)
	}
	q.ID = "preview-next-production"
	q.ConfirmationID = nextIntent.ConfirmationID
	q.Quantity = "1"
	q.Scope = nil
	if _, e := f.service.CreateQuote(ctx, f.session, q); e != nil {
		t.Fatal(e)
	}
	if e := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, q.ID, "preview-next-confirm"); e != nil {
		t.Fatal("next confirmed scope rejected", e)
	}
	current := reconcileTask(t, f, a.VideoTaskID, TaskOutcomeTrigger{})
	if current.Status != "queued" || current.ScopeID == out.ScopeID {
		t.Fatal("new confirmation did not select its queued scope", current)
	}
	if e := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, "preview-total", "preview-confirm"); e != nil {
		t.Fatal("old confirmation receipt lost", e)
	}
	if again := reconcileTask(t, f, a.VideoTaskID, TaskOutcomeTrigger{}); again != current {
		t.Fatal("old confirmation replay reset current scope")
	}
}

func TestTaskOutcomeSourceInboxAndStateRollBackTogether(t *testing.T) {
	f, g := workVersionGraphFixture(t)
	ctx := context.Background()
	j := claimCompose(t, f)
	r, e := workflowstore.NewLeases(f.transactions).Complete(ctx, j.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "failed"})
	if e != nil {
		t.Fatal(e)
	}
	var source string
	if e := f.db.QueryRow(`SELECT id::text FROM workflow_outbox WHERE job_result_id=$1`, r.ID).Scan(&source); e != nil {
		t.Fatal(e)
	}
	var before creation.TaskOutcome
	if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var e error
		before, e = creationstore.New(tx, creationstore.References{}).ReadTaskOutcome(ctx, f.wid, g.Scope.TaskID)
		return e
	}); e != nil {
		t.Fatal(e)
	}
	if _, e := f.db.Exec(`CREATE FUNCTION fail_task_outbox() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'synthetic_task_outbox_failure'; END$$; CREATE TRIGGER task_outbox_fault BEFORE INSERT ON creation_task_outcome_outbox FOR EACH ROW EXECUTE FUNCTION fail_task_outbox()`); e != nil {
		t.Fatal(e)
	}
	e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, e := f.service.ReconcileTaskOutcomeTx(ctx, tx, f.wid, g.Scope.TaskID, TaskOutcomeTrigger{Kind: "job_result", ID: source})
		return e
	})
	if e == nil {
		t.Fatal("outbox fault committed status")
	}
	var after creation.TaskOutcome
	if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var e error
		after, e = creationstore.New(tx, creationstore.References{}).ReadTaskOutcome(ctx, f.wid, g.Scope.TaskID)
		return e
	}); e != nil || after != before {
		t.Fatal("status changed across rollback", e)
	}
	var count int
	if e := f.db.QueryRow(`SELECT count(*) FROM creation_task_outcome_inbox`).Scan(&count); e != nil || count != 0 {
		t.Fatal("failure consumed inbox", count, e)
	}
	if _, e := f.db.Exec(`DROP TRIGGER task_outbox_fault ON creation_task_outcome_outbox`); e != nil {
		t.Fatal(e)
	}
	out := reconcileTask(t, f, g.Scope.TaskID, TaskOutcomeTrigger{Kind: "job_result", ID: source})
	if out.Status != "failed" {
		t.Fatal(out)
	}
	if again := reconcileTask(t, f, g.Scope.TaskID, TaskOutcomeTrigger{Kind: "job_result", ID: source}); again != out {
		t.Fatal("duplicate source changed outcome")
	}
	var processed bool
	if e := f.db.QueryRow(`SELECT processed_at IS NOT NULL FROM workflow_outbox WHERE id=$1`, source).Scan(&processed); e != nil || processed {
		t.Fatal("task consumer stole shared outbox", e)
	}
}

func TestTaskOutcomeScopeFailureRollsBackConfirmationAndReservation(t *testing.T) {
	f, q, a, _ := confirmationFixture(t)
	ctx := context.Background()
	if e := f.service.billing.Grant(ctx, f.session, f.wid, "scope-fault-grant", 100); e != nil {
		t.Fatal(e)
	}
	if _, e := f.db.Exec(`CREATE FUNCTION fail_scope_outbox() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'synthetic_scope_outbox_failure'; END$$; CREATE TRIGGER scope_outbox_fault BEFORE INSERT ON creation_task_outcome_outbox FOR EACH ROW EXECUTE FUNCTION fail_scope_outbox()`); e != nil {
		t.Fatal(e)
	}
	if e := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, q.ID, "scope-fault-confirm"); e == nil {
		t.Fatal("scope failure left a successful confirmation")
	}
	var count int
	var status string
	if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_runs)+(SELECT count(*) FROM billing_reservations)+(SELECT count(*) FROM creation_task_execution_scopes)+(SELECT count(*) FROM creation_task_outcome_events),(SELECT status FROM creation_video_tasks WHERE id=$1)`, a.VideoTaskID).Scan(&count, &status); e != nil || count != 0 || status != "awaiting_confirmation" {
		t.Fatal("partial scope/confirmation persisted", count, status, e)
	}
	if _, e := f.db.Exec(`DROP TRIGGER scope_outbox_fault ON creation_task_outcome_outbox`); e != nil {
		t.Fatal(e)
	}
	if e := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, q.ID, "scope-fault-confirm"); e != nil {
		t.Fatal("original action could not recover", e)
	}
}

// A lifecycle fixture for recovery-policy tests. It seeds the complete event
// and outbox rather than weakening the database's status provenance guard.
// It does not claim that a real final composition or expiry was executed.
func seedTaskLifecycleStatus(t *testing.T, f admissionFixture, task, status string) {
	t.Helper()
	err := f.transactions.WithinTx(context.Background(), func(tx *sql.Tx) error {
		s := creationstore.New(tx, creationstore.References{})
		old, e := s.LockTaskOutcome(context.Background(), f.wid, task)
		if e != nil {
			return e
		}
		at, e := s.DBNow(context.Background())
		if e != nil {
			return e
		}
		next := old
		next.Status = status
		next.Revision++
		return s.AppendTaskOutcome(context.Background(), old, creation.TaskOutcomeEvent{ID: identity.NewID(), PreviousStatus: old.Status, TaskOutcome: next, RecordedAt: at})
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTaskOutcomeSupersededRunAndOldCycleCannotOverwriteCurrent(t *testing.T) {
	f, old := workVersionGraphFixture(t)
	ctx := context.Background()
	next := newWorkGraphForTask(t, f, old.Scope.TaskID, "outcome-next-intent")
	leases := workflowstore.NewLeases(f.transactions)
	oldJob := claimCompose(t, f) // deterministic discovery by the old graph ID below
	if oldJob.RunID != old.Scope.RunID {
		t.Fatal("fixture did not claim older root")
	}
	cutoff := jobTimingClock(t, f)
	var switchedAt time.Time
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		events, err := creationreadmodel.TaskQueries(tx).TaskTimingEvents(ctx, []creation.TaskTimingKey{{WorkspaceID: f.wid, TaskID: old.Scope.TaskID}}, cutoff, 100)
		for _, event := range events {
			if event.ScopeID == next.RootJobID {
				switchedAt = event.RecordedAt
				break
			}
		}
		return err
	}); err != nil || switchedAt.IsZero() {
		t.Fatal("scope switch not available to timing reader", err)
	}
	var oldLease workflow.JobTimingFact
	for _, fact := range readJobTimingFacts(t, f, oldJob.RunID, cutoff) {
		if fact.JobID == oldJob.JobID && fact.Kind == "claimed" {
			oldLease = fact
		}
	}
	if oldLease.Scope.RootJobID != old.RootJobID || oldLease.Scope.Cycle != old.CurrentCycle || !oldLease.At.After(switchedAt) {
		t.Fatal("late lease lost its original scope or timing", oldLease, switchedAt)
	}
	r, err := leases.Complete(ctx, oldJob.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "failed"})
	if err != nil {
		t.Fatal(err)
	}
	var event string
	if err := f.db.QueryRow(`SELECT id::text FROM workflow_outbox WHERE job_id=$1 AND kind='job_result'`, r.JobID).Scan(&event); err != nil {
		t.Fatal(err)
	}
	out := reconcileTask(t, f, next.Scope.TaskID, TaskOutcomeTrigger{Kind: "job_result", ID: event})
	if out.ScopeID != next.RootJobID || out.Status == "failed" {
		t.Fatal("superseded failure rewrote current", out)
	}
	var inbox string
	if err := f.db.QueryRow(`SELECT outcome FROM creation_task_outcome_inbox WHERE source_id=$1`, event).Scan(&inbox); err != nil || inbox != "stale" {
		t.Fatal(inbox, err)
	}
	// Completing the active range with a failed job must now fail the task.
	job := claimCompose(t, f)
	if job.RunID != next.Scope.RunID {
		t.Fatal("wrong active job")
	}
	if _, err := leases.Complete(ctx, job.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	failed := reconcileTask(t, f, next.Scope.TaskID, TaskOutcomeTrigger{})
	if failed.Status != "failed" || failed.Cycle != 1 {
		t.Fatal(failed)
	}
	var oldEvent string
	if err := f.db.QueryRow(`SELECT id::text FROM workflow_outbox WHERE job_id=$1 AND kind='job_result'`, job.JobID).Scan(&oldEvent); err != nil {
		t.Fatal(err)
	}
	if _, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, DAGRecoveryInput{GraphID: next.ID, ActionID: identity.NewID(), SourceCycle: 1}, func(context.Context, *sql.Tx, workflow.DAGReuseCandidate) (bool, error) { return false, nil }); err != nil {
		t.Fatal(err)
	}
	recovered := reconcileTask(t, f, next.Scope.TaskID, TaskOutcomeTrigger{Kind: "job_result", ID: oldEvent})
	if recovered.Status == "failed" || recovered.Cycle != 2 {
		t.Fatal("old cycle rewrote recovery", recovered)
	}
	if _, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, DAGRecoveryInput{GraphID: old.ID, ActionID: identity.NewID(), SourceCycle: 1}, func(context.Context, *sql.Tx, workflow.DAGReuseCandidate) (bool, error) { return false, nil }); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("superseded range recovered", err)
	}
}
