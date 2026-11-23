package application

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"strings"
)

func executionControlFixture(t *testing.T) (admissionFixture, ai.AttemptInput, ai.Attempt, ai.ExecutionBudgetPolicy, ai.ExecutionControlPolicy) {
	t.Helper()
	f, in := attemptFixture(t)
	a, err := prepareAttempt(f, in)
	if err != nil {
		t.Fatal(err)
	}
	b := ai.ExecutionBudgetPolicy{Reference: "control-fixture-budget", LimitMicros: 50000000, MaxCalls: 8, AccountSlots: 1, Provider: a.Selection.Provider, AccountRef: a.Selection.AccountRef, Region: a.Selection.Region}
	p := ai.ExecutionControlPolicy{Version: ai.ExecutionControlV1, QueueLimit: 100, WorkspaceSlots: 1, MaxAttempts: 2, MaxChecks: 5, QueueWait: time.Minute, ExternalWait: time.Minute, RiskWait: time.Hour, BackoffInitial: time.Millisecond, BackoffMax: 10 * time.Millisecond}
	return f, in, a, b, p
}

func TestExecutionControlSafeAdapterBoundaryPersistsPermitBeforeOneLostResponse(t *testing.T) {
	f, in, a, b, p := executionControlFixture(t)
	queueControl(t, f, a, b, p, "shot-1")
	posts := 0
	adapterFor := func(attempt ai.Attempt) *ai.BailianAdapter {
		collector, e := ai.NewEvidenceCollector(ai.CaptureConfig{Key: []byte(strings.Repeat("C", 32)), KeyID: "control-fixture-evidence", MaxBytes: 4096, RetainBytes: 4096, SegmentBytes: 1024, FailureTimeout: time.Second, Persist: func(ctx context.Context, input ai.EvidenceInput, record ai.CaptureRecord) error {
			return f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
				s := aistore.New(tx)
				if e := ai.RecordCaptureTx(ctx, s, input, record); e != nil {
					return e
				}
				if input.Direction == ai.EvidenceRequest && record.State == "complete" {
					d, e := ai.StepExecutionTx(ctx, s, p, b, ai.ExecutionControlOperation{ID: input.EventID, WorkspaceID: f.wid, AttemptID: attempt.ID, Kind: "submit", Micros: 200000})
					if e != nil {
						return e
					}
					if d.Action != "submit" {
						return ai.ErrAccountOccupied
					}
				}
				return nil
			})
		}})
		if e != nil {
			t.Fatal(e)
		}
		adapter, e := ai.NewBailianAdapter(ai.BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "SYNTHETIC_PRIVATE_KEY", Model: attempt.Selection.Model, CaptureTimeout: time.Second, Capture: func(ctx context.Context, direction ai.EvidenceDirection, metadata ai.EvidenceMetadata) error {
			return collector.Capture(ctx, ai.EvidenceInput{WorkspaceID: f.wid, AttemptID: attempt.ID, EventID: kernel.NewID(), Direction: direction, Metadata: metadata, ObservedAt: time.Now()})
		}, HTTPClient: &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) {
			posts++
			var reservations, permits, captures int
			if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_execution_reservations),(SELECT count(*) FROM ai_submission_observations WHERE state='submitting'),(SELECT count(*) FROM ai_evidence_captures WHERE state='complete')`).Scan(&reservations, &permits, &captures); e != nil || reservations != 1 || permits != 1 || captures < 1 {
				t.Fatal("HTTP preceded committed safety facts", reservations, permits, captures, e)
			}
			return nil, io.ErrUnexpectedEOF
		})}})
		if e != nil {
			t.Fatal(e)
		}
		return adapter
	}
	request := ai.SubmitRequest{Prompt: "SYNTHETIC_PRIVATE_PROMPT", MediaURL: "https://example.test/frame.png?secret=SYNTHETIC_PRIVATE_SIGNATURE", Duration: 2, Resolution: "720P"}
	if _, e := adapterFor(a).Submit(context.Background(), request); !errors.Is(e, ai.ErrSubmissionUnknown) {
		t.Fatal("lost native response became rejection", e)
	}
	e := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		return ai.ObserveSubmissionTx(context.Background(), aistore.New(tx), ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: a.ID, State: "unknown", ObservedAt: time.Now()})
	})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = adapterFor(a).Submit(context.Background(), request); e == nil {
		t.Fatal("replacement adapter repeated paid submit")
	}
	in.Number = 2
	other, e := prepareAttempt(f, in)
	if e != nil {
		t.Fatal(e)
	}
	queueControl(t, f, other, b, p, "shot-2")
	if _, e = adapterFor(other).Submit(context.Background(), request); e == nil {
		t.Fatal("another item bypassed unknown account")
	}
	var reservations int
	var metadata string
	if e = f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_execution_reservations),COALESCE((SELECT string_agg(row_to_json(e)::text,'') FROM ai_attempt_evidence e),'')`).Scan(&reservations, &metadata); e != nil || reservations != 1 || posts != 1 || strings.Contains(metadata, "SYNTHETIC_PRIVATE") {
		t.Fatal("boundary resent or retained private payload", reservations, posts, e)
	}
}

