package application

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/kernel"
)

func m1ControlPolicy() *ai.ExecutionControlPolicy {
	return &ai.ExecutionControlPolicy{Version: ai.ExecutionControlV1, QueueLimit: 100, WorkspaceSlots: 1, MaxAttempts: 2, MaxChecks: 10, QueueWait: time.Minute, ExternalWait: time.Minute, RiskWait: time.Hour, BackoffInitial: 10 * time.Millisecond, BackoffMax: 100 * time.Millisecond}
}

func TestM1ControlUnknownDefersOriginalJobWithoutAnotherPostOrCharge(t *testing.T) {
	f, _, cfg := m1GenerationFixture(t)
	cfg.Controls = m1ControlPolicy()
	posts := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) {
		posts++
		var admissions, reservations, submitting int
		if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_execution_control_events WHERE kind='admitted'),(SELECT count(*) FROM ai_execution_reservations),(SELECT count(*) FROM ai_submission_observations WHERE state='submitting')`).Scan(&admissions, &reservations, &submitting); e != nil || admissions != 1 || reservations != 1 || submitting != 1 {
			t.Fatalf("POST without committed controlled permit: %d %d %d %v", admissions, reservations, submitting, e)
		}
		return nil, io.ErrUnexpectedEOF
	})}
	h, backend, input := m1ScriptHandler(t, f, cfg)
	result, e := h.Execute(context.Background(), input)
	if e != nil || result.Deferral == nil || result.Deferral.Reason != "reconciling" || result.Publish != nil || result.Status != "" {
		t.Fatalf("unknown must become persistent reconciliation: %+v %v", result, e)
	}
	if e = backend.(WorkflowDeferralBackend).Defer(context.Background(), input.Job, kernel.NewID(), *result.Deferral); e != nil {
		t.Fatal(e)
	}
	var state string
	var outputs, results int
	if e = f.db.QueryRow(`SELECT status,(SELECT count(*) FROM creation_stage_outputs),(SELECT count(*) FROM workflow_job_results) FROM workflow_jobs WHERE id=$1`, input.Job.JobID).Scan(&state, &outputs, &results); e != nil || state != "queued" || outputs != 0 || results != 0 {
		t.Fatal(state, outputs, results, e)
	}
	// The released owner cannot read the request or reach HTTP again.
	if _, e = h.Execute(context.Background(), input); e == nil {
		t.Fatal("released owner executed")
	}

	var held int64
	var charged, attempts int
	if e := f.db.QueryRow(`SELECT (SELECT COALESCE(sum(micros),0) FROM ai_execution_reservations),(SELECT COALESCE(sum(charged),0) FROM billing_settlement_actions),(SELECT count(*) FROM ai_attempts)`).Scan(&held, &charged, &attempts); e != nil || held != 200000 || charged != 0 || attempts != 1 || posts != 1 {
		t.Fatal("unknown lost hold or repeated work", held, charged, attempts, posts, e)
	}
}

func TestM1ControlClosedOriginalItemCannotPublishOrReopen(t *testing.T) {
	f, _, cfg := m1GenerationFixture(t)
	cfg.Controls = m1ControlPolicy()
	posts := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) { posts++; return m1ScriptResponse(t), nil })}
	g, e := newM1Generator(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	_, _, input := m1ScriptHandler(t, f, cfg)
	s, e := g.prepare(context.Background(), input, "script")
	if e != nil {
		t.Fatal(e)
	}
	e = g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
		_, e := ai.StepExecutionTx(ctx, aistore.New(tx), *cfg.Controls, g.cfg.Budget, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: s.attempt.ID, Kind: "cancel"})
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	// Closed original scope must not publish, reopen or submit under a fresh key.
	result, e := g.script(context.Background(), input)
	if e == nil || result.Publish != nil || posts != 0 {
		t.Fatal("closed scope reopened", result, posts, e)
	}
}

func TestM1ControlMissingPolicyAndConcurrentClosureCannotPublish(t *testing.T) {
	f, _, cfg := m1GenerationFixture(t)
	posts := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) { posts++; return m1ScriptResponse(t), nil })}
	cfg.Controls = nil
	h, backend, input := m1ScriptHandler(t, f, cfg)
	if _, e := h.Execute(context.Background(), input); e == nil || posts != 0 {
		t.Fatal("missing policy authorized fresh POST", posts, e)
	}
	cfg.Controls = m1ControlPolicy()
	g, e := newM1Generator(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	result, e := g.script(context.Background(), input)
	if e != nil {
		t.Fatal(e)
	}
	// A peer closes the exact logical item after the handler returned, before the
	// result transaction. This must invalidate that earlier publication callback.
	scope, e := g.prepare(context.Background(), input, "script")
	if e != nil {
		t.Fatal(e)
	}
	e = g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
		store := aistore.New(tx)
		next := scope.attempt.AttemptInput
		next.Number = 2
		a, e := ai.PrepareAttemptTx(ctx, store, next, cfg.Clock())
		if e != nil {
			return e
		}
		if _, e = ai.QueueExecutionTx(ctx, store, *cfg.Controls, g.cfg.Budget, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: a.ID, ItemKey: "script"}); e != nil {
			return e
		}
		_, e = ai.StepExecutionTx(ctx, store, *cfg.Controls, g.cfg.Budget, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: a.ID, Kind: "cancel"})
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	if e = backend.Complete(context.Background(), input.Job, kernel.NewID(), result); e == nil {
		t.Fatal("callback published after peer scope closed")
	}
	if _, e = g.script(context.Background(), input); e == nil || posts != 1 {
		t.Fatal("closed cache regenerated or published", posts, e)
	}
	var published, charged int
	if e = f.db.QueryRow(`SELECT (SELECT count(*) FROM creation_stage_publications),(SELECT COALESCE(sum(charged),0) FROM billing_settlement_actions)`).Scan(&published, &charged); e != nil || published != 0 || charged != 0 {
		t.Fatal("closed scope caused a publication/charge", published, charged, e)
	}
}
