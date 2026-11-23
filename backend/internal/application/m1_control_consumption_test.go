package application

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

func m1ClosingFixture(t *testing.T, requester ...func(admissionFixture) identity.Session) (admissionFixture, M1GenerationConfig, *m1Generator, WorkflowExecutionBackend, WorkflowStageInput) {
	t.Helper()
	return m1ClosingFixtureWithRisk(t, 1500*time.Millisecond, requester...)
}
func m1ClosingFixtureWithRisk(t *testing.T, risk time.Duration, requester ...func(admissionFixture) identity.Session) (admissionFixture, M1GenerationConfig, *m1Generator, WorkflowExecutionBackend, WorkflowStageInput) {
	t.Helper()
	f, _, cfg := m1GenerationFixture(t, requester...)
	cfg.ScriptTimeout = time.Second
	cfg.ImageTimeout = time.Second
	cfg.VideoWait = time.Second
	cfg.Controls.ExternalWait = time.Second
	cfg.Controls.RiskWait = risk
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) { return nil, io.ErrUnexpectedEOF })}
	g, e := newM1Generator(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	_, backend, in := m1ScriptHandler(t, f, cfg)
	result, e := g.script(context.Background(), in)
	if e != nil || result.Deferral == nil {
		t.Fatal(result, e)
	}
	if e = backend.(WorkflowDeferralBackend).Defer(context.Background(), in.Job, kernel.NewID(), *result.Deferral); e != nil {
		t.Fatal(e)
	}
	return f, cfg, g, backend, in
}

func TestM1ControlClosureReleasesUnusedOriginalScopeAfterActorRevocation(t *testing.T) {
	f, cfg, g, base, in := m1ClosingFixture(t)
	var beforeAvailable, beforeReserved, expectedRelease int64
	if e := f.db.QueryRow(`SELECT available,reserved FROM billing_wallets WHERE workspace_id=$1`, f.wid).Scan(&beforeAvailable, &beforeReserved); e != nil {
		t.Fatal(e)
	}
	if e := f.db.QueryRow(`SELECT sum((x->>'maxCredits')::bigint) FROM billing_units u CROSS JOIN LATERAL jsonb_array_elements(u.quote_snapshot->'lines') x WHERE u.id=(SELECT base_unit_id FROM billing_marketing_budgets WHERE video_task_id=$1)`, cfg.TaskID).Scan(&expectedRelease); e != nil {
		t.Fatal(e)
	}
	if _, e := f.db.Exec(`UPDATE merchant_users SET status='disabled' WHERE id=$1`, f.session.UserID); e != nil {
		t.Fatal(e)
	}
	time.Sleep(1600 * time.Millisecond)
	wrapped := WithM1Reconciliation(base, g.reconcile)
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for n := 0; n < 4; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, found, e := wrapped.Claim(context.Background(), kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, time.Second)
			if e != nil {
				errs <- e
			} else if found {
				errs <- errors.New("suspended generation claimed a job")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}

	var available, reserved, charged, released int64
	var actions, receipts, results int
	var native string
	if e := f.db.QueryRow(`SELECT available,reserved,(SELECT COALESCE(sum(charged),0) FROM billing_settlement_actions),(SELECT COALESCE(sum(released),0) FROM billing_settlement_actions),(SELECT count(*) FROM billing_settlement_actions),(SELECT count(*) FROM ai_execution_control_consumptions),(SELECT count(*) FROM workflow_job_results),(SELECT state FROM ai_submission_observations ORDER BY sequence DESC LIMIT 1) FROM billing_wallets WHERE workspace_id=$1`, f.wid).Scan(&available, &reserved, &charged, &released, &actions, &receipts, &results, &native); e != nil {
		t.Fatal(e)
	}
	if available != beforeAvailable+expectedRelease || reserved != beforeReserved-expectedRelease || charged != 0 || released != expectedRelease || actions != 3 || receipts != 1 || results != 0 || native != "unknown" {
		t.Fatal("closure rewrote native/technical facts or released wrong scope", available, reserved, charged, released, actions, receipts, results, native)
	}
	if _, e := g.script(context.Background(), in); e == nil {
		t.Fatal("revoked released owner executed")
	}
	var held, slots int64
	e := g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
		count, _, e := aistore.New(tx).AccountExecutionOccupancy(ctx, cfg.Budget.Provider, cfg.Budget.AccountRef, cfg.Budget.Region)
		slots = int64(count)
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	if e = f.db.QueryRow(`SELECT COALESCE(sum(micros),0) FROM ai_execution_reservations`).Scan(&held); e != nil || held != 200000 || slots != 0 {
		t.Fatal("risk close lost money hold or retained native risk slot", held, slots, e)
	}
}

