package application

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func dagFixture(t *testing.T, custom ...workflow.DAGPlan) (admissionFixture, *workflow.Leases, workflow.DAG) {
	t.Helper()
	f, leases := leasedJobFixture(t)
	ctx := context.Background()
	root, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	h := strings.Repeat("a", 64)
	plan := workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "frame", Kind: "local_fixture", InputDigest: h, SpecDigest: h}, {Key: "shot", Kind: "local_fixture", InputDigest: h, SpecDigest: h, Parents: []string{"frame"}}, {Key: "compose", Kind: "local_fixture", InputDigest: h, SpecDigest: h, Parents: []string{"shot"}}}}
	if len(custom) == 1 {
		plan = custom[0]
	} else if len(custom) > 1 {
		t.Fatal("one fixture plan expected")
	}
	var graph workflow.DAG
	err = workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		store := workflowstore.New(tx)
		_, err := workflow.CompleteJobTx(ctx, store, root.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, r workflow.JobResult) error {
			var err error
			graph, err = workflow.InstallDAGTx(ctx, store, r, plan)
			return err
		})
		return err
	})
	if err != nil {
		t.Fatal("DAG installation", err)
	}
	return f, leases, graph
}

func TestDAGCannotBackfillGraphOrCheckpointAfterResultCommit(t *testing.T) {
	t.Run("graph", func(t *testing.T) {
		f, leases := leasedJobFixture(t)
		ctx := context.Background()
		j, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
		if err != nil || !found {
			t.Fatal(found, err)
		}
		r, err := leases.Complete(ctx, j.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"})
		if err != nil {
			t.Fatal(err)
		}
		h := strings.Repeat("a", 64)
		err = workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
			_, err := workflow.InstallDAGTx(ctx, workflowstore.New(tx), r, workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "late", Kind: "local_fixture", InputDigest: h, SpecDigest: h}}})
			return err
		})
		if !errors.Is(err, workflow.ErrLeaseLost) {
			t.Fatal("a committed generic result acquired a fabricated graph later", err)
		}
	})
	t.Run("checkpoint", func(t *testing.T) {
		f, leases, _ := dagFixture(t)
		ctx := context.Background()
		j := claimDAGNode(t, leases)
		r, err := leases.Complete(ctx, j.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"})
		if err != nil {
			t.Fatal(err)
		}
		err = workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
			return workflow.SaveDAGCheckpointTx(ctx, workflowstore.New(tx), r, strings.Repeat("b", 64))
		})
		if !errors.Is(err, workflow.ErrLeaseLost) {
			t.Fatal("a committed result acquired an unverified checkpoint later", err)
		}
	})
}
func finishDAGNode(t *testing.T, f admissionFixture, j workflow.LeasedJob, status string) workflow.JobResult {
	t.Helper()
	var result workflow.JobResult
	err := workflowstore.WithinLeaseTx(context.Background(), f.transactions, func(tx *sql.Tx) error {
		store := workflowstore.New(tx)
		var err error
		result, err = workflow.CompleteJobTx(context.Background(), store, j.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: status}, func(ctx context.Context, r workflow.JobResult) error {
			if status == "succeeded" {
				return workflow.SaveDAGCheckpointTx(ctx, store, r, strings.Repeat("b", 64))
			}
			return nil
		})
		return err
	})
	if err != nil {
		t.Fatal("DAG node result", err)
	}
	return result
}
func claimDAGNode(t *testing.T, leases *workflow.Leases) workflow.LeasedJob {
	t.Helper()
	j, found, err := leases.Claim(context.Background(), identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "local_fixture"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal("DAG node not claimable", found, err)
	}
	return j
}
func TestDAGBlocksUnmetDependenciesAndRecoversLostProgressEvents(t *testing.T) {
	f, leases, g := dagFixture(t)
	ctx := context.Background()
	var frame string
	if err := f.db.QueryRow(`SELECT job_id::text FROM workflow_dag_cycle_nodes WHERE graph_id=$1 AND node_key='frame'`, g.ID).Scan(&frame); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE workflow_jobs SET next_run_at=clock_timestamp()+interval '1 hour' WHERE id=$1`, frame); err != nil {
		t.Fatal(err)
	}
	if j, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "local_fixture"}}, 30*time.Second); err != nil || found {
		t.Fatal("blocked descendant was leased while its parent was unavailable", j, found, err)
	}
	if _, err := f.db.Exec(`UPDATE workflow_jobs SET next_run_at=clock_timestamp() WHERE id=$1`, frame); err != nil {
		t.Fatal(err)
	}
	j := claimDAGNode(t, leases)
	if j.JobID != frame {
		t.Fatal("claimed child before root")
	}
	result := finishDAGNode(t, f, j, "succeeded")
	var event string
	if err := f.db.QueryRow(`SELECT id::text FROM workflow_outbox WHERE job_result_id=$1`, result.ID).Scan(&event); err != nil {
		t.Fatal(err)
	}
	// Another consumer's legacy progress marker must not hide this event from
	// the DAG consumer, which owns its separate inbox.
	if _, err := f.db.Exec(`UPDATE workflow_outbox SET processed_at=clock_timestamp() WHERE id=$1`, event); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			outcome, err := workflow.ConsumeDAGEventTx(ctx, workflowstore.New(tx), f.wid, event)
			if err == nil && outcome != "applied" {
				t.Fatal(outcome)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	var inbox, outbox int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_dag_inbox),(SELECT count(*) FROM workflow_dag_outbox)`).Scan(&inbox, &outbox); err != nil || inbox != 1 || outbox != 2 {
		t.Fatal("event replay duplicated advancement", inbox, outbox, err)
	}
	j = claimDAGNode(t, leases)
	finishDAGNode(t, f, j, "failed")
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := workflowstore.New(tx)
		events, err := store.PendingDAGEvents(ctx, 100)
		if err != nil {
			return err
		}
		if len(events) != 1 {
			t.Fatal("pending discovery lost the omitted event", len(events))
		}
		scopes, err := store.DAGScopesForSweep(ctx, "", 100)
		if err == nil && (len(scopes) != 1 || scopes[0].ID != g.ID) {
			t.Fatal("sweep discovery lost the active scope")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// Deliberately omit the result event. Sweeping must use committed facts.
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, err := workflow.ReconcileDAGTx(ctx, workflowstore.New(tx), f.wid, g.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var state, jobState, reason, cycle string
	var fence int64
	if err := f.db.QueryRow(`SELECT n.state,j.status,j.fence,c.reason_code,y.status FROM workflow_dag_cycle_nodes n JOIN workflow_jobs j ON j.id=n.job_id JOIN workflow_dag_dependency_closures c ON c.workspace_id=n.workspace_id AND c.graph_id=n.graph_id AND c.cycle=n.cycle AND c.node_key=n.node_key JOIN workflow_dag_cycles y ON y.workspace_id=n.workspace_id AND y.graph_id=n.graph_id AND y.cycle=n.cycle WHERE n.graph_id=$1 AND n.node_key='compose'`, g.ID).Scan(&state, &jobState, &fence, &reason, &cycle); err != nil {
		t.Fatal(err)
	}
	if state != "dependency_failed" || jobState != state || fence != 0 || reason != "UPSTREAM_UNAVAILABLE" || cycle != "failed" {
		t.Fatal("unreachable descendant not closed with dependency evidence", state, jobState, fence, reason, cycle)
	}
	var globallyProcessed int
	if err := f.db.QueryRow(`SELECT count(*) FROM workflow_outbox WHERE processed_at IS NOT NULL`).Scan(&globallyProcessed); err != nil || globallyProcessed != 1 {
		t.Fatal("DAG stole another consumer's shared outbox progress", globallyProcessed, err)
	}
}
