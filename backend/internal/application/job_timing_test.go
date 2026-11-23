package application

import (
	"context"
	"database/sql"
	"io/fs"
	"reflect"
	"testing"
	"testing/fstest"
	"time"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"dianying.local/backend/migrations"
)

func readJobTimingFacts(t *testing.T, f admissionFixture, runID string, asOf time.Time) []workflow.JobTimingFact {
	t.Helper()
	var facts []workflow.JobTimingFact
	ctx := context.Background()
	err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var err error
		facts, err = workflowstore.NewTimingQueries(tx).ReadJobTiming(ctx, []workflow.ReportRunKey{{WorkspaceID: f.wid, RunID: runID}}, asOf, 100)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return facts
}

func jobTimingClock(t *testing.T, f admissionFixture) time.Time {
	t.Helper()
	var at time.Time
	if err := f.db.QueryRow(`SELECT clock_timestamp()`).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

func TestJobTimingFollowsActualLeaseDeferralAndCutoff(t *testing.T) {
	f, leases, job := claimDeferralFixture(t, 4*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	renewed, err := leases.Heartbeat(ctx, job.Proof(), 8*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	beforeDeferral := jobTimingClock(t, f)
	old := readJobTimingFacts(t, f, job.RunID, beforeDeferral)
	if len(old) != 3 || old[0].Kind != "registered" || old[1].Kind != "claimed" || old[2].Kind != "renewed" ||
		old[0].ReadyAt == nil || old[1].LeaseUntil == nil || old[2].LeaseUntil == nil ||
		!old[1].LeaseUntil.Equal(job.LeaseUntil) || !old[2].LeaseUntil.Equal(renewed.LeaseUntil) {
		t.Fatal("initial queue and lease facts were not saved", old)
	}
	beforeRegistration := old[0].At.Add(-time.Microsecond)
	if !old[0].JobCreatedAt.Before(beforeRegistration) || len(readJobTimingFacts(t, f, job.RunID, beforeRegistration)) != 0 {
		t.Fatal("job recorded after the cutoff was classified as legacy", old[0])
	}
	deferral, err := leases.Defer(ctx, job.Proof(), workflow.JobDeferralInput{
		ID: kernel.NewID(), Reason: "external_wait", NextRunAt: beforeDeferral.Add(70 * time.Millisecond),
	})
	if err != nil {
		t.Fatal(err)
	}
	routes := []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}
	for {
		next, found, err := leases.Claim(ctx, kernel.NewID(), routes, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		if found {
			if next.JobID != job.JobID || next.Fence != job.Fence+1 {
				t.Fatal("deferred work changed identity", next)
			}
			if _, err := leases.Complete(ctx, next.Proof(), workflow.JobCompletion{ID: kernel.NewID(), Status: "succeeded"}); err != nil {
				t.Fatal(err)
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}

	facts := readJobTimingFacts(t, f, job.RunID, jobTimingClock(t, f))
	if len(facts) != 6 || facts[3].Kind != "deferred" || facts[3].ReadyAt == nil ||
		facts[3].ReadyAt.Before(deferral.NextRunAt) || facts[3].ReadyAt.Before(facts[3].At) ||
		facts[4].Kind != "claimed" || facts[4].Fence != job.Fence+1 || facts[4].At.Before(*facts[3].ReadyAt) || facts[5].Kind != "closed" {
		t.Fatal("deferral or second lease facts are missing", facts)
	}
	if replay := readJobTimingFacts(t, f, job.RunID, beforeDeferral); !reflect.DeepEqual(replay, old) {
		t.Fatal("later lease activity rewrote the previous cutoff", replay)
	}
	if _, err := f.db.Exec(`UPDATE workflow_job_timing_events SET recorded_at=recorded_at WHERE job_id=$1`, job.JobID); err == nil {
		t.Fatal("job timing facts were mutable")
	}
}

func TestJobTimingMigrationLeavesExistingLeaseHistoryUnknown(t *testing.T) {
	ctx := context.Background()
	beforeTiming := fstest.MapFS{}
	files, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file.Name() >= "0146_" {
			continue
		}
		content, err := fs.ReadFile(migrations.Files, file.Name())
		if err != nil {
			t.Fatal(err)
		}
		beforeTiming[file.Name()] = &fstest.MapFile{Data: content}
	}
	f, quote, _, _ := confirmationFixture(t, beforeTiming)
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "legacy-timing-grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, quote.ID, "legacy-timing-confirm"); err != nil {
		t.Fatal(err)
	}
	leases := workflowstore.NewLeases(f.transactions)
	job, found, err := leases.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 10*time.Second)
	if err != nil || !found {
		t.Fatal(found, err)
	}
	if _, err := leases.Complete(ctx, job.Proof(), workflow.JobCompletion{ID: kernel.NewID(), Status: "succeeded"}); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, f.db, migrations.Files); err != nil {
		t.Fatal(err)
	}
	cutoff := jobTimingClock(t, f)
	facts := readJobTimingFacts(t, f, job.RunID, cutoff)
	if len(facts) != 1 || facts[0].JobID != job.JobID || facts[0].Revision != 0 || workflow.ReconstructJobTiming(facts, cutoff).Complete {
		t.Fatal("migration invented history or omitted the old job", facts)
	}
}

func TestJobTimingDistinguishesDAGRegistrationFromReadiness(t *testing.T) {
	f, _, graph := dagFixture(t)
	facts := readJobTimingFacts(t, f, graph.Scope.RunID, jobTimingClock(t, f))
	var ready, blocked string
	if err := f.db.QueryRow(`SELECT
		(SELECT job_id::text FROM workflow_dag_cycle_nodes WHERE graph_id=$1 AND node_key='frame'),
		(SELECT job_id::text FROM workflow_dag_cycle_nodes WHERE graph_id=$1 AND node_key='shot')`,
		graph.ID).Scan(&ready, &blocked); err != nil {
		t.Fatal(err)
	}
	var readyFacts, blockedFacts []workflow.JobTimingFact
	for _, fact := range facts {
		switch fact.JobID {
		case ready:
			readyFacts = append(readyFacts, fact)
		case blocked:
			blockedFacts = append(blockedFacts, fact)
		}
	}
	if len(readyFacts) != 2 || readyFacts[0].Kind != "registered" || readyFacts[0].ReadyAt != nil ||
		readyFacts[1].Kind != "ready" || readyFacts[1].ReadyAt == nil ||
		len(blockedFacts) != 1 || blockedFacts[0].Kind != "registered" || blockedFacts[0].ReadyAt != nil {
		t.Fatal("blocked DAG work was recorded as runnable", readyFacts, blockedFacts)
	}
}

func TestJobTimingKeepsLeaseWhenDAGProjectionCatchesUpAfterReclaim(t *testing.T) {
	f, leases, graph := dagFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	job := claimDAGNode(t, leases)
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, err := workflow.ReconcileDAGTx(ctx, workflowstore.New(tx), f.wid, graph.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := leases.Defer(ctx, job.Proof(), workflow.JobDeferralInput{
		ID: kernel.NewID(), Reason: "external_wait", NextRunAt: jobTimingClock(t, f),
	}); err != nil {
		t.Fatal(err)
	}

	// A reconciler observes a deferred job while the node is still projected
	// as running. Before it applies that projection, a worker reclaims the job.
	projection, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer projection.Rollback()
	store := workflowstore.New(projection)
	locked, err := store.LockDAG(ctx, f.wid, graph.ID)
	if err != nil {
		t.Fatal(err)
	}
	nodes, err := store.ReadDAGNodes(ctx, locked, locked.CurrentCycle)
	if err != nil {
		t.Fatal(err)
	}
	var node string
	for _, observed := range nodes {
		if observed.JobID == job.JobID && observed.State == "running" && observed.JobState == "queued" {
			node = observed.Key
		}
	}
	if node == "" {
		t.Fatal("no deferred running projection", nodes)
	}
	reclaimed := claimDAGNode(t, leases)
	if reclaimed.JobID != job.JobID || reclaimed.Fence != job.Fence+1 {
		t.Fatal("reclaimed different job", reclaimed)
	}
	if err := store.SetDAGNodeState(ctx, locked, locked.CurrentCycle, node, "ready"); err != nil {
		t.Fatal(err)
	}
	if err := projection.Commit(); err != nil {
		t.Fatal(err)
	}
	var history []workflow.JobTimingFact
	for _, fact := range readJobTimingFacts(t, f, job.RunID, jobTimingClock(t, f)) {
		if fact.JobID == job.JobID {
			history = append(history, fact)
		}
	}
	if len(history) != 5 || history[4].Kind != "claimed" || history[4].Fence != reclaimed.Fence {
		t.Fatal("stale graph projection erased a real lease boundary", history)
	}
}
