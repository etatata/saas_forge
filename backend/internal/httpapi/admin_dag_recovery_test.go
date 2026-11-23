package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"dianying.local/backend/internal/apiserver"
	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/testutil/stagefixture"
)

func TestAdminDAGRecoveryRouteRequiresCurrentPermissions(t *testing.T) {
	h := newAdminHarness(t)
	_, workspace := h.merchant()
	path := "/api/v1/admin/workspaces/" + workspace.ID + "/projects/" + identity.NewID() + "/tasks/" + identity.NewID() + "/dag-recovery"
	reader := h.admin("dag-recovery-reader@example.test", "video_task.read")
	manager := h.admin("dag-recovery-manager@example.test", "merchant.manage")
	operator := h.admin("dag-recovery-operator@example.test", "merchant.manage", "video_task.read")
	for _, tc := range []struct {
		token string
		want  int
	}{{"", 401}, {reader.token, 403}, {manager.token, 403}, {operator.token, 404}} {
		if out := h.call(identity.Admin, "GET", path, tc.token, nil); out.Code != tc.want {
			t.Fatalf("GET recovery returned %d, want %d", out.Code, tc.want)
		}
		body, err := json.Marshal(map[string]any{"graphId": identity.NewID(), "sourceCycle": "1", "actionId": identity.NewID()})
		if err != nil {
			t.Fatal(err)
		}
		if out := h.call(identity.Admin, "POST", path, tc.token, body); out.Code != tc.want {
			t.Fatalf("POST recovery returned %d, want %d", out.Code, tc.want)
		}
	}
}

