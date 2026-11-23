package application

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func (f admissionFixture) dagRecovery() *DAGRecovery {
	return NewDAGRecovery(f.creation, f.service.assets, f.service.admissionReferences, f.service.now)
}

func failedDAGFixture(t *testing.T) (admissionFixture, *workflow.Leases, workflow.DAG, string, string, string) {
	t.Helper()
	f, leases, g := dagFixture(t)
	ctx := context.Background()
	frame := claimDAGNode(t, leases)
	finishDAGNode(t, f, frame, "succeeded")
	reconcile := func() {
		t.Helper()
		if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			_, err := workflow.ReconcileDAGTx(ctx, workflowstore.New(tx), f.wid, g.ID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	reconcile()
	shot := claimDAGNode(t, leases)
	result := finishDAGNode(t, f, shot, "failed")
	reconcile()
	var event string
	if err := f.db.QueryRow(`SELECT id::text FROM workflow_outbox WHERE job_result_id=$1`, result.ID).Scan(&event); err != nil {
		t.Fatal(err)
	}
	return f, leases, g, frame.JobID, shot.JobID, event
}
func reusableLocalCheckpoint(ctx context.Context, tx *sql.Tx, c workflow.DAGReuseCandidate) (bool, error) {
	stored, found, err := workflowstore.New(tx).FindDAGCheckpoint(ctx, c.Scope.WorkspaceID, c.Checkpoint.ResultID)
	return found && stored == c.Checkpoint && stored.OutputDigest == strings.Repeat("b", 64), err
}
func TestDAGRecoveryReusesExactSuccessAndIgnoresOldCycleEvents(t *testing.T) {
	f, leases, g, frame, oldShot, event := failedDAGFixture(t)
	ctx := context.Background()
	// Aggregate the real failed cycle before authorized recovery.
	if out := reconcileTask(t, f, g.Scope.TaskID, TaskOutcomeTrigger{}); out.Status != "failed" {
		t.Fatal("source DAG did not fail the task", out)
	}
	in := DAGRecoveryInput{GraphID: g.ID, ActionID: identity.NewID(), SourceCycle: 1}
	first, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, in, reusableLocalCheckpoint)
	if err != nil || first.TargetCycle != 2 {
		t.Fatal("DAG recovery failed", first, err)
	}
	again, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, in, reusableLocalCheckpoint)
	if err != nil || again != first {
		t.Fatal("replay created another recovery", again, err)
	}
	var reused, newShot, composeState string
	var jobs, tasks, attempts int
	if err := f.db.QueryRow(`SELECT (SELECT job_id::text FROM workflow_dag_cycle_nodes WHERE graph_id=$1 AND cycle=2 AND node_key='frame'),(SELECT job_id::text FROM workflow_dag_cycle_nodes WHERE graph_id=$1 AND cycle=2 AND node_key='shot'),(SELECT state FROM workflow_dag_cycle_nodes WHERE graph_id=$1 AND cycle=2 AND node_key='compose'),(SELECT count(*) FROM workflow_jobs),(SELECT count(*) FROM creation_video_tasks),(SELECT count(*) FROM ai_attempts)`, g.ID).Scan(&reused, &newShot, &composeState, &jobs, &tasks, &attempts); err != nil {
		t.Fatal(err)
	}
	if reused != frame || newShot == oldShot || composeState != "blocked" || jobs != 6 || tasks != 1 || attempts != 0 {
		t.Fatal("recovery copied successes, changed task denominator or released dependencies", reused, newShot, composeState, jobs, tasks, attempts)
	}
	var revision int64
	if err := f.db.QueryRow(`SELECT revision FROM workflow_dags WHERE id=$1`, g.ID).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		outcome, err := workflow.ConsumeDAGEventTx(ctx, workflowstore.New(tx), f.wid, event)
		if err == nil && outcome != "stale" {
			t.Fatal("old event was applied", outcome)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var after int64
	if err := f.db.QueryRow(`SELECT revision FROM workflow_dags WHERE id=$1`, g.ID).Scan(&after); err != nil || after != revision {
		t.Fatal("old result advanced the new cycle", after, revision, err)
	}
	j := claimDAGNode(t, leases)
	if j.JobID != newShot || j.Fence != 1 {
		t.Fatal("recovery resurrected old job/fence", j.JobID, j.Fence)
	}
}
func TestDAGRecoveryRechecksPolicyEvenForExactReplay(t *testing.T) {
	for _, scenario := range []string{"restricted", "license", "session_revoked", "project_changed", "active_cycle"} {
		t.Run(scenario, func(t *testing.T) {
			f, _, g, _, _, _ := failedDAGFixture(t)
			ctx := context.Background()
			in := DAGRecoveryInput{GraphID: g.ID, ActionID: identity.NewID(), SourceCycle: 1}
			if _, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, in, reusableLocalCheckpoint); err != nil {
				t.Fatal(err)
			}
			want := identity.ErrConflict
			reuse := DAGReuseCheck(reusableLocalCheckpoint)
			switch scenario {
			case "restricted":
				if _, err := f.db.Exec(`UPDATE workspaces SET restricted_at=$1,restriction_reason='synthetic recovery restriction',restricted_by=(SELECT id FROM admin_users ORDER BY id LIMIT 1) WHERE id=$2`, f.now(), f.wid); err != nil {
					t.Fatal(err)
				}
				want = identity.ErrWorkspaceRestricted
			case "license":
				if _, err := f.db.Exec(`INSERT INTO project_license_requirements(workspace_id,project_id,subject_type,subject_id,purpose,region,created_by,created_at) VALUES($1,$2,'file',$3,'marketing','CN',$4,$5)`, f.wid, f.project, identity.NewID(), f.session.UserID, f.now()); err != nil {
					t.Fatal(err)
				}
				want = assets.ErrLicenseCheckRequired
			case "session_revoked":
				if _, err := f.db.Exec(`UPDATE merchant_sessions SET revoked_at=$1 WHERE user_id=$2`, f.now(), f.session.UserID); err != nil {
					t.Fatal(err)
				}
				want = identity.ErrUnauthenticated
			case "project_changed":
				if _, err := f.db.Exec(`UPDATE projects SET revision=revision+1 WHERE id=$1`, f.project); err != nil {
					t.Fatal(err)
				}
			case "active_cycle":
				in.ActionID = identity.NewID()
				in.SourceCycle = 2
			}
			var before string
			if err := f.db.QueryRow(`SELECT jsonb_build_object('head',(SELECT to_jsonb(g) FROM workflow_dags g WHERE id=$1),'receipts',(SELECT jsonb_agg(to_jsonb(r)) FROM workflow_dag_recoveries r))::text`, g.ID).Scan(&before); err != nil {
				t.Fatal(err)
			}
			_, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, in, reuse)
			if scenario == "active_cycle" {
				if !errors.Is(err, identity.ErrConflict) {
					t.Fatal("active cycle recovered before termination", err)
				}
			} else if !errors.Is(err, want) {
				t.Fatal("replay bypassed current policy", err)
			}
			var after string
			if err := f.db.QueryRow(`SELECT jsonb_build_object('head',(SELECT to_jsonb(g) FROM workflow_dags g WHERE id=$1),'receipts',(SELECT jsonb_agg(to_jsonb(r)) FROM workflow_dag_recoveries r))::text`, g.ID).Scan(&after); err != nil || after != before {
				t.Fatal("rejected recovery changed scope or receipts", err)
			}
		})
	}
}

