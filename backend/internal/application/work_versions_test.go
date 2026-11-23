package application

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func workInput(g workflow.DAG) WorkVersionInput {
	return WorkVersionInput{GraphID: g.ID, NodeKey: "compose"}
}

func newWorkGraphForTask(t *testing.T, f admissionFixture, taskID, key string) workflow.DAG {
	t.Helper()
	ctx := context.Background()
	var intent creation.StageIntent
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		intent, err = f.creation.BeginNextConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, creation.IntentInput{ProjectRef: f.project, VideoTaskID: taskID, Stage: "production", Key: key})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var tier string
	if err := f.db.QueryRow(`SELECT tier_id::text FROM platform_capability_tier_versions WHERE state='published' ORDER BY created_at,id LIMIT 1`).Scan(&tier); err != nil {
		t.Fatal(err)
	}
	quote := QuoteRequest{ID: key, WorkspaceID: f.wid, ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, TierID: tier, Quantity: "1"}
	if _, err := f.service.CreateQuote(ctx, f.session, quote); err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, quote.ID, key); err != nil {
		t.Fatal(err)
	}
	leases := workflowstore.NewLeases(f.transactions)
	j, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	var out workflow.DAG
	if err := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
		_, err := workflow.CompleteJobTx(ctx, workflowstore.New(tx), j.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, r workflow.JobResult) error {
			var err error
			out, err = workflow.InstallDAGTx(ctx, workflowstore.New(tx), r, workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "compose", Kind: "compose", InputDigest: strings.Repeat("a", 64), SpecDigest: strings.Repeat("b", 64)}}})
			return err
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestWorkVersionOriginalRecoveryAndNewIntentKeepOneTaskAndExactVersions(t *testing.T) {
	f, g := workVersionGraphFixture(t)
	ctx := context.Background()
	first, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
	if err != nil {
		t.Fatal(err)
	}
	if first.Ordinal != 1 || first.TaskID != g.Scope.TaskID {
		t.Fatal("incorrect initial work identity")
	}
	leases := workflowstore.NewLeases(f.transactions)
	j, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "compose"}}, 30*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	if _, err := leases.Complete(ctx, j.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "failed"}); err != nil {
		t.Fatal(err)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, err := workflow.ReconcileDAGTx(ctx, workflowstore.New(tx), f.wid, g.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, DAGRecoveryInput{GraphID: g.ID, ActionID: identity.NewID(), SourceCycle: 1}, func(context.Context, *sql.Tx, workflow.DAGReuseCandidate) (bool, error) { return false, nil }); err != nil {
		t.Fatal(err)
	}
	again, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
	if err != nil || again != first {
		t.Fatal("recovery allocated another work version", err)
	}
	nextGraph := newWorkGraphForTask(t, f, g.Scope.TaskID, "second-compose-intent")
	next, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(nextGraph))
	if err != nil {
		t.Fatal(err)
	}
	if next.ID == first.ID || next.ComposeJobID == first.ComposeJobID || next.WorkID != first.WorkID || next.Ordinal != 2 {
		t.Fatal("new intent merged with old content or split work identity")
	}
	old, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
	if err != nil || old != first {
		t.Fatal("superseded intent lost its immutable receipt", err)
	}
	var tasks, works, versions, outputs int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM creation_video_tasks),(SELECT count(*) FROM works),(SELECT count(*) FROM work_versions),(SELECT count(*) FROM work_version_outputs)`).Scan(&tasks, &works, &versions, &outputs); err != nil {
		t.Fatal(err)
	}
	if tasks != 1 || works != 1 || versions != 2 || outputs != 0 {
		t.Fatal("identity allocation invented tasks or completed output", tasks, works, versions, outputs)
	}
}

func TestWorkVersionVariantsKeepSeparateWorksWithoutCountingParent(t *testing.T) {
	f, parent, intent := variantFixture(t)
	ctx := context.Background()
	set, err := f.service.ConfirmVariantTasks(ctx, f.session, f.wid, creation.VariantTaskInput{ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, Key: "work-variants", VariantKeys: []string{"first", "second"}})
	if err != nil {
		t.Fatal(err)
	}
	f.service.billing = billingstore.NewService(f.transactions, f.now)
	admin, err := catalogtest.Admin(ctx, f.db, "work-variants-catalog@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Publish(ctx, f.db, admin, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "work-variants", 100); err != nil {
		t.Fatal(err)
	}
	works := map[string]bool{}
	for _, task := range set.Tasks {
		g := newWorkGraphForTask(t, f, task.ID, "work-variant-"+task.VariantKey)
		v, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
		if err != nil {
			t.Fatal(err)
		}
		if v.TaskKind != "variant" || v.TaskID != task.ID || v.VariantKey != task.VariantKey || v.RequestID != parent.RequestID || v.Ordinal != 1 || works[v.WorkID] {
			t.Fatal("variant work lost unique source")
		}
		works[v.WorkID] = true
	}
	var workCount, versionCount, parentWorks, taskCount int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM works),(SELECT count(*) FROM work_versions),(SELECT count(*) FROM works WHERE video_task_id=$1),(SELECT count(*) FROM creation_video_tasks)`, parent.VideoTaskID).Scan(&workCount, &versionCount, &parentWorks, &taskCount); err != nil {
		t.Fatal(err)
	}
	if workCount != 2 || versionCount != 2 || parentWorks != 0 || taskCount != 3 {
		t.Fatal("work foundation created parent output or new video tasks", workCount, versionCount, parentWorks, taskCount)
	}
}

func TestWorkVersionConcurrentOriginalIntentSharesReceipt(t *testing.T) {
	f, g := workVersionGraphFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	source := media.VersionSource{WorkScope: media.WorkScope{WorkspaceID: f.wid, ProjectID: f.project, RequestID: g.Scope.RequestID, TaskID: g.Scope.TaskID, TaskKind: "single", VariantKey: "single"}, CompositionOrigin: media.CompositionOrigin{RunID: g.Scope.RunID, GraphID: g.ID, NodeKey: "compose", InputDigest: strings.Repeat("a", 64), SpecDigest: strings.Repeat("b", 64)}}
	release, wait := pauseVariantInsert(t, f, "work_versions", "true")
	type response struct {
		v   media.WorkVersion
		err error
	}
	done := make(chan response, 2)
	start := func() {
		go func() {
			var v media.WorkVersion
			err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
				var err error
				v, err = media.PrepareWorkVersionTx(ctx, mediastore.New(tx), source)
				return err
			})
			done <- response{v, err}
		}()
	}
	start()
	wait(ctx, 1)
	start()
	wait(ctx, 2)
	release()
	first, second := <-done, <-done
	if first.err != nil || second.err != nil || first.v != second.v || first.v.Ordinal != 1 {
		t.Fatal("concurrent original intent duplicated receipt", first.err, second.err)
	}
}

func TestWorkVersionReceiptStillRequiresCurrentMembership(t *testing.T) {
	f, g := workVersionGraphFixture(t)
	ctx := context.Background()
	if _, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE merchant_sessions SET revoked_at=$1 WHERE user_id=$2`, f.now(), f.session.UserID); err != nil {
		t.Fatal(err)
	}
	out, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
	if !errors.Is(err, identity.ErrUnauthenticated) || out.ID != "" {
		t.Fatal("revoked session recovered private work receipt", err)
	}
}