func seedPartialDAGRecovery(t *testing.T, f marketingConfirmationHTTPFixture, objects *filevault.LocalStore) {
	t.Helper()
	ctx := context.Background()
	f.grant(t, 1000)
	quote := f.quote(t, f.path, f.token, "dag-recovery-quote")
	if out := f.h.call(identity.Merchant, "POST", confirmPath(f.path, quote), f.token, []byte("{}"), "Idempotency-Key", "dag-recovery-confirm"); out.Code != 202 {
		t.Fatalf("confirm recovery fixture quote: %d %s", out.Code, out.Body.String())
	}
	wid, task := f.workspace.ID, f.admitted.VideoTaskID
	if err := stagefixture.PublishPartialMarketingPreview(ctx, f.h.transactions, objects, wid, f.project, task, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	options, err := apiserver.BuildMerchantDependencies(f.options)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.h.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		out, err := options.Production.ReconcileTaskOutcomeTx(ctx, tx, wid, task, application.TaskOutcomeTrigger{})
		if err == nil && out.Status != "failed" {
			t.Fatalf("fixture status %q, want failed", out.Status)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAdminDAGRecoveryReusesPublishedFrameAndAuditsOnce(t *testing.T) {
	f := marketingConfirmationFixture(t)
	objects, err := filevault.NewLocalStore(filepath.Join(t.TempDir(), "recovery-media"))
	if err != nil {
		t.Fatal(err)
	}
	seedPartialDAGRecovery(t, f, objects)
	admin := f.h.admin("dag-recovery@example.test", "merchant.manage", "video_task.read")
	f.h.router = assembledAdminRouter(t, f.options)
	task := f.admitted.VideoTaskID
	path := "/api/v1/admin/workspaces/" + f.workspace.ID + "/projects/" + f.project + "/tasks/" + task + "/dag-recovery"
	read := f.h.call(identity.Admin, "GET", path, admin.token, nil)
	var view struct{ Offer *application.DAGRecoveryOffer }
	if read.Code != 200 || json.Unmarshal(read.Body.Bytes(), &view) != nil || view.Offer == nil || view.Offer.SourceCycle != 1 {
		t.Fatalf("read recovery offer: %d %s", read.Code, read.Body.String())
	}
	action := identity.NewID()
	body, err := json.Marshal(map[string]string{"graphId": view.Offer.GraphID, "sourceCycle": "1", "actionId": action})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.db.Exec(`CREATE FUNCTION reject_recovery_audit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'synthetic recovery audit failure'; END; $$;
		CREATE TRIGGER reject_recovery_audit BEFORE INSERT ON identity_audit FOR EACH ROW
		WHEN (NEW.action = 'video_task.dag_recovery') EXECUTE FUNCTION reject_recovery_audit();`); err != nil {
		t.Fatal(err)
	}
	if failed := f.h.call(identity.Admin, "POST", path, admin.token, body); failed.Code != http.StatusInternalServerError {
		t.Fatalf("recovery with failed audit: %d %s", failed.Code, failed.Body.String())
	}
	var failedCycle, failedNodes, failedReceipts int
	if err := f.h.db.QueryRow(`SELECT (SELECT current_cycle FROM workflow_dags WHERE id=$1),
		(SELECT count(*) FROM workflow_dag_cycle_nodes WHERE graph_id=$1 AND cycle=2),
		(SELECT count(*) FROM workflow_dag_recoveries WHERE graph_id=$1)`, view.Offer.GraphID).
		Scan(&failedCycle, &failedNodes, &failedReceipts); err != nil {
		t.Fatal(err)
	}
	if failedCycle != 1 || failedNodes != 0 || failedReceipts != 0 {
		t.Fatalf("failed audit left recovery state: cycle=%d nodes=%d receipts=%d", failedCycle, failedNodes, failedReceipts)
	}
	if _, err := f.h.db.Exec("DROP TRIGGER reject_recovery_audit ON identity_audit"); err != nil {
		t.Fatal(err)
	}
	recovered := f.h.call(identity.Admin, "POST", path, admin.token, body)
	replay := f.h.call(identity.Admin, "POST", path, admin.token, body)
	if recovered.Code != 200 || replay.Code != 200 || recovered.Body.String() != replay.Body.String() {
		t.Fatalf("recovery and replay: %d %s / %d %s", recovered.Code, recovered.Body.String(), replay.Code, replay.Body.String())
	}
	// Model the creation projection after final delivery. Reading a receipt
	// must not reopen the task or require it to remain eligible for a new cycle.
	if err := f.h.transactions.WithinTx(context.Background(), func(tx *sql.Tx) error {
		ctx := context.Background()
		creates := creationstore.New(tx, creationstore.References{})
		current, err := creates.LockTaskOutcome(ctx, f.workspace.ID, task)
		if err != nil {
			return err
		}
		now, err := creates.DBNow(ctx)
		if err != nil {
			return err
		}
		next := current
		next.Status = "succeeded"
		next.Revision++
		return creates.AppendTaskOutcome(ctx, current, creation.TaskOutcomeEvent{
			ID: identity.NewID(), PreviousStatus: current.Status, TaskOutcome: next, RecordedAt: now,
		})
	}); err != nil {
		t.Fatal(err)
	}
	if terminal := f.h.call(identity.Admin, "POST", path, admin.token, body); terminal.Code != 200 || terminal.Body.String() != recovered.Body.String() {
		t.Fatalf("replay after task completion: %d %s", terminal.Code, terminal.Body.String())
	}
	var cycle, reused, newJobs, audits int
	if err := f.h.db.QueryRow(`SELECT (SELECT current_cycle FROM workflow_dags WHERE id=$1),
		(SELECT count(*) FROM workflow_dag_cycle_nodes WHERE graph_id=$1 AND cycle=2 AND reused_result_id IS NOT NULL),
		(SELECT count(*) FROM workflow_dag_cycle_nodes WHERE graph_id=$1 AND cycle=2 AND reused_result_id IS NULL),
		(SELECT count(*) FROM identity_audit WHERE action='video_task.dag_recovery' AND identity_domain='admin'
		  AND actor_id=$2 AND target_id=$3 AND details->>'actionId'=$4)`, view.Offer.GraphID, admin.session.UserID, task, action).
		Scan(&cycle, &reused, &newJobs, &audits); err != nil {
		t.Fatal(err)
	}
	if cycle != 2 || reused != 1 || newJobs != 1 || audits != 1 {
		t.Fatalf("cycle=%d reused=%d newJobs=%d audits=%d", cycle, reused, newJobs, audits)
	}
}
