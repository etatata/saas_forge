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
	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"github.com/jackc/pgx/v5/pgconn"
)

type workerReadCommitFailure struct{ db *sql.DB }

func (w workerReadCommitFailure) WithinTx(ctx context.Context, fn func(*sql.Tx) error) error {
	return database.WithinTx(ctx, w.db, func(tx *sql.Tx) error {
		if err := fn(tx); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO worker_read_commit_probe DEFAULT VALUES`)
		return err
	})
}

func TestWorkflowExecutionReadCommitFailureAndWrongKeyReturnNoPrivateInput(t *testing.T) {
	f, leases := leasedJobFixture(t)
	ctx := context.Background()
	j, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 10*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	if _, err := f.db.Exec(`CREATE TABLE worker_read_commit_probe(id integer GENERATED ALWAYS AS IDENTITY);CREATE FUNCTION worker_read_commit_failure() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'SYNTHETIC_WORKER_READ_COMMIT';END$$;CREATE CONSTRAINT TRIGGER worker_read_commit_failure AFTER INSERT ON worker_read_commit_probe DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION worker_read_commit_failure()`); err != nil {
		t.Fatal(err)
	}
	b := NewWorkflowExecutionBackend(workerReadCommitFailure{db: f.db}, f.creation)
	out, err := b.Load(ctx, j)
	var pgerr *pgconn.PgError
	if !errors.As(err, &pgerr) || pgerr.Message != "SYNTHETIC_WORKER_READ_COMMIT" || out.Request.Prompt != "" || out.Job.JobID != "" {
		t.Fatal("read escaped a rejected COMMIT", err)
	}
	wrong, err := creation.New(nil, nil).WithInputConfig([]byte(strings.Repeat("X", 32)), creation.InputPorts{})
	if err != nil {
		t.Fatal(err)
	}
	out, err = NewWorkflowExecutionBackend(f.transactions, wrong).Load(ctx, j)
	if !errors.Is(err, creation.ErrUnavailable) || out.Request.Prompt != "" || out.Job.JobID != "" {
		t.Fatal("decryption failure exposed source or identity", err)
	}
}

func TestWorkflowExecutionInputLockWaitPastLeaseDoesNotExposeSource(t *testing.T) {
	f, leases := leasedJobFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	j, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 300*time.Millisecond)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	blocker, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback()
	if _, err := blocker.ExecContext(ctx, `LOCK TABLE creation_request_bodies IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	var pid int
	if err := blocker.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	type response struct {
		in  WorkflowStageInput
		err error
	}
	done := make(chan response, 1)
	go func() {
		out, err := NewWorkflowExecutionBackend(f.transactions, f.creation).Load(ctx, j)
		done <- response{out, err}
	}()
	for {
		var waiting bool
		if err := f.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("input read did not reach actual lock wait")
		case <-time.After(time.Millisecond):
		}
	}
	waitLeaseExpiry(t, ctx, f.db, j.LeaseUntil)
	if err := blocker.Rollback(); err != nil {
		t.Fatal(err)
	}
	select {
	case out := <-done:
		if !errors.Is(out.err, workflow.ErrLeaseLost) || out.in.Request.Prompt != "" || out.in.Job.JobID != "" {
			t.Fatal("expired input transaction exposed source", out.err)
		}
	case <-ctx.Done():
		t.Fatal("input read did not return after lock release")
	}
}

func TestWorkflowExecutionUsesFrozenStoryboardForRootAndDAGNode(t *testing.T) {
	f, g := failedStoryboardDAGFixture(t, false)
	ctx := context.Background()
	if _, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, DAGRecoveryInput{GraphID: g.ID, ActionID: identity.NewID(), SourceCycle: 1}, func(context.Context, *sql.Tx, workflow.DAGReuseCandidate) (bool, error) { return false, nil }); err != nil {
		t.Fatal(err)
	}
	leases := workflowstore.NewLeases(f.transactions)
	child := claimDAGNode(t, leases)
	b := NewWorkflowExecutionBackend(f.transactions, f.creation)
	in, err := b.Load(ctx, child)
	if err != nil {
		t.Fatal(err)
	}
	var original creation.StoryboardDocument
	if err := json.Unmarshal(in.Command.Storyboard, &original); err != nil {
		t.Fatal(err)
	}
	if in.Command.GraphID != g.ID || in.Command.Cycle != 2 || in.Command.Node == nil || in.Command.Node.Key != "render" || original.Digest != g.Scope.CommandDigest {
		t.Fatal("DAG node lost frozen command scope")
	}
	content := original.Content
	content.Script = "后续新分镜不覆盖原执行快照"
	doc, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: original.Revision, ExpectedProjectRevision: original.ProjectRevision, Content: content})
	if err != nil {
		t.Fatal(err)
	}
	again, err := b.Load(ctx, child)
	if err != nil {
		t.Fatal(err)
	}
	if string(again.Command.Storyboard) != string(in.Command.Storyboard) {
		t.Fatal("mutable storyboard head changed DAG input")
	}
	doc, err = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, StoryboardProductionInput{VideoTaskID: g.Scope.TaskID, ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, Key: "worker-next-storyboard"}); err != nil {
		t.Fatal(err)
	}
	root, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "storyboard_production"}}, 10*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	input, err := b.Load(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	var frozen creation.StoryboardDocument
	if err := json.Unmarshal(input.Command.Storyboard, &frozen); err != nil {
		t.Fatal(err)
	}
	if frozen.Revision != doc.Revision || frozen.Digest != doc.Digest || !frozen.Confirmed || input.Command.ProjectID != f.project || input.Command.Node != nil {
		t.Fatal("storyboard root did not load its exact release")
	}
}