func TestM1ControlClosureReceiptAndReleaseRollbackTogether(t *testing.T) {
	f, _, g, _, _ := m1ClosingFixture(t)
	time.Sleep(1600 * time.Millisecond)
	if _, e := f.db.Exec(`CREATE FUNCTION test_control_receipt_fail() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic receipt failure'; END $$; CREATE TRIGGER test_control_receipt_fail BEFORE INSERT ON ai_execution_control_consumptions FOR EACH ROW EXECUTE FUNCTION test_control_receipt_fail()`); e != nil {
		t.Fatal(e)
	}
	if e := g.reconcile(context.Background()); e == nil {
		t.Fatal("receipt failure committed accounting")
	}
	var actions, receipts int
	if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_settlement_actions),(SELECT count(*) FROM ai_execution_control_consumptions)`).Scan(&actions, &receipts); e != nil || actions != 0 || receipts != 0 {
		t.Fatal(actions, receipts, e)
	}
	if _, e := f.db.Exec(`DROP TRIGGER test_control_receipt_fail ON ai_execution_control_consumptions`); e != nil {
		t.Fatal(e)
	}
	if e := g.reconcile(context.Background()); e != nil && !errors.Is(e, errM1GenerationSuspended) {
		t.Fatal(e)
	}
	if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_settlement_actions),(SELECT count(*) FROM ai_execution_control_consumptions)`).Scan(&actions, &receipts); e != nil || actions != 3 || receipts != 1 {
		t.Fatal("closure replay did not recover atomically", actions, receipts, e)
	}
}

