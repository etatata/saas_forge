package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring"
)

type reportFixtureTransport func(*http.Request) (*http.Response, error)

func (f reportFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Use the ordinary attempt and evidence ports with an in-process provider response.
func startReportProviderWait(t *testing.T, f marketingConfirmationHTTPFixture, job, unit string) (time.Time, func() time.Time) {
	t.Helper()
	return startReportProviderWaitWithResult(t, f, job, unit, "SUCCEEDED")
}

func startReportProviderWaitWithResult(t *testing.T, f marketingConfirmationHTTPFixture, job, unit, result string) (time.Time, func() time.Time) {
	t.Helper()
	ctx := context.Background()
	in := ai.AttemptInput{WorkspaceID: f.workspace.ID, JobID: job, UnitID: unit, Number: 1}
	if err := f.h.db.QueryRow(`SELECT run_id::text FROM workflow_jobs WHERE workspace_id=$1 AND id=$2`, in.WorkspaceID, job).Scan(&in.RunID); err != nil {
		t.Fatal(err)
	}
	s := &in.Selection
	if err := f.h.db.QueryRow(`SELECT c.id::text,c.published_version_id::text,c.code,t.id::text,t.published_version_id::text,
	 a.id::text,a.published_version_id::text,r.id::text,r.published_version_id::text,a.provider,a.model,v.account_ref,v.region
	 FROM platform_capabilities c JOIN platform_capability_tiers t ON t.capability_id=c.id
	 JOIN platform_routes r ON r.tier_id=t.id JOIN platform_route_versions v ON v.id=r.published_version_id
	 JOIN platform_model_tier_assignments a ON a.id=v.assignment_id WHERE c.code='video.image_to_video'`).Scan(
		&s.CapabilityID, &s.CapabilityVersionID, &s.CapabilityCode, &s.TierID, &s.TierVersionID, &s.AssignmentID, &s.AssignmentVersionID,
		&s.RouteID, &s.RouteVersionID, &s.Provider, &s.Model, &s.AccountRef, &s.Region); err != nil {
		t.Fatal(err)
	}
	var attempt ai.Attempt
	if err := f.h.transactions.WithWorkspaceTx(ctx, f.session, in.WorkspaceID, func(tx *sql.Tx) error {
		var err error
		attempt, err = ai.PrepareAttemptTx(ctx, aistore.New(tx), in, time.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var from, terminal time.Time
	adapter, err := ai.NewBailianAdapter(ai.BailianConfig{
		BaseURL: "https://report.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "fixture-only", Model: s.Model,
		HTTPClient: &http.Client{Transport: reportFixtureTransport(func(r *http.Request) (*http.Response, error) {
			body := fmt.Sprintf(`{"output":{"task_id":"synthetic-report-attempt","task_status":%q}}`, result)
			if r.Method == http.MethodPost {
				body = `{"output":{"task_id":"synthetic-report-attempt","task_status":"PENDING"}}`
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})},
		CaptureTimeout: 2 * time.Second,
		Capture: func(ctx context.Context, direction ai.EvidenceDirection, metadata ai.EvidenceMetadata) error {
			if !metadata.TransportTiming.IsZero() {
				if err := waitForProviderFixtureCutoff(ctx, f.h.db, metadata.TransportTiming.Before); err != nil {
					return err
				}
			}
			if metadata.TransportTiming.AsyncState == "pending" {
				from = metadata.TransportTiming.From
			} else if metadata.TransportTiming.AsyncState == "terminal" {
				terminal = metadata.TransportTiming.Before
			}
			var preparedAt time.Time
			err := f.h.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
				store := aistore.New(tx)
				at := time.Now()
				if direction == ai.EvidenceRequest {
					permit, err := ai.BeginSubmissionTx(ctx, store, in.WorkspaceID, attempt.ID, at)
					if err != nil {
						return err
					}
					if !permit {
						return kernel.ErrConflict
					}
				}
				evidence, err := ai.RecordEvidenceTx(ctx, store, ai.EvidenceInput{WorkspaceID: in.WorkspaceID, AttemptID: attempt.ID, EventID: kernel.NewID(), Direction: direction, ObservedAt: at, Metadata: metadata})
				if err != nil || metadata.TransportState != "prepared" {
					return err
				}
				return tx.QueryRowContext(ctx, `SELECT recorded_at FROM ai_attempt_evidence WHERE id=$1`, evidence.ID).Scan(&preparedAt)
			})
			if err == nil {
				for time.Now().Before(preparedAt) {
					if err := ctx.Err(); err != nil {
						return err
					}
					time.Sleep(time.Millisecond)
				}
			}
			return err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	submission, err := adapter.Submit(ctx, ai.SubmitRequest{Prompt: "synthetic report timing", MediaURL: "https://example.test/synthetic.png", Duration: 3, Resolution: "720P"})
	if err != nil || from.IsZero() {
		t.Fatal("synthetic attempt did not record the transport", err)
	}
	return from, func() time.Time {
		t.Helper()
		if _, err := adapter.Query(ctx, submission.ExternalID); err != nil || terminal.IsZero() {
			t.Fatal("synthetic attempt did not record the verified response", err)
		}
		return terminal
	}
}

// The adapter and Docker's PostgreSQL are on separate wall clocks. These
// fixtures register the response once both clocks have reached its end.
func waitForProviderFixtureCutoff(ctx context.Context, db *sql.DB, boundary time.Time) error {
	for {
		var reached bool
		err := db.QueryRowContext(ctx, `SELECT clock_timestamp()>=$1::timestamptz`, boundary).Scan(&reached)
		if err != nil {
			return err
		}
		if reached {
			return nil
		}
		time.Sleep(time.Millisecond)
	}
}

func TestAdminTaskReportFreezesCostEvidenceAndRechecksAccess(t *testing.T) {
	ctx := context.Background()
	f := marketingConfirmationFixture(t)
	f.grant(t, 1000)
	quote := f.quote(t, f.path, f.token, "report-cost-quote")
	confirm := f.h.call(identity.Merchant, "POST", confirmPath(f.path, quote), f.token, []byte(`{}`), "Idempotency-Key", "report-cost-confirm")
	if confirm.Code != 202 {
		t.Fatal("confirm", confirm.Code, confirm.Body.String())
	}
	wid, task := f.workspace.ID, f.admitted.VideoTaskID
	var unit, job string
	var createdAt time.Time
	if err := f.h.db.QueryRow(`SELECT r.billing_unit_id::text,j.id::text,t.created_at
		FROM workflow_runs r JOIN workflow_jobs j ON j.workspace_id=r.workspace_id AND j.run_id=r.id
		JOIN creation_video_tasks t ON t.workspace_id=r.workspace_id AND t.id=r.video_task_id
		WHERE r.workspace_id=$1 AND r.video_task_id=$2 AND j.kind='stage_start'`, wid, task).Scan(&unit, &job, &createdAt); err != nil {
		t.Fatal(err)
	}
	estimated := "2.5"
	estimateFX := &billing.CostFX{RateCNY: "7", EvidenceID: kernel.NewID(), SourceRef: "test:fx-estimate", OccurredAt: *f.h.now}
	point := billing.CostObservation{Currency: "USD", State: "unknown", Estimate: &estimated, Unit: "job",
		PriceRef: "test:media-price", SourceRef: "test:media-cost", EvidenceID: kernel.NewID(), OccurredAt: *f.h.now, FX: estimateFX}
	costs, err := application.NewCostAccounting(application.CostAccountingConfig{
		Transactions: f.h.transactions, PolicyRef: "test:report-cost-policy",
		Operations: map[string]func(context.Context, *sql.Tx, billing.CostCommand) (billing.VerifiedCost, error){
			"media": func(_ context.Context, _ *sql.Tx, command billing.CostCommand) (billing.VerifiedCost, error) {
				if command.SourceID != job || command.WorkspaceID != wid || command.EvidenceID != point.EvidenceID {
					return billing.VerifiedCost{}, kernel.ErrNotFound
				}
				return billing.VerifiedCost{Origin: billing.CostOrigin{WorkspaceID: wid, SourceKind: "media", SourceID: job, UnitID: unit,
					Provider: "local", AccountRef: "test:account", Region: "local", RequestKey: job, Component: command.Component, OccurredAt: *f.h.now},
					CostObservation: point}, nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	command := billing.CostCommand{WorkspaceID: wid, SourceKind: "media", SourceID: job, Component: "render", Kind: "observation", ActionID: kernel.NewID(), EvidenceID: point.EvidenceID}
	estimate, err := costs.Record(ctx, command)
	if err != nil {
		t.Fatal(err)
	}

	const secondDraft = "report-unquoted-input"
	if _, err := f.create.SaveInput(ctx, f.session, wid, secondDraft, creation.InputWrite{
		ExpectedRevision: "0", Mode: "guided",
		Content: creation.InputContent{Prompt: "合成账单分页测试", Preferences: map[string]json.RawMessage{}},
	}); err != nil {
		t.Fatal(err)
	}
	admissionPath := strings.TrimSuffix(f.path, "/"+task)
	second := f.h.call(identity.Merchant, "POST", admissionPath, f.token,
		[]byte(`{"licenseRegion":"CN","draftId":"report-unquoted-input","revision":"1"}`), "Idempotency-Key", "report-unquoted-admission")
	var laterTask creation.Admission
	if second.Code != 202 || json.Unmarshal(second.Body.Bytes(), &laterTask) != nil || laterTask.VideoTaskID == "" {
		t.Fatalf("fixture needs a later task without cost: %d %s", second.Code, second.Body.String())
	}

	f.h.router = assembledAdminRouter(t, f.options)
	operator := f.h.admin("cost-report@example.test", "video_task.read", "cost.read")
	purpose := "billing_review"
	request, err := json.Marshal(monitoring.TaskReportRequest{
		WorkspaceID: &wid, FromDate: createdAt.UTC().Format(time.DateOnly), BeforeDate: createdAt.UTC().AddDate(0, 0, 1).Format(time.DateOnly),
		TimeZone: "UTC", CostPurpose: &purpose,
	})
	if err != nil {
		t.Fatal(err)
	}
	const base = "/api/v1/admin/video-task-reports"
	create := func(key string) monitoring.TaskReport {
		t.Helper()
		res := f.h.call(identity.Admin, "POST", base, operator.token, request, "Idempotency-Key", key)
		var report monitoring.TaskReport
		if res.Code != 201 || res.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(res.Body.Bytes(), &report) != nil || report.Costs == nil {
			t.Fatalf("cost report: %d %s", res.Code, res.Body.String())
		}
		return report
	}
	read := func(id string, offset int) monitoring.TaskReportPage {
		t.Helper()
		res := f.h.call(identity.Admin, "GET", fmt.Sprintf("%s/%s?limit=1&offset=%d", base, id, offset), operator.token, nil)
		var page monitoring.TaskReportPage
		if res.Code != 200 || res.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(res.Body.Bytes(), &page) != nil || len(page.Items) != 1 {
			t.Fatalf("cost page: %d %s", res.Code, res.Body.String())
		}
		return page
	}
	waitFrom, finishWait := startReportProviderWait(t, f, job, unit)
	report := create("first-cost-report")
	if report.Costs.ExpenseCount != 1 || report.Summary.Total != 2 {
		t.Fatal("initial cost report", report)
	}
	firstPage := read(report.ID, 0)
	if firstPage.Items[0].ID != laterTask.VideoTaskID || len(firstPage.Items[0].CostEvidence) != 0 ||
		firstPage.NextOffset == nil || *firstPage.NextOffset != 1 {
		t.Fatal("the first page should contain the later task without cost and a continuation", firstPage)
	}
	waitEnded := finishWait()
	amount := "3.4"
	point.EvidenceID, point.State, point.Actual = kernel.NewID(), "provider_reported", &amount
	point.Estimate = nil
	point.PriceRef, point.SourceRef = "test:media-actual", "test:media-invoice"
	point.FX = &billing.CostFX{RateCNY: "7.1", EvidenceID: kernel.NewID(), SourceRef: "test:fx-receipt", OccurredAt: *f.h.now}
	command.EvidenceID, command.ActionID, command.ExpectedRevision = point.EvidenceID, kernel.NewID(), estimate.Revision
	invoice, err := costs.Record(ctx, command)
	if err != nil {
		t.Fatal(err)
	}

	old := read(report.ID, *firstPage.NextOffset)
	if old.Items[0].ID != task || len(old.Items[0].CostEvidence) != 1 ||
		old.Items[0].CostEvidence[0].Revision != estimate.Revision || old.Items[0].CostEvidence[0].Actual != nil {
		t.Fatal("late bill changed frozen evidence", old)
	}
	if timing := old.Items[0].Timing; timing == nil || timing.ProviderWaitMs == nil {
		t.Fatal("frozen provider waiting is unknown")
	} else if want := (report.Summary.AsOf.UnixMicro() - waitFrom.UnixMicro()) / 1000; *timing.ProviderWaitMs != want {
		t.Fatalf("frozen provider waiting = %d ms, want %d ms (start %s, cutoff %s, terminal %s, outcome %q)",
			*timing.ProviderWaitMs, want, waitFrom, report.Summary.AsOf, waitEnded, old.Items[0].Outcome)
	}
	if replay := create("first-cost-report"); replay.ID != report.ID {
		t.Fatal("authorized replay lost frozen cost report", replay)
	}
	newer := create("second-cost-report")
	page := read(newer.ID, *firstPage.NextOffset)
	if timing := page.Items[0].Timing; timing == nil || timing.ProviderWaitMs == nil {
		t.Fatal("provider waiting is unknown after the verified response")
	} else if want := (waitEnded.UnixMicro() - waitFrom.UnixMicro()) / 1000; *timing.ProviderWaitMs != want {
		t.Fatalf("verified provider waiting = %d ms, want %d ms (start %s, terminal %s, cutoff %s, outcome %q)",
			*timing.ProviderWaitMs, want, waitFrom, waitEnded, newer.Summary.AsOf, page.Items[0].Outcome)
	}
	if newer.ID == report.ID || len(page.Items[0].CostEvidence) != 1 || page.Items[0].CostEvidence[0].Revision != invoice.Revision ||
		page.Items[0].CostEvidence[0].Actual == nil || *page.Items[0].CostEvidence[0].Actual != amount ||
		page.Items[0].CostEvidence[0].FX == nil || page.Items[0].CostEvidence[0].FX.EvidenceID != point.FX.EvidenceID {
		t.Fatal("fresh report lost the late invoice or FX evidence", page)
	}
	initialEstimate := page.Items[0].CostEvidence[0].Estimate
	if initialEstimate == nil || initialEstimate.PriceRef != estimate.PriceRef || initialEstimate.EvidenceID != estimate.EvidenceID ||
		initialEstimate.FX == nil || initialEstimate.FX.EvidenceID != estimateFX.EvidenceID {
		t.Fatal("late invoice replaced original estimate provenance", page)
	}
	var audits int
	if err := f.h.db.QueryRow(`SELECT count(*) FROM identity_audit WHERE action='task_report.cost_read' AND target_id=$1 AND details->>'purpose'='billing_review'`, report.ID).Scan(&audits); err != nil || audits != 4 {
		t.Fatal("each disclosure needs a committed purpose audit", audits, err)
	}

	if _, err := f.h.db.Exec(`ALTER TABLE identity_audit ADD CONSTRAINT test_report_audit_rejected CHECK (action<>'task_report.cost_read') NOT VALID`); err != nil {
		t.Fatal(err)
	}
	if blocked := f.h.call(identity.Admin, "GET", base+"/"+report.ID, operator.token, nil); blocked.Code != 503 {
		t.Fatalf("failed audit should block report read: %d %s", blocked.Code, blocked.Body.String())
	}
	if blocked := f.h.call(identity.Admin, "POST", base, operator.token, request, "Idempotency-Key", "failed-audit-report"); blocked.Code != 503 {
		t.Fatalf("failed audit should roll back report creation: %d %s", blocked.Code, blocked.Body.String())
	}
	var persisted int
	if err := f.h.db.QueryRow(`SELECT count(*) FROM monitoring_task_reports WHERE action_key='failed-audit-report'`).Scan(&persisted); err != nil || persisted != 0 {
		t.Fatal("audit failure did not roll back the report", persisted, err)
	}
	if _, err := f.h.db.Exec(`ALTER TABLE identity_audit DROP CONSTRAINT test_report_audit_rejected`); err != nil {
		t.Fatal(err)
	}

	if _, err := f.h.db.Exec(`UPDATE admin_users SET permissions='["video_task.read"]' WHERE id=$1`, operator.session.UserID); err != nil {
		t.Fatal(err)
	}
	redacted := read(report.ID, *firstPage.NextOffset)
	if redacted.Report.Costs != nil || redacted.Report.CostVisibility != "forbidden" || len(redacted.Items[0].CostEvidence) != 0 {
		t.Fatal("revocation failed to trim the report", redacted)
	}
	if blocked := f.h.call(identity.Admin, "POST", base, operator.token, request, "Idempotency-Key", "first-cost-report"); blocked.Code != 403 {
		t.Fatalf("replay bypassed cost permission: %d %s", blocked.Code, blocked.Body.String())
	}
}