func TestExecutionControlClosedLogicalItemCannotRegenerateWithFreshAttempt(t *testing.T) {
	f, in, a, b, p := executionControlFixture(t)
	p.ExternalWait = 10 * time.Millisecond
	p.RiskWait = 50 * time.Millisecond
	queueControl(t, f, a, b, p, "shot-1")
	stepControl(t, f, a, b, p, "submit", kernel.NewID())
	observeControlledAttempt(t, f, a, "unknown")
	in.Number = 2
	other, e := prepareAttempt(f, in)
	if e != nil {
		t.Fatal(e)
	}
	queueControl(t, f, other, b, p, "shot-1")
	time.Sleep(70 * time.Millisecond)
	stepControl(t, f, a, b, p, "advance", kernel.NewID())
	if d := stepControl(t, f, other, b, p, "submit", kernel.NewID()); d.Action != "scope_closed" || d.HoldSlot {
		t.Fatal("fresh attempt regenerated closed native unknown", d)
	}
	var reservations, submitting int
	if e = f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_execution_reservations),(SELECT count(*) FROM ai_submission_observations WHERE state='submitting')`).Scan(&reservations, &submitting); e != nil || reservations != 1 || submitting != 1 {
		t.Fatal("closed item minted new cost/permit", reservations, submitting, e)
	}
}

func TestExecutionControlPeerClosureKeepsActiveRiskButDeniesItsLateOutput(t *testing.T) {
	f, in, a, b, p := executionControlFixture(t)
	queueControl(t, f, a, b, p, "shot-1")
	stepControl(t, f, a, b, p, "submit", kernel.NewID())
	observeControlledAttempt(t, f, a, "unknown")
	in.Number = 2
	peer, e := prepareAttempt(f, in)
	if e != nil {
		t.Fatal(e)
	}
	queueControl(t, f, peer, b, p, "shot-1")
	stepControl(t, f, peer, b, p, "cancel", kernel.NewID())
	var occupied int
	var unknown bool
	e = f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		var e error
		occupied, unknown, e = aistore.New(tx).AccountExecutionOccupancy(context.Background(), b.Provider, b.AccountRef, b.Region)
		return e
	})
	if e != nil || occupied != 1 || !unknown {
		t.Fatal("peer closure released active native risk", occupied, unknown, e)
	}
	observeControlledAttempt(t, f, a, "succeeded")
	if d := stepControl(t, f, a, b, p, "advance", kernel.NewID()); d.Action != "completed" || d.AllowPublish || d.AllowCharge {
		t.Fatal("peer business closure allowed late active output", d)
	}
}

func TestExecutionControlAttemptLimitSurvivesNewJobsAndRecoveryCycles(t *testing.T) {
	h := strings.Repeat("a", 64)
	f, leases, graph := dagFixture(t, workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "shot-1", Kind: "video", InputDigest: h, SpecDigest: h}}})
	in := ai.AttemptInput{WorkspaceID: f.wid, Number: 1}
	s := &in.Selection
	if e := f.db.QueryRow(`SELECT c.id::text,c.published_version_id::text,c.code,t.id::text,t.published_version_id::text,a.id::text,a.published_version_id::text,r.id::text,r.published_version_id::text,a.provider,a.model,v.account_ref,v.region FROM platform_capabilities c JOIN platform_capability_tiers t ON t.capability_id=c.id JOIN platform_routes r ON r.tier_id=t.id JOIN platform_route_versions v ON v.id=r.published_version_id JOIN platform_model_tier_assignments a ON a.id=v.assignment_id WHERE c.code='video.image_to_video'`).Scan(&s.CapabilityID, &s.CapabilityVersionID, &s.CapabilityCode, &s.TierID, &s.TierVersionID, &s.AssignmentID, &s.AssignmentVersionID, &s.RouteID, &s.RouteVersionID, &s.Provider, &s.Model, &s.AccountRef, &s.Region); e != nil {
		t.Fatal(e)
	}
	b := ai.ExecutionBudgetPolicy{Reference: "control-cycle-budget", LimitMicros: 50000000, MaxCalls: 8, AccountSlots: 1, Provider: s.Provider, AccountRef: s.AccountRef, Region: s.Region}
	p := ai.ExecutionControlPolicy{Version: ai.ExecutionControlV1, QueueLimit: 100, WorkspaceSlots: 1, MaxAttempts: 2, MaxChecks: 5, QueueWait: time.Minute, ExternalWait: time.Minute, RiskWait: time.Hour, BackoffInitial: time.Millisecond, BackoffMax: 10 * time.Millisecond}
	for cycle := int64(1); cycle <= 3; cycle++ {
		job, found, e := leases.Claim(context.Background(), kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "video"}}, time.Minute)
		if e != nil || !found {
			t.Fatal(cycle, found, e)
		}
		in.RunID = job.RunID
		in.JobID = job.JobID
		if e = f.db.QueryRow(`SELECT billing_unit_id::text FROM workflow_runs WHERE id=$1`, job.RunID).Scan(&in.UnitID); e != nil {
			t.Fatal(e)
		}
		a, e := prepareAttempt(f, in)
		if e != nil {
			t.Fatal(e)
		}
		queueControl(t, f, a, b, p, "shot-1")
		d := stepControl(t, f, a, b, p, "submit", kernel.NewID())
		if cycle == 3 {
			if d.Action != "attempt_limit" {
				t.Fatal("new job reset original item call cap", d)
			}
			break
		}
		if d.Action != "submit" {
			t.Fatal(cycle, d)
		}
		observeControlledAttempt(t, f, a, "failed")
		finishDAGNode(t, f, job, "failed")
		if e = f.transactions.WithinTx(context.Background(), func(tx *sql.Tx) error {
			_, e := workflow.ReconcileDAGTx(context.Background(), workflowstore.New(tx), f.wid, graph.ID)
			return e
		}); e != nil {
			t.Fatal(e)
		}
		if status := reconcileTask(t, f, graph.Scope.TaskID, TaskOutcomeTrigger{}); status.Status != "failed" {
			t.Fatal("failed native cycle not terminal", status)
		}
		if _, e = f.dagRecovery().RecoverMerchant(context.Background(), f.transactions, f.session, f.wid, DAGRecoveryInput{GraphID: graph.ID, SourceCycle: cycle, ActionID: kernel.NewID()}, reusableLocalCheckpoint); e != nil {
			t.Fatal("authorized original scope recovery", cycle, e)
		}
	}
	var permits, reservations, distinctJobs int
	if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_submission_observations WHERE state='submitting'),(SELECT count(*) FROM ai_execution_reservations),(SELECT count(DISTINCT job_id) FROM ai_attempts)`).Scan(&permits, &reservations, &distinctJobs); e != nil || permits != 2 || reservations != 2 || distinctJobs != 3 {
		t.Fatal("attempt budget followed job identity", permits, reservations, distinctJobs, e)
	}
}

