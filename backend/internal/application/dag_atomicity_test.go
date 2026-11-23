package application

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"github.com/jackc/pgx/v5/pgconn"
)

func dagSnapshot(t *testing.T, f admissionFixture) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, table := range []string{"workflow_jobs", "workflow_job_results", "workflow_job_timing_events", "workflow_outbox", "workflow_dags", "workflow_dag_nodes", "workflow_dag_edges", "workflow_dag_cycles", "workflow_dag_cycle_nodes", "workflow_dag_checkpoints", "workflow_dag_dependency_closures", "workflow_dag_inbox", "workflow_dag_outbox", "workflow_dag_recoveries", "creation_video_tasks", "billing_units", "billing_wallets", "billing_ledger"} {
		var raw string
		if err := f.db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY to_jsonb(x)::text),'[]')::text FROM ` + table + ` x`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		out[table] = raw
	}
	return out
}

func TestDAGInstallWriteFailuresRollbackRootResultAndAllChildren(t *testing.T) {
	for _, table := range []string{"workflow_dags", "workflow_dag_nodes", "workflow_dag_edges", "workflow_dag_cycles", "workflow_dag_cycle_nodes", "workflow_dag_outbox"} {
		t.Run(table, func(t *testing.T) {
			f, leases := leasedJobFixture(t)
			ctx := context.Background()
			root, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
			if err != nil || !found {
				t.Fatal(found, err)
			}
			before := dagSnapshot(t, f)
			rejectDAGWrite(t, f, table, "INSERT", false)
			h := strings.Repeat("a", 64)
			plan := workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "a", Kind: "local_fixture", InputDigest: h, SpecDigest: h}, {Key: "b", Kind: "local_fixture", InputDigest: h, SpecDigest: h, Parents: []string{"a"}}}}
			err = workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
				store := workflowstore.New(tx)
				_, err := workflow.CompleteJobTx(ctx, store, root.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, r workflow.JobResult) error {
					_, err := workflow.InstallDAGTx(ctx, store, r, plan)
					return err
				})
				return err
			})
			requireDAGWriteFailure(t, err)
			after := dagSnapshot(t, f)
			for name, old := range before {
				if after[name] != old {
					t.Fatalf("installation failure changed %s", name)
				}
			}
		})
	}
}
func rejectDAGWrite(t *testing.T, f admissionFixture, table, operation string, deferred bool) {
	t.Helper()
	trigger := "CREATE TRIGGER dag_write_failure BEFORE " + operation + " ON " + table + " FOR EACH ROW EXECUTE FUNCTION dag_write_failure()"
	if deferred {
		trigger = "CREATE CONSTRAINT TRIGGER dag_write_failure AFTER INSERT ON " + table + " DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION dag_write_failure()"
	}
	if _, err := f.db.Exec(`CREATE FUNCTION dag_write_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'SYNTHETIC_DAG_WRITE_FAILURE'; END $$;` + trigger); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := f.db.Exec(`DROP FUNCTION dag_write_failure() CASCADE`); err != nil {
			t.Error(err)
		}
	})
}
func requireDAGWriteFailure(t *testing.T, err error) {
	t.Helper()
	var p *pgconn.PgError
	if !errors.As(err, &p) || p.Code != "P0001" || p.Message != "SYNTHETIC_DAG_WRITE_FAILURE" {
		t.Fatal("did not reach injected DAG failure", err)
	}
}
func TestDAGRecoveryWriteAndCommitFailuresRollBackWholeCycle(t *testing.T) {
	for _, point := range []struct {
		table, operation string
		deferred         bool
	}{{"workflow_dag_cycles", "INSERT", false}, {"workflow_jobs", "INSERT", false}, {"workflow_dag_cycle_nodes", "INSERT", false}, {"workflow_dag_recoveries", "INSERT", false}, {"workflow_dags", "UPDATE", false}, {"workflow_dag_outbox", "INSERT", false}, {"workflow_dag_recoveries", "INSERT", true}} {
		t.Run(fmt.Sprintf("%s_%v", point.table, point.deferred), func(t *testing.T) {
			f, _, g, _, _, _ := failedDAGFixture(t)
			before := dagSnapshot(t, f)
			rejectDAGWrite(t, f, point.table, point.operation, point.deferred)
			out, err := f.dagRecovery().RecoverMerchant(context.Background(), f.transactions, f.session, f.wid, DAGRecoveryInput{GraphID: g.ID, ActionID: identity.NewID(), SourceCycle: 1}, reusableLocalCheckpoint)
			requireDAGWriteFailure(t, err)
			if out != (workflow.DAGRecoveryReceipt{}) {
				t.Fatal("failed commit returned a recovery receipt")
			}
			after := dagSnapshot(t, f)
			for table, old := range before {
				if after[table] != old {
					t.Fatalf("rejected recovery changed %s", table)
				}
			}
		})
	}
}
func TestDAGInboxFailureRollsBackAdvancementAndAllowsOriginalEventRetry(t *testing.T) {
	f, leases, g := dagFixture(t)
	ctx := context.Background()
	j := claimDAGNode(t, leases)
	r := finishDAGNode(t, f, j, "succeeded")
	var event string
	if err := f.db.QueryRow(`SELECT id::text FROM workflow_outbox WHERE job_result_id=$1`, r.ID).Scan(&event); err != nil {
		t.Fatal(err)
	}
	before := dagSnapshot(t, f)
	rejectDAGWrite(t, f, "workflow_dag_inbox", "INSERT", false)
	err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, err := workflow.ConsumeDAGEventTx(ctx, workflowstore.New(tx), f.wid, event)
		return err
	})
	requireDAGWriteFailure(t, err)
	after := dagSnapshot(t, f)
	for table, old := range before {
		if after[table] != old {
			t.Fatalf("inbox failure changed %s", table)
		}
	}
	if _, err := f.db.Exec(`DROP TRIGGER dag_write_failure ON workflow_dag_inbox`); err != nil {
		t.Fatal(err)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, err := workflow.ConsumeDAGEventTx(ctx, workflowstore.New(tx), f.wid, event)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var revision int
	if err := f.db.QueryRow(`SELECT revision FROM workflow_dags WHERE id=$1`, g.ID).Scan(&revision); err != nil || revision != 2 {
		t.Fatal("retry did not advance exactly once", revision, err)
	}
}
func TestDAGConcurrentEventDeliveryIsSerializedAtScope(t *testing.T) {
	f, leases, _ := dagFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	r := finishDAGNode(t, f, claimDAGNode(t, leases), "succeeded")
	var event string
	if err := f.db.QueryRow(`SELECT id::text FROM workflow_outbox WHERE job_result_id=$1`, r.ID).Scan(&event); err != nil {
		t.Fatal(err)
	}
	release, wait := pauseVariantInsert(t, f, "workflow_dag_inbox", "true")
	done := make(chan error, 2)
	consume := func() {
		done <- f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			_, err := workflow.ConsumeDAGEventTx(ctx, workflowstore.New(tx), f.wid, event)
			return err
		})
	}
	go consume()
	wait(ctx, 1)
	go consume()
	wait(ctx, 2)
	release()
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	var inbox, outbox int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_dag_inbox),(SELECT count(*) FROM workflow_dag_outbox)`).Scan(&inbox, &outbox); err != nil || inbox != 1 || outbox != 2 {
		t.Fatal("concurrent event duplicated projection or receipt", inbox, outbox, err)
	}
}
func TestDAGConcurrentRecoveryHasOneNewCycle(t *testing.T) {
	for _, sameAction := range []bool{true, false} {
		t.Run(fmt.Sprint(sameAction), func(t *testing.T) {
			f, _, g, _, _, _ := failedDAGFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			first := workflow.DAGRecoveryRequest{WorkspaceID: f.wid, GraphID: g.ID, ActionID: identity.NewID(), ActorID: f.session.UserID, SourceCycle: 1}
			second := first
			if !sameAction {
				second.ActionID = identity.NewID()
			}
			release, wait := pauseVariantInsert(t, f, "workflow_dag_recoveries", "true")
			done := make(chan error, 2)
			// Authorization/policy is tested through Service elsewhere. These raw
			// transactions must compete at the scope, not upstream user/space locks.
			recover := func(in workflow.DAGRecoveryRequest) {
				done <- f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
					_, err := workflow.RecoverDAGTx(ctx, workflowstore.New(tx), in, workflow.DAGRecoveryChecks{Authorize: func(_ context.Context, scope workflow.DAGScope) error {
						if scope.WorkspaceID != f.wid || scope.ProjectID != f.project {
							return identity.ErrForbidden
						}
						return nil
					}, Reusable: func(ctx context.Context, c workflow.DAGReuseCandidate) (bool, error) {
						return reusableLocalCheckpoint(ctx, tx, c)
					}})
					return err
				})
			}
			go recover(first)
			wait(ctx, 1)
			go recover(second)
			wait(ctx, 2)
			release()
			errorsSeen := []error{<-done, <-done}
			success, conflicts := 0, 0
			for _, err := range errorsSeen {
				if err == nil {
					success++
				} else if errors.Is(err, identity.ErrConflict) {
					conflicts++
				} else {
					t.Fatal(err)
				}
			}
			if sameAction && success != 2 || !sameAction && (success != 1 || conflicts != 1) {
				t.Fatal("competing recovery did not keep one current cycle", success, conflicts)
			}
			var cycle, receipts int
			if err := f.db.QueryRow(`SELECT current_cycle,(SELECT count(*) FROM workflow_dag_recoveries) FROM workflow_dags WHERE id=$1`, g.ID).Scan(&cycle, &receipts); err != nil || cycle != 2 || receipts != 1 {
				t.Fatal(cycle, receipts, err)
			}
		})
	}
}
