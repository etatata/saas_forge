package application

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestDAGCheckpointCannotBindAnotherNodeToSuccessfulJob(t *testing.T) {
	f, leases, g := dagFixture(t)
	j := claimDAGNode(t, leases)
	ctx := context.Background()
	err := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		store := workflowstore.New(tx)
		_, err := workflow.CompleteJobTx(ctx, store, j.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, r workflow.JobResult) error {
			h := strings.Repeat("a", 64)
			return store.InsertDAGCheckpoint(ctx, workflow.DAGCheckpointOrigin{Graph: g, Cycle: 1, Node: workflow.DAGNodeSpec{Key: "shot", Kind: "local_fixture", InputDigest: h, SpecDigest: h}}, r, workflow.DAGCheckpoint{ResultID: r.ID, InputDigest: h, SpecDigest: h, OutputDigest: strings.Repeat("b", 64)}, r.CreatedAt)
		})
		return err
	})
	var p *pgconn.PgError
	if !errors.As(err, &p) || p.Code != "23503" {
		t.Fatal("checkpoint was allowed to name another node's job", err)
	}
}

func TestDAGPublishedScopeAndRecoveryCannotBeForged(t *testing.T) {
	f, _, g := dagFixture(t)
	for _, q := range []string{
		`INSERT INTO workflow_dag_nodes(workspace_id,graph_id,node_key,kind,input_digest,spec_digest) VALUES($1,$2,'late','local_fixture',repeat('a',64),repeat('a',64))`,
		`INSERT INTO workflow_dag_edges(workspace_id,graph_id,node_key,upstream_key) VALUES($1,$2,'compose','frame')`,
		`UPDATE workflow_dag_nodes SET input_digest=repeat('b',64) WHERE workspace_id=$1 AND graph_id=$2 AND node_key='frame'`,
		`DELETE FROM workflow_dag_edges WHERE workspace_id=$1 AND graph_id=$2`,
		`UPDATE workflow_dags SET current_cycle=2,revision=revision+1 WHERE workspace_id=$1 AND id=$2`,
		`UPDATE workflow_dag_cycles SET status='succeeded' WHERE workspace_id=$1 AND graph_id=$2 AND cycle=1`,
	} {
		_, err := f.db.Exec(q, f.wid, g.ID)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "P0001" {
			t.Fatal("scope identity/closure guard was bypassed", q, err)
		}
	}
	id := identity.NewID()
	_, err := f.db.Exec(`INSERT INTO workflow_jobs(id,workspace_id,run_id,job_key,kind,created_at,next_run_at) VALUES($1,$2,$3,$4,'local_fixture',clock_timestamp(),clock_timestamp())`, id, f.wid, g.Scope.RunID, "dag:"+g.ID+":1:orphan")
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "P0001" || pg.Message != "WORKFLOW_DAG_NODE_IDENTITY" {
		t.Fatal("orphan DAG job committed", err)
	}
}