func observeControlledAttempt(t *testing.T, f admissionFixture, a ai.Attempt, state string) {
	t.Helper()
	err := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		s := aistore.New(tx)
		external := "original-" + a.ID
		if _, e := ai.RecordExternalIdentityTx(context.Background(), s, f.wid, a.ID, external, time.Now()); e != nil {
			return e
		}
		return ai.ObserveSubmissionTx(context.Background(), s, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: a.ID, State: state, ExternalID: external, ObservedAt: time.Now()})
	})
	if err != nil {
		t.Fatal("record original native fact", err)
	}
}

type executionControlTestClock struct {
	ai.ExecutionControlStore
	now time.Time
}

func (s executionControlTestClock) ControlNow(context.Context) (time.Time, error) {
	return s.now, nil
}

func TestExecutionControlQueryPermitsAreDueFiniteAndRetainOriginalIdentity(t *testing.T) {
	f, _, a, b, p := executionControlFixture(t)
	p.MaxChecks = 2
	p.BackoffInitial = 100 * time.Millisecond
	p.BackoffMax = 100 * time.Millisecond
	queueControl(t, f, a, b, p, "shot-1")
	stepControl(t, f, a, b, p, "submit", kernel.NewID())
	observeControlledAttempt(t, f, a, "unknown")
	id := kernel.NewID()
	d := stepControl(t, f, a, b, p, "query", id)
	if d.Action != "query" || d.ExternalID != "original-"+a.ID || d.NextCheckAt.IsZero() {
		t.Fatal("query changed native identity", d)
	}
	due := d.NextCheckAt
	if d = stepControl(t, f, a, b, p, "query", id); d.Action != "duplicate" {
		t.Fatal("query replay granted another network call", d)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		// Probe the boundary against the persisted ticket, independent of the
		// time taken by earlier database round trips on the host.
		store := executionControlTestClock{ExecutionControlStore: aistore.New(tx), now: due.Add(-time.Microsecond)}
		var err error
		d, err = ai.StepExecutionTx(ctx, store, p, b, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: a.ID, Kind: "query"})
		return err
	}); err != nil {
		t.Fatal("read query permit before deadline", err)
	}
	if d.Action != "wait" || !d.NextCheckAt.Equal(due) {
		t.Fatal("query ignored persisted backoff", d)
	}
	if _, err := f.db.ExecContext(ctx, `SELECT pg_sleep(GREATEST(0, EXTRACT(EPOCH FROM ($1::timestamptz - clock_timestamp()))))`, due); err != nil {
		t.Fatal("wait for persisted query deadline", err)
	}
	if d = stepControl(t, f, a, b, p, "query", kernel.NewID()); d.Action != "query" {
		t.Fatal(d)
	}
	if d = stepControl(t, f, a, b, p, "query", kernel.NewID()); d.Action != "reconcile" || !d.HoldSlot {
		t.Fatal("query cap released unknown or allowed more HTTP", d)
	}
	var queries, permits int
	if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_execution_control_events WHERE kind='query'),(SELECT count(*) FROM ai_submission_observations WHERE state='submitting')`).Scan(&queries, &permits); e != nil || queries != 2 || permits != 1 {
		t.Fatal(queries, permits, e)
	}
}

func TestExecutionControlPoliciesQueueAndSQLProofsCannotBeRewritten(t *testing.T) {
	f, in, a, b, p := executionControlFixture(t)
	p.QueueLimit = 1
	queueControl(t, f, a, b, p, "shot-1")
	changed := p
	changed.QueueWait += time.Second
	e := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		_, e := ai.QueueExecutionTx(context.Background(), aistore.New(tx), changed, b, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: a.ID, ItemKey: "shot-1", QuerySupported: true})
		return e
	})
	if !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("policy changed after first enqueue", e)
	}
	in.Number = 2
	second, e := prepareAttempt(f, in)
	if e != nil {
		t.Fatal(e)
	}
	e = f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		_, e := ai.QueueExecutionTx(context.Background(), aistore.New(tx), p, b, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: second.ID, ItemKey: "shot-2", QuerySupported: true})
		return e
	})
	if e == nil {
		t.Fatal("finite queue limit ignored")
	}
	newBudget := b
	newBudget.Reference = "control-other-reference"
	changed = p
	changed.QueueLimit = 2
	e = f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		_, e := ai.QueueExecutionTx(context.Background(), aistore.New(tx), changed, newBudget, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: second.ID, ItemKey: "shot-2", QuerySupported: true})
		return e
	})
	if e == nil {
		t.Fatal("new budget reference expanded canonical account quota")
	}
	stepControl(t, f, a, b, p, "submit", kernel.NewID())
	stepControl(t, f, a, b, p, "cancel", kernel.NewID())
	for _, table := range []string{"ai_execution_control_accounts", "ai_execution_control_policies", "ai_execution_control_entries", "ai_execution_control_events", "ai_execution_control_outbox"} {
		for _, query := range []string{"DELETE FROM " + table, "TRUNCATE " + table + " CASCADE"} {
			if _, e = f.db.Exec(query); e == nil {
				t.Fatal("control history changed", query)
			}
		}
	}
	if _, e = f.db.Exec(`INSERT INTO ai_execution_control_events(id,workspace_id,attempt_id,kind,operation,micros,occurred_at) VALUES($1,$2,$3,'risk_closed','advance',0,clock_timestamp())`, kernel.NewID(), f.wid, a.ID); e == nil {
		t.Fatal("early risk closure forged")
	}
	if _, e = f.db.Exec(`INSERT INTO ai_execution_control_outbox(event_id,workspace_id,attempt_id,kind,occurred_at) SELECT id,workspace_id,attempt_id,'risk_closed',occurred_at FROM ai_execution_control_events WHERE kind='admitted'`); e == nil {
		t.Fatal("outbox forged unrelated closure proof")
	}
}

func TestExecutionControlConcurrentSubmissionHasOneCommittedPermit(t *testing.T) {
	f, _, a, b, p := executionControlFixture(t)
	queueControl(t, f, a, b, p, "shot-1")
	ctx, first, second, pid1, pid2 := attemptTransactionPair(t, f)
	op := ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: a.ID, Kind: "submit", Micros: 200000}
	d, e := ai.StepExecutionTx(ctx, aistore.New(first), p, b, op)
	if e != nil || d.Action != "submit" {
		t.Fatal(d, e)
	}
	type answer struct {
		d ai.ExecutionControlDecision
		e error
	}
	done := make(chan answer, 1)
	go func() {
		other := op
		other.ID = kernel.NewID()
		d, e := ai.StepExecutionTx(ctx, aistore.New(second), p, b, other)
		done <- answer{d, e}
	}()
	waitAttemptTransactionLock(t, ctx, f, pid1, pid2, false)
	if e = first.Commit(); e != nil {
		t.Fatal(e)
	}
	out := <-done
	if out.e != nil || out.d.Action == "submit" {
		t.Fatal("competing executor regranted POST", out.d, out.e)
	}
	if e = second.Commit(); e != nil {
		t.Fatal(e)
	}
	var permits, admissions int
	if e = f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_submission_observations WHERE state='submitting'),(SELECT count(*) FROM ai_execution_control_events WHERE kind='admitted')`).Scan(&permits, &admissions); e != nil || permits != 1 || admissions != 1 {
		t.Fatal(permits, admissions, e)
	}
}