func TestDAGRecoveryDoesNotHideCheckpointValidationFailureAsRegeneration(t *testing.T) {
	f, _, g, _, _, _ := failedDAGFixture(t)
	ctx := context.Background()
	want := errors.New("synthetic checkpoint validator unavailable")
	_, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, DAGRecoveryInput{GraphID: g.ID, ActionID: identity.NewID(), SourceCycle: 1}, func(context.Context, *sql.Tx, workflow.DAGReuseCandidate) (bool, error) { return false, want })
	if !errors.Is(err, want) {
		t.Fatal("validator failure was hidden or automatically regenerated", err)
	}
	var cycle, receipts, jobs int
	if err := f.db.QueryRow(`SELECT current_cycle,(SELECT count(*) FROM workflow_dag_recoveries),(SELECT count(*) FROM workflow_jobs) FROM workflow_dags WHERE id=$1`, g.ID).Scan(&cycle, &receipts, &jobs); err != nil || cycle != 1 || receipts != 0 || jobs != 4 {
		t.Fatal("rejected recovery changed its execution scope", cycle, receipts, jobs, err)
	}
}

func TestDAGRecoveryInvalidAncestorAlsoInvalidatesSuccessfulDescendant(t *testing.T) {
	h := strings.Repeat("a", 64)
	p := workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "frame", Kind: "local_fixture", InputDigest: h, SpecDigest: h}, {Key: "independent", Kind: "local_fixture", InputDigest: h, SpecDigest: h}, {Key: "shot", Kind: "local_fixture", InputDigest: h, SpecDigest: h, Parents: []string{"frame"}}}}
	f, leases, g := dagFixture(t, p)
	ctx := context.Background()
	var independent string
	if err := f.db.QueryRow(`SELECT job_id::text FROM workflow_dag_cycle_nodes WHERE graph_id=$1 AND node_key='independent'`, g.ID).Scan(&independent); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE workflow_jobs SET next_run_at=clock_timestamp()+interval '1 hour' WHERE id=$1`, independent); err != nil {
		t.Fatal(err)
	}
	reconcile := func() {
		t.Helper()
		if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			_, err := workflow.ReconcileDAGTx(ctx, workflowstore.New(tx), f.wid, g.ID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	frame := claimDAGNode(t, leases)
	finishDAGNode(t, f, frame, "succeeded")
	reconcile()
	shot := claimDAGNode(t, leases)
	finishDAGNode(t, f, shot, "succeeded")
	reconcile()
	if _, err := f.db.Exec(`UPDATE workflow_jobs SET next_run_at=clock_timestamp() WHERE id=$1`, independent); err != nil {
		t.Fatal(err)
	}
	finishDAGNode(t, f, claimDAGNode(t, leases), "failed")
	reconcile()
	_, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, DAGRecoveryInput{GraphID: g.ID, ActionID: identity.NewID(), SourceCycle: 1}, func(ctx context.Context, tx *sql.Tx, c workflow.DAGReuseCandidate) (bool, error) {
		if c.Node.Key == "frame" {
			return false, nil
		}
		return reusableLocalCheckpoint(ctx, tx, c)
	})
	if err != nil {
		t.Fatal(err)
	}
	var nextFrame, nextShot, state string
	var reused int
	if err := f.db.QueryRow(`SELECT (SELECT job_id::text FROM workflow_dag_cycle_nodes WHERE graph_id=$1 AND cycle=2 AND node_key='frame'),(SELECT job_id::text FROM workflow_dag_cycle_nodes WHERE graph_id=$1 AND cycle=2 AND node_key='shot'),(SELECT state FROM workflow_dag_cycle_nodes WHERE graph_id=$1 AND cycle=2 AND node_key='shot'),(SELECT count(*) FROM workflow_dag_cycle_nodes WHERE graph_id=$1 AND cycle=2 AND reused_result_id IS NOT NULL)`, g.ID).Scan(&nextFrame, &nextShot, &state, &reused); err != nil || nextFrame == frame.JobID || nextShot == shot.JobID || state != "blocked" || reused != 0 {
		t.Fatal("descendant reused output from an invalid ancestor", state, reused, err)
	}
}