func TestM1ControlOperatorClosureCannotConsumeMerchantCredits(t *testing.T) {
	f, cfg, g, _, in := m1ClosingFixture(t)
	var operator ai.Attempt
	var event string
	e := g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
		s := aistore.New(tx)
		original, found, e := s.FindAttempt(ctx, f.wid, in.Job.JobID, 1)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrNotFound
		}
		next := original.AttemptInput
		next.Number = 2
		operator, e = ai.PrepareAttemptTx(ctx, s, next, cfg.Clock())
		if e != nil {
			return e
		}
		if _, e = ai.QueueExecutionTx(ctx, s, *cfg.Controls, g.cfg.Budget, ai.ExecutionControlInput{WorkspaceID: f.wid, AttemptID: operator.ID, ItemKey: "operator-only"}); e != nil {
			return e
		}
		if _, e = ai.StepExecutionTx(ctx, s, *cfg.Controls, g.cfg.Budget, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: operator.ID, Kind: "cancel"}); e != nil {
			return e
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	if e = g.reconcile(context.Background()); e != nil {
		t.Fatal(e)
	}
	if e = f.db.QueryRow(`SELECT event_id::text FROM ai_execution_control_outbox WHERE attempt_id=$1 AND kind='canceled'`, operator.ID).Scan(&event); e != nil {
		t.Fatal(e)
	}
	// Even a forged internal integration trying to close the merchant line and
	// consume the operator event together is rejected by the commit-time proof.
	e = g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
		o, e := aistore.New(tx).ControlOrigin(ctx, f.wid, operator.ID)
		if e != nil {
			return e
		}
		b, line, e := g.controlAuthority(ctx, tx, o)
		if e != nil {
			return e
		}
		quote, e := billingstore.New(tx).GenerationQuoteID(ctx, f.wid, b.BaseUnitID)
		if e != nil {
			return e
		}
		_, e = billing.New(nil, cfg.Clock).ApplySettlementTx(ctx, billingstore.New(tx), f.wid, quote, line.Key, event, event, func(context.Context, string, string, string, string) (billing.SettlementFact, error) {
			return billing.SettlementFact{Kind: "close", Reason: "canceled", ProofID: event, PolicyVersion: billing.M1SettlementPolicy}, nil
		})
		if e != nil {
			return e
		}
		return aistore.New(tx).ConsumeControlClosure(ctx, ai.ExecutionControlConsumption{WorkspaceID: f.wid, AttemptID: operator.ID, EventID: event, Consumer: m1ControlConsumer, UnitID: b.BaseUnitID, LineKey: line.Key, EffectID: event})
	})
	if e == nil {
		t.Fatal("operator verification closed merchant charging range")
	}
	var actions, receipts int
	if e = f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_settlement_actions),(SELECT count(*) FROM ai_execution_control_consumptions)`).Scan(&actions, &receipts); e != nil || actions != 0 || receipts != 0 {
		t.Fatal("operator bookkeeping changed merchant ledger", actions, receipts, e)
	}
}

func TestM1ControlLineClosureSuppressesRevokedPeerOutputAndLateCost(t *testing.T) {
	m1ControlPeerOutputClosure(t, false)
}
func TestM1ControlClosureSuppressesLegacyOutputWithoutBackfillingTicket(t *testing.T) {
	m1ControlPeerOutputClosure(t, true)
}
func m1ControlPeerOutputClosure(t *testing.T, legacy bool) {
	t.Helper()
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("isolated media validator required")
	}
	f, _, cfg := m1GenerationFixtureWithPlan(t, nil, func(p *catalog.MarketingPlan) { p.MaxShots = 2; p.MaxKeyframes = 2 })
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		var diagnostic string
		if e := f.db.QueryRow(`SELECT jsonb_build_object('jobs',(SELECT jsonb_agg(jsonb_build_object('kind',j.kind,'state',j.status,'runState',r.status,'fence',j.fence,'leaseRemainingMs',round(extract(epoch FROM (j.lease_until-clock_timestamp()))*1000))) FROM workflow_jobs j JOIN workflow_runs r ON r.id=j.run_id WHERE r.video_task_id=$1),'controls',(SELECT jsonb_agg(jsonb_build_object('capability',a.capability_code,'kind',o.kind,'ageMs',round(extract(epoch FROM (clock_timestamp()-o.occurred_at))*1000))) FROM ai_execution_control_outbox o JOIN ai_attempts a ON a.id=o.attempt_id))::text`, cfg.TaskID).Scan(&diagnostic); e == nil {
			t.Log("synthetic lease/control metadata", diagnostic)
		}
	})
	cfg.Validator = filevault.DockerValidator{Image: image}
	cfg.ScriptTimeout = time.Second
	cfg.ImageTimeout = time.Second
	cfg.VideoWait = time.Second
	cfg.Controls.ExternalWait = 3 * time.Second
	cfg.Controls.RiskWait = 4 * time.Second
	preview := m1PreviewClient(t)
	images := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Path, "text-generation") {
			doc := m1ScriptTemplate(catalog.MarketingPlan{DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", MaxShots: 2, MaxKeyframes: 2}, "CN")
			doc.Script = "合成白色陶瓷杯展示"
			document, _ := json.Marshal(doc)
			body, _ := json.Marshal(map[string]any{"request_id": "two-shot-script", "output": map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": string(document)}}}}, "usage": map[string]any{"input_tokens": 200, "output_tokens": 300, "total_tokens": 500}})
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body))}, nil
		}
		if strings.Contains(r.URL.Path, "multimodal-generation") {
			images++
			if images == 2 || legacy {
				return nil, io.ErrUnexpectedEOF
			}
		}
		return preview.Transport.RoundTrip(r)
	})}
	g, e := newM1Generator(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation)
	runM1Stage(t, backend, g.handlers(), "stage_start")
	if e = g.reconcile(context.Background()); e != nil {
		t.Fatal(e)
	}
	if legacy {
		job, found, e := backend.Claim(context.Background(), kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "keyframe"}}, time.Minute)
		if e != nil || !found {
			t.Fatal("legacy frame claim", found, e)
		}
		input, e := backend.Load(context.Background(), job)
		if e != nil {
			t.Fatal(e)
		}
		seedLegacyM1FrameCache(t, g, input)
		result, e := g.keyframe(context.Background(), input)
		if e != nil {
			t.Fatal("legacy recovery", e)
		}
		if e = backend.Complete(context.Background(), job, kernel.NewID(), result); e != nil {
			t.Fatal("legacy publication", e)
		}
	} else {
		runM1Stage(t, backend, g.handlers(), "keyframe") // published, still unconsumed
	}
	var frame WorkflowStageHandler
	for _, h := range g.handlers() {
		if h.Route.Kind == "keyframe" {
			frame = h
		}
	}
	job, found, e := backend.Claim(context.Background(), kernel.NewID(), []workflow.JobRoute{frame.Route}, time.Minute)
	if e != nil || !found {
		t.Fatal(found, e)
	}
	input, e := backend.Load(context.Background(), job)
	if e != nil {
		t.Fatal(e)
	}
	result, e := frame.Execute(context.Background(), input)
	if e != nil || result.Deferral == nil {
		t.Fatal(result, e)
	}
	if e = backend.(WorkflowDeferralBackend).Defer(context.Background(), job, kernel.NewID(), *result.Deferral); e != nil {
		t.Fatal(e)
	}
	time.Sleep(4100 * time.Millisecond)
	if _, e = f.db.Exec(`UPDATE merchant_users SET status='disabled' WHERE id=$1`, f.session.UserID); e != nil {
		t.Fatal(e)
	}
	if e = g.reconcile(context.Background()); !errors.Is(e, errM1GenerationSuspended) {
		t.Fatal(e)
	}
	wantImages := 2
	if legacy {
		wantImages = 1
	}
	var charged int64
	var suppressed, published int
	if e = f.db.QueryRow(`SELECT (SELECT COALESCE(sum(charged),0) FROM billing_settlement_actions WHERE line_key=(SELECT x->>'key' FROM billing_units u CROSS JOIN LATERAL jsonb_array_elements(u.quote_snapshot->'lines') x WHERE u.id=(SELECT base_unit_id FROM billing_marketing_budgets WHERE video_task_id=$1) AND x->>'capabilityCode'='image.generate')),(SELECT count(*) FROM creation_stage_consumptions WHERE outcome='control_closed'),(SELECT count(*) FROM creation_stage_publications)`, cfg.TaskID).Scan(&charged, &suppressed, &published); e != nil || charged != 0 || suppressed != 1 || published != 2 || images != wantImages {
		t.Fatal("closed line charged or lost original output", charged, suppressed, published, images, e)
	}
	if legacy {
		var tickets int
		if e = f.db.QueryRow(`SELECT count(*) FROM ai_execution_control_entries t JOIN creation_stage_outputs o ON o.workspace_id=t.workspace_id AND o.attempt_id=t.attempt_id WHERE o.kind='keyframe'`).Scan(&tickets); e != nil || tickets != 0 {
			t.Fatal("maintenance backfilled a legacy ticket", tickets, e)
		}
	}
	var beforeTotal int64
	if e = f.db.QueryRow(`SELECT COALESCE(sum(charged),0) FROM billing_settlement_actions`).Scan(&beforeTotal); e != nil {
		t.Fatal(e)
	}
	// A later supplier observation remains evidence, never fresh charge authority.
	var late ai.Attempt
	e = g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
		var found bool
		var e error
		late, found, e = aistore.New(tx).FindAttempt(ctx, f.wid, job.JobID, 1)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrNotFound
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	if e = g.observe(m1GenerationScope{attempt: late, controlled: true}, "late-image-request", "late-image-request", "succeeded"); e != nil {
		t.Fatal(e)
	}
	if e = g.reconcile(context.Background()); !errors.Is(e, errM1GenerationSuspended) {
		t.Fatal(e)
	}
	var after int64
	if e = f.db.QueryRow(`SELECT COALESCE(sum(charged),0) FROM billing_settlement_actions`).Scan(&after); e != nil || after != beforeTotal {
		t.Fatal("late native evidence charged a closed range", after, e)
	}
}

func TestM1PublicationRejectionRollsBackResultAndCommitsExplicitWait(t *testing.T) {
	f, _, g, base, in := m1ClosingFixture(t)
	// The leased fixture has already deferred. Reclaim the same job when due.
	time.Sleep(1100 * time.Millisecond)
	job, found, e := base.Claim(context.Background(), kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, time.Minute)
	if e != nil || !found || job.JobID != in.Job.JobID {
		t.Fatal(found, e)
	}
	wrapped := WithM1Reconciliation(base, func(context.Context) error { return errM1GenerationSuspended }, g.suspendedWait)
	wait, e := wrapped.(WorkflowConditionalCompletionBackend).CompleteOrDefer(context.Background(), job, kernel.NewID(), WorkflowStageResult{Status: "succeeded", Publish: func(context.Context, *sql.Tx, workflow.JobResult) error { return errM1GenerationSuspended }})
	if e != nil || wait == nil {
		t.Fatal(wait, e)
	}
	var queued bool
	var results int
	if e = f.db.QueryRow(`SELECT status='queued' AND lease_owner IS NULL,(SELECT count(*) FROM workflow_job_results) FROM workflow_jobs WHERE id=$1`, job.JobID).Scan(&queued, &results); e != nil || !queued || results != 0 {
		t.Fatal("rejected publication became completion", queued, results, e)
	}
}

func TestM1MembershipRemovalSuspendsWhileRiskCleanupContinues(t *testing.T) {
	memberID := ""
	f, _, g, base, _ := m1ClosingFixture(t, func(f admissionFixture) identity.Session {
		memberID = kernel.NewID()
		if _, e := f.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) SELECT $1,'closing-member@example.test',password_hash,$2 FROM merchant_users WHERE id=$3`, memberID, f.now(), f.session.UserID); e != nil {
			t.Fatal(e)
		}
		if _, e := f.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'member')`, f.wid, memberID); e != nil {
			t.Fatal(e)
		}
		session, _, e := f.auth.Login(context.Background(), identity.Merchant, "closing-member@example.test", "input-admission-fixture-only", "", "closing-member")
		if e != nil {
			t.Fatal(e)
		}
		return session
	})
	if _, e := f.db.Exec(`DELETE FROM workspace_memberships WHERE workspace_id=$1 AND user_id=$2`, f.wid, memberID); e != nil {
		t.Fatal(e)
	}
	time.Sleep(1600 * time.Millisecond)
	wrapped := WithM1Reconciliation(base, g.reconcile, g.suspendedWait)
	if _, found, e := wrapped.Claim(context.Background(), kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, time.Second); e != nil || found {
		t.Fatal("removed member stopped risk maintenance", found, e)
	}
	var released int64
	if e := f.db.QueryRow(`SELECT COALESCE(sum(released),0) FROM billing_settlement_actions`).Scan(&released); e != nil || released <= 0 {
		t.Fatal("removed member prevented original release", released, e)
	}
}

// Reconstruct an already observed historical image through the ordinary source
// ports. It has no control timing and must never acquire a new POST or ticket.
func seedLegacyM1FrameCache(t *testing.T, g *m1Generator, in WorkflowStageInput) {
	t.Helper()
	ctx := context.Background()
	var scope m1GenerationScope
	if e := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var e error
		scope, e = g.gates(ctx, tx, in)
		if e != nil {
			return e
		}
		if e = g.previewContent(ctx, tx, &scope); e != nil {
			return e
		}
		scope.line, e = m1StageLine(scope.budget.Lines, "image.generate")
		if e != nil {
			return e
		}
		selected, e := catalogreadmodel.New(tx).ReadExecutionSelection(ctx, scope.line.CapabilityVersionID, scope.line.TierVersionID, g.cfg.Budget.Provider, g.cfg.Budget.AccountRef, g.cfg.Budget.Region)
		if e != nil {
			return e
		}
		store := aistore.New(tx)
		scope.attempt, e = ai.PrepareAttemptTx(ctx, store, ai.AttemptInput{WorkspaceID: in.Job.WorkspaceID, RunID: in.Job.RunID, JobID: in.Job.JobID, UnitID: scope.budget.BaseUnitID, Number: 1, Selection: ai.AttemptSelection(selected), Metadata: ai.AttemptMetadata{InputDigest: strings.Repeat("a", 64)}}, g.cfg.Clock())
		if e != nil {
			return e
		}
		external := "synthetic-legacy-frame-cache"
		if _, e = ai.RecordExternalIdentityTx(ctx, store, in.Job.WorkspaceID, scope.attempt.ID, external, g.cfg.Clock()); e != nil {
			return e
		}
		return ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: in.Job.WorkspaceID, AttemptID: scope.attempt.ID, State: "succeeded", ExternalID: external, RequestID: external, ObservedAt: g.cfg.Clock()})
	}); e != nil {
		t.Fatal("legacy cache identity", e)
	}
	request, e := http.NewRequest("GET", "https://synthetic.example/frame.png", nil)
	if e != nil {
		t.Fatal(e)
	}
	response, e := m1PreviewClient(t).Transport.RoundTrip(request)
	if e != nil {
		t.Fatal(e)
	}
	defer response.Body.Close()
	id := filevault.GeneratedIdentity{WorkspaceID: in.Job.WorkspaceID, CreatorID: scope.creator, FileID: kernel.NewID(), VersionID: kernel.NewID()}
	file, e := filevault.ValidateGeneratedImage(ctx, g.cfg.Objects, g.cfg.Validator, id, response.Body)
	if e != nil {
		t.Fatal(e)
	}
	actual, e := file.Record()
	if e != nil {
		t.Fatal(e)
	}
	if e = g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		_, e := creation.StageOutputTx(ctx, creationstore.New(tx, creationstore.References{}), creation.StageOutput{ID: kernel.NewID(), WorkspaceID: in.Job.WorkspaceID, ProjectID: in.Command.ProjectID, TaskID: in.Job.VideoTaskID, RequestID: in.Job.RequestID, RunID: in.Job.RunID, JobID: in.Job.JobID, AttemptID: scope.attempt.ID, CreatorID: scope.creator, Kind: "keyframe", ItemKey: scope.shot.ID, InputDigest: scope.attempt.Metadata.InputDigest, Digest: actual.SHA256, FileID: id.FileID, FileVersionID: id.VersionID, ByteSize: actual.ByteSize, ContentType: actual.Media.ContentType, Width: actual.Media.Width, Height: actual.Media.Height, CreatedAt: g.cfg.Clock()})
		return e
	}); e != nil {
		t.Fatal("legacy cache output", e)
	}
}