func TestExecutionControlLeaseTakeoverKeepsOriginalUnknownAccountSlot(t *testing.T) {
	f, in, a, b, p := executionControlFixture(t)
	queueControl(t, f, a, b, p, "shot-1")
	leasing := workflowstore.NewLeases(f.transactions)
	routes := []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}
	first, found, e := leasing.Claim(context.Background(), kernel.NewID(), routes, 30*time.Millisecond)
	if e != nil || !found {
		t.Fatal(found, e)
	}
	stepControl(t, f, a, b, p, "submit", kernel.NewID())
	observeControlledAttempt(t, f, a, "unknown")
	time.Sleep(40 * time.Millisecond)
	if _, e = leasing.Heartbeat(context.Background(), first.Proof(), time.Second); !errors.Is(e, workflow.ErrLeaseLost) {
		t.Fatal("old owner retained lease", e)
	}
	second, found, e := leasing.Claim(context.Background(), kernel.NewID(), routes, time.Second)
	if e != nil || !found || second.JobID != first.JobID || second.Fence != first.Fence+1 {
		t.Fatal("takeover missing", second, found, e)
	}
	in.Number = 2
	other, e := prepareAttempt(f, in)
	if e != nil {
		t.Fatal(e)
	}
	queueControl(t, f, other, b, p, "shot-2")
	if d := stepControl(t, f, other, b, p, "submit", kernel.NewID()); d.Action != "wait" {
		t.Fatal("lease expiry released native account slot", d)
	}
	if d := stepControl(t, f, a, b, p, "query", kernel.NewID()); d.Action != "query" || d.ExternalID != "original-"+a.ID {
		t.Fatal("takeover changed original native identity", d)
	}
}

func TestExecutionControlCloseProofReleasesOnceAndLateCompletionCannotRecharge(t *testing.T) {
	f, _, a, b, p := executionControlFixture(t)
	p.ExternalWait = 10 * time.Millisecond
	p.RiskWait = 50 * time.Millisecond
	queueControl(t, f, a, b, p, "shot-1")
	stepControl(t, f, a, b, p, "submit", kernel.NewID())
	observeControlledAttempt(t, f, a, "unknown")
	time.Sleep(70 * time.Millisecond)
	stepControl(t, f, a, b, p, "advance", kernel.NewID())
	var proof, line string
	if e := f.db.QueryRow(`SELECT event_id::text FROM ai_execution_control_outbox WHERE kind='risk_closed'`).Scan(&proof); e != nil {
		t.Fatal(e)
	}
	if e := f.db.QueryRow(`SELECT quote_snapshot->'lines'->0->>'key' FROM billing_units WHERE id=$1`, a.UnitID).Scan(&line); e != nil {
		t.Fatal(e)
	}
	apply := func(action string, late bool) (billing.SettlementReceipt, error) {
		var receipt billing.SettlementReceipt
		e := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
			fact := billing.SettlementFact{Kind: "close", Reason: "technical_failure", PolicyVersion: billing.M1SettlementPolicy, ProofID: proof}
			if late {
				fact = billing.SettlementFact{Kind: "complete", Reason: "initial", LogicalUnitID: kernel.NewID(), RepairScopeID: kernel.NewID(), OutputID: kernel.NewID(), OutputDigest: strings.Repeat("a", 64), Quantity: "1", PolicyVersion: billing.M1SettlementPolicy, ProofID: action}
			}
			var e error
			receipt, e = billing.New(nil, f.now).ApplySettlementTx(context.Background(), billingstore.New(tx), f.wid, "bound-quote", line, action, fact.ProofID, func(ctx context.Context, wid, unit, key, id string) (billing.SettlementFact, error) {
				if wid != f.wid || unit != a.UnitID || key != line {
					return billing.SettlementFact{}, kernel.ErrConflict
				}
				if !late {
					var valid bool
					if e := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ai_execution_control_outbox o JOIN ai_execution_control_status s USING(workspace_id,attempt_id) WHERE o.event_id=$1 AND o.workspace_id=$2 AND s.billing_unit_id=$3 AND o.kind='risk_closed' AND s.close_reason='risk_closed')`, id, wid, unit).Scan(&valid); e != nil {
						return billing.SettlementFact{}, e
					} else if !valid {
						return billing.SettlementFact{}, kernel.ErrConflict
					}
				}
				return fact, nil
			})
			return e
		})
		return receipt, e
	}
	first, e := apply(proof, false)
	if e != nil || first.Charged != 0 || first.Released != 10 {
		t.Fatal("close proof did not release original remainder", first, e)
	}
	if _, e = apply(proof, false); e != nil {
		t.Fatal("closure replay failed", e)
	}
	before, e := f.service.billing.GetBalance(context.Background(), f.session, f.wid)
	if e != nil {
		t.Fatal(e)
	}
	observeControlledAttempt(t, f, a, "succeeded")
	if _, e = apply(kernel.NewID(), true); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("closed unit accepted a new late charge", e)
	}
	after, e := f.service.billing.GetBalance(context.Background(), f.session, f.wid)
	if e != nil || after != before {
		t.Fatal("late cost changed wallet", before, after, e)
	}
	var actions int
	if e = f.db.QueryRow(`SELECT count(*) FROM billing_settlement_actions`).Scan(&actions); e != nil || actions != 1 {
		t.Fatal("closure replay or late cost added settlement", actions, e)
	}
}

func controlPeerAttempt(t *testing.T, f admissionFixture, source ai.AttemptInput) (admissionFixture, ai.Attempt) {
	t.Helper()
	ctx := context.Background()
	peer := f
	w, e := f.auth.WorkspaceService(f.session).CreateWorkspace(ctx, kernel.Actor{Domain: f.session.IdentityDomain, UserID: f.session.UserID}, "control peer workspace", "control-peer-workspace")
	if e != nil {
		t.Fatal(e)
	}
	peer.wid = w.WorkspaceID
	e = f.transactions.WithWorkspaceTx(ctx, f.session, peer.wid, func(tx *sql.Tx) error {
		var e error
		peer.project, _, e = f.creation.CreateProject(ctx, creationstore.New(tx, creationstore.References{}), peer.wid, f.session.UserID, "control peer project", "control-peer-project")
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	draft := peer.save(t, "control-peer-input", "synthetic peer input", "0")
	admitted, e := f.service.SubmitInput(ctx, f.session, peer.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: peer.project, DraftID: draft.ID, Revision: draft.Revision, Key: "control-peer-submit"})
	if e != nil {
		t.Fatal(e)
	}
	var intent creation.StageIntent
	e = f.transactions.WithWorkspaceTx(ctx, f.session, peer.wid, func(tx *sql.Tx) error {
		var e error
		intent, e = f.creation.PrepareConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, peer.wid, creation.IntentInput{ProjectRef: peer.project, VideoTaskID: admitted.VideoTaskID, Stage: "production"})
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	quote := QuoteRequest{ID: "control-peer-quote", WorkspaceID: peer.wid, ProjectRef: peer.project, ConfirmationID: intent.ConfirmationID, TierID: source.Selection.TierID, Quantity: "1"}
	if _, e = f.service.CreateQuote(ctx, f.session, quote); e != nil {
		t.Fatal(e)
	}
	if e = f.service.billing.Grant(ctx, f.session, peer.wid, "control-peer-grant", 100); e != nil {
		t.Fatal(e)
	}
	if e = f.service.ConfirmQuoteAndSubmit(ctx, f.session, peer.wid, peer.project, quote.ID, "control-peer-confirm"); e != nil {
		t.Fatal(e)
	}
	in := source
	in.WorkspaceID = peer.wid
	in.Number = 1
	if e = f.db.QueryRow(`SELECT r.id::text,j.id::text,r.billing_unit_id::text FROM workflow_runs r JOIN workflow_jobs j ON j.workspace_id=r.workspace_id AND j.run_id=r.id WHERE r.workspace_id=$1`, peer.wid).Scan(&in.RunID, &in.JobID, &in.UnitID); e != nil {
		t.Fatal(e)
	}
	a, e := prepareAttempt(peer, in)
	if e != nil {
		t.Fatal(e)
	}
	return peer, a
}

func TestExecutionControlWorkspaceTurnsPersistAcrossIndependentTransactions(t *testing.T) {
	f, in, a, b, p := executionControlFixture(t)
	queueControl(t, f, a, b, p, "shot-1")
	stepControl(t, f, a, b, p, "submit", kernel.NewID())
	observeControlledAttempt(t, f, a, "succeeded")
	in.Number = 2
	second, e := prepareAttempt(f, in)
	if e != nil {
		t.Fatal(e)
	}
	queueControl(t, f, second, b, p, "shot-2")
	peer, other := controlPeerAttempt(t, f, in)
	queueControl(t, peer, other, b, p, "shot-1")
	if d := stepControl(t, f, second, b, p, "submit", kernel.NewID()); d.Action != "wait" {
		t.Fatal("same space monopolized account", d)
	}
	if d := stepControl(t, peer, other, b, p, "submit", kernel.NewID()); d.Action != "submit" {
		t.Fatal("new waiting workspace starved", d)
	}
	observeControlledAttempt(t, peer, other, "succeeded")
	time.Sleep(2 * time.Millisecond)
	if d := stepControl(t, f, second, b, p, "submit", kernel.NewID()); d.Action != "submit" {
		t.Fatal("original queued item did not recover its turn", d)
	}
}

func TestExecutionControlLateTerminalCannotReopenBeforeCloseSweep(t *testing.T) {
	f, _, a, b, p := executionControlFixture(t)
	p.ExternalWait = 10 * time.Millisecond
	p.RiskWait = 80 * time.Millisecond
	queueControl(t, f, a, b, p, "shot-1")
	stepControl(t, f, a, b, p, "submit", kernel.NewID())
	time.Sleep(100 * time.Millisecond)
	observeControlledAttempt(t, f, a, "succeeded")
	if d := stepControl(t, f, a, b, p, "advance", kernel.NewID()); d.Action != "risk_closed" || d.AllowPublish || d.AllowCharge {
		t.Fatal("late observation beat delayed risk close", d)
	}
}

func TestExecutionControlSQLCannotEraseOrShortenPersistedQueryBackoff(t *testing.T) {
	f, _, a, b, p := executionControlFixture(t)
	p.BackoffInitial = 100 * time.Millisecond
	p.BackoffMax = 100 * time.Millisecond
	queueControl(t, f, a, b, p, "shot-1")
	stepControl(t, f, a, b, p, "submit", kernel.NewID())
	observeControlledAttempt(t, f, a, "unknown")
	for _, next := range []string{"NULL", "clock_timestamp()+interval '1 microsecond'"} {
		_, e := f.db.Exec(`INSERT INTO ai_execution_control_events(id,workspace_id,attempt_id,kind,operation,micros,occurred_at,next_check_at) VALUES($1,$2,$3,'query','query',0,clock_timestamp(),`+next+`)`, kernel.NewID(), f.wid, a.ID)
		if e == nil {
			t.Fatal("direct event bypassed frozen backoff", next)
		}
	}
}

func TestExecutionControlDelayedSweepStillPublishesBusinessTimeout(t *testing.T) {
	f, _, a, b, p := executionControlFixture(t)
	p.ExternalWait = 10 * time.Millisecond
	p.RiskWait = time.Second
	queueControl(t, f, a, b, p, "shot-1")
	stepControl(t, f, a, b, p, "submit", kernel.NewID())
	time.Sleep(30 * time.Millisecond)
	observeControlledAttempt(t, f, a, "succeeded")
	d := stepControl(t, f, a, b, p, "advance", kernel.NewID())
	if d.Action != "completed" || !d.BusinessTimedOut {
		t.Fatal(d)
	}
	var timed bool
	var events int
	if e := f.db.QueryRow(`SELECT business_timed_out,(SELECT count(*) FROM ai_execution_control_outbox WHERE kind='business_timeout') FROM ai_execution_control_status WHERE attempt_id=$1`, a.ID).Scan(&timed, &events); e != nil || !timed || events != 1 {
		t.Fatal("delayed sweep erased timeout notification", timed, events, e)
	}
}
func queueControl(t *testing.T, f admissionFixture, a ai.Attempt, b ai.ExecutionBudgetPolicy, p ai.ExecutionControlPolicy, item string) ai.ExecutionTicket {
	t.Helper()
	var ticket ai.ExecutionTicket
	err := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		var e error
		ticket, e = ai.QueueExecutionTx(context.Background(), aistore.New(tx), p, b, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: a.ID, ItemKey: item, QuerySupported: true})
		return e
	})
	if err != nil {
		t.Fatal("queue original attempt", err)
	}
	return ticket
}
func stepControl(t *testing.T, f admissionFixture, a ai.Attempt, b ai.ExecutionBudgetPolicy, p ai.ExecutionControlPolicy, kind, id string) ai.ExecutionControlDecision {
	t.Helper()
	var d ai.ExecutionControlDecision
	micros := int64(0)
	if kind == "submit" {
		micros = 200000
	}
	err := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		var e error
		d, e = ai.StepExecutionTx(context.Background(), aistore.New(tx), p, b, ai.ExecutionControlOperation{ID: id, WorkspaceID: f.wid, AttemptID: a.ID, Kind: kind, Micros: micros})
		return e
	})
	if err != nil {
		t.Fatal("step controlled execution", kind, err)
	}
	return d
}

func TestExecutionControlCancelBeforePostCannotObtainSubmissionPermit(t *testing.T) {
	f, _, a, b, p := executionControlFixture(t)
	queueControl(t, f, a, b, p, "shot-1")
	id := kernel.NewID()
	d := stepControl(t, f, a, b, p, "cancel", id)
	if d.Action != "canceled" || d.HoldSlot {
		t.Fatal("unsubmitted cancel failed", d)
	}
	d = stepControl(t, f, a, b, p, "submit", kernel.NewID())
	if d.Action != "closed" {
		t.Fatal("canceled work regained POST", d)
	}
	stepControl(t, f, a, b, p, "cancel", id)
	var observations, reservations, closures, outbox int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_submission_observations),(SELECT count(*) FROM ai_execution_reservations),(SELECT count(*) FROM ai_execution_control_events WHERE kind='canceled'),(SELECT count(*) FROM ai_execution_control_outbox WHERE kind='canceled')`).Scan(&observations, &reservations, &closures, &outbox); err != nil || observations != 0 || reservations != 0 || closures != 1 || outbox != 1 {
		t.Fatal("cancel invented native state/cost or duplicated closure", observations, reservations, closures, outbox, err)
	}
	err := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		_, e := ai.BeginSubmissionTx(context.Background(), aistore.New(tx), f.wid, a.ID, time.Now())
		return e
	})
	if err == nil {
		t.Fatal("raw submission bypassed canceled control")
	}
}

func TestExecutionControlSubmissionRollbackAndReplayDoNotMintSecondPermit(t *testing.T) {
	f, _, a, b, p := executionControlFixture(t)
	ticket := queueControl(t, f, a, b, p, "shot-1")
	replay := queueControl(t, f, a, b, p, "shot-1")
	if replay != ticket {
		t.Fatal("queue replay changed deadline/identity")
	}
	tx, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	d, err := ai.StepExecutionTx(context.Background(), aistore.New(tx), p, b, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: a.ID, Kind: "submit", Micros: 200000})
	if err != nil || d.Action != "submit" {
		t.Fatal(d, err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	id := kernel.NewID()
	d = stepControl(t, f, a, b, p, "submit", id)
	if d.Action != "submit" {
		t.Fatal("rolled back permit persisted", d)
	}
	d = stepControl(t, f, a, b, p, "submit", id)
	if d.Action != "duplicate" {
		t.Fatal("same key regranted a POST", d)
	}
	d = stepControl(t, f, a, b, p, "submit", kernel.NewID())
	if d.Action == "submit" {
		t.Fatal("new operation key minted second POST", d)
	}
	var observations, reservations, admitted int
	if err = f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_submission_observations WHERE state='submitting'),(SELECT count(*) FROM ai_execution_reservations),(SELECT count(*) FROM ai_execution_control_events WHERE kind='admitted')`).Scan(&observations, &reservations, &admitted); err != nil || observations != 1 || reservations != 1 || admitted != 1 {
		t.Fatal("permit not atomic with cost/control", observations, reservations, admitted, err)
	}
}

func TestExecutionControlRiskCloseRetainsNativeUnknownAndOriginalMoneyHold(t *testing.T) {
	f, in, a, b, p := executionControlFixture(t)
	p.ExternalWait = 20 * time.Millisecond
	p.RiskWait = time.Second
	queueControl(t, f, a, b, p, "shot-1")
	if d := stepControl(t, f, a, b, p, "submit", kernel.NewID()); d.Action != "submit" {
		t.Fatal(d)
	}
	err := f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		return ai.ObserveSubmissionTx(context.Background(), aistore.New(tx), ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: a.ID, State: "unknown", ObservedAt: time.Now()})
	})
	if err != nil {
		t.Fatal(err)
	}
	in.Number = 2
	second, err := prepareAttempt(f, in)
	if err != nil {
		t.Fatal(err)
	}
	queueControl(t, f, second, b, p, "shot-2")
	if d := stepControl(t, f, second, b, p, "submit", kernel.NewID()); d.Action != "wait" {
		t.Fatal("unknown slot released early", d)
	}
	if d := stepControl(t, f, a, b, p, "cancel", kernel.NewID()); d.Action == "canceled" || !d.HoldSlot {
		t.Fatal("native cancel invented", d)
	}
	time.Sleep(1100 * time.Millisecond)
	if d := stepControl(t, f, a, b, p, "advance", kernel.NewID()); d.Action != "risk_closed" || d.HoldSlot || d.AllowCharge || d.AllowPublish {
		t.Fatal("risk did not close separately", d)
	}
	if d := stepControl(t, f, second, b, p, "submit", kernel.NewID()); d.Action != "submit" {
		t.Fatal("closed risk permanently blocked account", d)
	}
	var state string
	var micros int64
	var closing int
	if err = f.db.QueryRow(`SELECT (SELECT state FROM ai_submission_observations WHERE attempt_id=$1 ORDER BY sequence DESC LIMIT 1),(SELECT sum(micros) FROM ai_execution_reservations),(SELECT count(*) FROM ai_execution_control_outbox WHERE kind='risk_closed')`, a.ID).Scan(&state, &micros, &closing); err != nil || state != "unknown" || micros != 400000 || closing != 1 {
		t.Fatal("closure erased native fact/cost or outbox", state, micros, closing, err)
	}
	err = f.transactions.WithWorkspaceTx(context.Background(), f.session, f.wid, func(tx *sql.Tx) error {
		s := aistore.New(tx)
		if _, e := ai.RecordExternalIdentityTx(context.Background(), s, f.wid, a.ID, "late-original-task", time.Now()); e != nil {
			return e
		}
		return ai.ObserveSubmissionTx(context.Background(), s, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: a.ID, State: "succeeded", ExternalID: "late-original-task", ObservedAt: time.Now()})
	})
	if err != nil {
		t.Fatal(err)
	}
	if d := stepControl(t, f, a, b, p, "advance", kernel.NewID()); d.Action != "closed" || d.AllowPublish || d.AllowCharge {
		t.Fatal("late native success reopened business", d)
	}
}
