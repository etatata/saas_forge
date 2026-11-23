package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aireadmodel "dianying.local/backend/internal/ai/readmodel"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

type adminAICallFixture struct {
	h                                         *adminHarness
	merchantToken, workspaceID, taskID, jobID string
	attemptID                                 string
	submittedAt                               time.Time
}

func recordedAdminAICall(t *testing.T) adminAICallFixture {
	t.Helper()
	f := marketingConfirmationFixture(t)
	call := recordAdminAICallForFixture(t, f)
	f.h.router = assembledAdminRouter(t, f.options)
	return call
}

func recordAdminAICallForFixture(t *testing.T, f marketingConfirmationHTTPFixture) adminAICallFixture {
	t.Helper()
	return recordAdminAICallWithResult(t, f, "succeeded")
}

func recordAdminAICallWithResult(t *testing.T, f marketingConfirmationHTTPFixture, result string) adminAICallFixture {
	t.Helper()
	h := f.h
	f.grant(t, 1000)
	quote := f.quote(t, f.path, f.token, "ai-detail-quote")
	confirmation := h.call(identity.Merchant, "POST", confirmPath(f.path, quote), f.token, []byte(`{}`), "Idempotency-Key", "ai-detail-confirm")
	if confirmation.Code != http.StatusAccepted {
		t.Fatal(confirmation.Code, confirmation.Body.String())
	}
	var unit, job string
	if err := h.db.QueryRow(`SELECT r.billing_unit_id::text,j.id::text FROM workflow_runs r
		JOIN workflow_jobs j ON j.workspace_id=r.workspace_id AND j.run_id=r.id
		WHERE r.workspace_id=$1 AND r.video_task_id=$2 AND j.kind='stage_start'`, f.workspace.ID, f.admitted.VideoTaskID).Scan(&unit, &job); err != nil {
		t.Fatal(err)
	}
	submittedAt, finish := startReportProviderWaitWithResult(t, f, job, unit, strings.ToUpper(result))
	finish()
	var attemptID string
	if err := h.db.QueryRow(`SELECT id::text FROM ai_attempts WHERE workspace_id=$1 AND job_id=$2`, f.workspace.ID, job).Scan(&attemptID); err != nil {
		t.Fatal(err)
	}
	if err := h.transactions.WithinTx(context.Background(), func(tx *sql.Tx) error {
		store := aistore.New(tx)
		now := time.Now().UTC()
		external, err := ai.RecordExternalIdentityTx(context.Background(), store, f.workspace.ID, attemptID, "synthetic-report-attempt", now)
		if err != nil {
			return err
		}
		return ai.ObserveSubmissionTx(context.Background(), store, ai.SubmissionObservation{ID: kernel.NewID(),
			WorkspaceID: f.workspace.ID, AttemptID: attemptID, ExternalID: external.ExternalID, State: result, ObservedAt: now})
	}); err != nil {
		t.Fatal(err)
	}
	return adminAICallFixture{h: h, merchantToken: f.token, workspaceID: f.workspace.ID,
		taskID: f.admitted.VideoTaskID, jobID: job, attemptID: attemptID, submittedAt: submittedAt}
}

func TestAdminAICallDetailExposesSafeEvidenceWithCurrentPermission(t *testing.T) {
	f := recordedAdminAICall(t)
	h := f.h
	reader := h.admin("call-detail-reader@example.test", "ai_call.read")
	path := "/api/v1/admin/ai-calls/" + f.attemptID
	first := h.call(identity.Admin, "GET", path+"?limit=2", reader.token, nil)
	if first.Code != http.StatusOK || first.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("safe detail: %d %s", first.Code, first.Body.String())
	}
	type evidencePage struct {
		Items []struct {
			Sequence  string
			Direction string
		}
		NextSequence *string
	}
	var detail struct {
		Attempt struct {
			ID, WorkspaceID, JobID, Model, Status string
			SubmittedAt                           time.Time
		}
		TaskID   *string
		Evidence evidencePage
	}
	if err := json.Unmarshal(first.Body.Bytes(), &detail); err != nil || detail.Attempt.ID != f.attemptID || detail.Attempt.WorkspaceID != f.workspaceID ||
		detail.Attempt.JobID != f.jobID || detail.Attempt.Model == "" || detail.Attempt.Status != "succeeded" ||
		!detail.Attempt.SubmittedAt.Equal(f.submittedAt.UTC().Truncate(time.Microsecond)) || detail.TaskID != nil || len(detail.Evidence.Items) != 2 ||
		detail.Evidence.Items[0].Direction != "request" || detail.Evidence.Items[1].Direction != "response" || detail.Evidence.NextSequence == nil || *detail.Evidence.NextSequence != "2" {
		t.Fatalf("detail lost the original attempt or evidence order: %s", first.Body.String())
	}
	for _, private := range []string{"synthetic report timing", "synthetic.png", "fixture-only", "providerRequestKey", "accountRef", "traceId", "cost"} {
		if strings.Contains(first.Body.String(), private) {
			t.Fatalf("unapproved field exposed: %s", private)
		}
	}
	second := h.call(identity.Admin, "GET", fmt.Sprintf("%s?limit=2&after=%s", path, *detail.Evidence.NextSequence), reader.token, nil)
	if second.Code != http.StatusOK || json.Unmarshal(second.Body.Bytes(), &detail) != nil || len(detail.Evidence.Items) != 2 ||
		detail.Evidence.Items[0].Sequence != "3" || detail.Evidence.Items[1].Direction != "poll" || detail.Evidence.NextSequence != nil {
		t.Fatalf("read later observations: %d %s", second.Code, second.Body.String())
	}
	if other := h.call(identity.Admin, "GET", path+"?workspaceId="+kernel.NewID(), reader.token, nil); other.Code != http.StatusNotFound {
		t.Fatalf("attempt read with the wrong workspace: %d %s", other.Code, other.Body.String())
	}
	linkedReader := h.admin("call-task-reader@example.test", "ai_call.read", "video_task.read")
	linked := h.call(identity.Admin, "GET", path+"?workspaceId="+f.workspaceID, linkedReader.token, nil)
	if linked.Code != http.StatusOK || json.Unmarshal(linked.Body.Bytes(), &detail) != nil || detail.TaskID == nil || *detail.TaskID != f.taskID {
		t.Fatalf("authorized return path missing its original task: %d %s", linked.Code, linked.Body.String())
	}
	if merchant := h.call(identity.Admin, "GET", path, f.merchantToken, nil); merchant.Code != http.StatusUnauthorized {
		t.Fatalf("merchant session reached the admin read: %d", merchant.Code)
	}
	if _, err := h.db.Exec(`UPDATE admin_users SET permissions='["video_task.read","ai_payload.read","cost.read"]'::jsonb WHERE id=$1`, reader.session.UserID); err != nil {
		t.Fatal(err)
	}
	if revoked := h.call(identity.Admin, "GET", path, reader.token, nil); revoked.Code != http.StatusForbidden {
		t.Fatalf("revoked permission retained access: %d", revoked.Code)
	}
}

func recordUnknownCallExpense(t *testing.T, f adminAICallFixture) (string, string) {
	t.Helper()
	h, workspaceID, attemptID := f.h, f.workspaceID, f.attemptID
	ctx := context.Background()
	var expenseID, unitID string
	err := h.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		source, found, err := aireadmodel.NewCostQueries(tx).ReadCostSource(ctx, workspaceID, attemptID)
		if err != nil {
			return err
		}
		if !found {
			return kernel.ErrNotFound
		}
		unitID = source.UnitID
		estimated := "2.5"
		evidenceID := kernel.NewID()
		command := billing.CostCommand{WorkspaceID: workspaceID, SourceKind: "ai", SourceID: attemptID, Component: "generation",
			Kind: "observation", ActionID: kernel.NewID(), EvidenceID: evidenceID}
		receipt, err := billing.RecordCostTx(ctx, billingstore.New(tx), command, func(context.Context, billing.CostCommand) (billing.VerifiedCost, error) {
			return billing.VerifiedCost{PolicyRef: "test:call-policy",
				Origin: billing.CostOrigin{WorkspaceID: workspaceID, SourceKind: "ai", SourceID: attemptID, UnitID: unitID,
					Provider: source.Provider, AccountRef: source.AccountRef, Region: source.Region,
					RequestKey: source.RequestKey, Component: command.Component, OccurredAt: source.OccurredAt},
				CostObservation: billing.CostObservation{Currency: "USD", State: "unknown", Estimate: &estimated, Unit: "job",
					PriceRef: "test:call-price", SourceRef: "test:call-source", EvidenceID: evidenceID, OccurredAt: source.OccurredAt},
			}, nil
		})
		expenseID = receipt.Event.ID
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return expenseID, unitID
}

func TestAdminAICallCostsKeepOriginalExpenseAndFailClosedOnAudit(t *testing.T) {
	f := recordedAdminAICall(t)
	h, attemptID := f.h, f.attemptID
	expenseID, unitID := recordUnknownCallExpense(t, f)
	reader := h.admin("call-cost-reader@example.test", "ai_call.read", "cost.read")
	metadataReader := h.admin("call-metadata-reader@example.test", "ai_call.read")
	path := "/api/v1/admin/ai-calls/" + attemptID + "/costs?purpose=billing_review"
	response := h.call(identity.Admin, "GET", path, reader.token, nil)
	var view struct {
		BillingUnitID string
		Expenses      []struct {
			EventID, State, Currency string
			Actual                   *string
			Estimate                 *struct{ Amount string }
		}
	}
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" ||
		json.Unmarshal(response.Body.Bytes(), &view) != nil || view.BillingUnitID != unitID || len(view.Expenses) != 1 ||
		view.Expenses[0].EventID != expenseID || view.Expenses[0].State != "unknown" || view.Expenses[0].Currency != "USD" ||
		view.Expenses[0].Actual != nil || view.Expenses[0].Estimate == nil || view.Expenses[0].Estimate.Amount != "2.5" ||
		strings.Contains(response.Body.String(), "providerRequestKey") || strings.Contains(response.Body.String(), "netCredits") {
		t.Fatalf("cost view lost original expense or duplicated business Credits: %d %s", response.Code, response.Body.String())
	}
	if denied := h.call(identity.Admin, "GET", path, metadataReader.token, nil); denied.Code != http.StatusForbidden {
		t.Fatalf("metadata permission reached sensitive costs: %d %s", denied.Code, denied.Body.String())
	}
	var auditCount int
	if err := h.db.QueryRow(`SELECT count(*) FROM identity_audit
		WHERE action='ai_call.cost_read' AND target_id=$1 AND details->>'purpose'='billing_review'
		AND details->'eventIds' ? $2`, attemptID, expenseID).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("cost disclosure missing from the audit: %d %v", auditCount, err)
	}
	if _, err := h.db.Exec(`ALTER TABLE identity_audit ADD CONSTRAINT test_call_audit_rejected CHECK (action<>'ai_call.cost_read') NOT VALID`); err != nil {
		t.Fatal(err)
	}
	if denied := h.call(identity.Admin, "GET", path, reader.token, nil); denied.Code != http.StatusServiceUnavailable || strings.Contains(denied.Body.String(), expenseID) {
		t.Fatalf("sensitive cost was disclosed despite audit failure: %d %s", denied.Code, denied.Body.String())
	}
}

func TestAdminModelCostsUseTheSameOriginalExpenseAsTheCall(t *testing.T) {
	f := recordedAdminAICall(t)
	expenseID, _ := recordUnknownCallExpense(t, f)
	operator := f.h.admin("model-costs-reader@example.test", "cost.read")
	metadata := f.h.admin("model-costs-metadata@example.test", "ai_call.read")
	query := url.Values{"workspaceId": {f.workspaceID}, "timeZone": {"UTC"}, "purpose": {"billing_review"},
		"fromDate":   {f.submittedAt.UTC().AddDate(0, 0, -1).Format(time.DateOnly)},
		"beforeDate": {f.submittedAt.UTC().AddDate(0, 0, 1).Format(time.DateOnly)}}
	path := "/api/v1/admin/model-costs?" + query.Encode()
	response := f.h.call(identity.Admin, "GET", path, operator.token, nil)
	var period struct {
		AsOf     time.Time
		Expenses []struct {
			Model     string
			AttemptID *string
			Evidence  struct {
				EventID, State, Currency string
				Actual                   *string
				Estimate                 *struct{ Amount string }
			}
		}
	}
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" ||
		json.Unmarshal(response.Body.Bytes(), &period) != nil || period.AsOf.IsZero() || len(period.Expenses) != 1 ||
		period.Expenses[0].Evidence.EventID != expenseID || period.Expenses[0].Evidence.State != "unknown" || period.Expenses[0].Evidence.Currency != "USD" ||
		period.Expenses[0].Model == "" || period.Expenses[0].AttemptID != nil || period.Expenses[0].Evidence.Actual != nil ||
		period.Expenses[0].Evidence.Estimate == nil || period.Expenses[0].Evidence.Estimate.Amount != "2.5" {
		t.Fatalf("period costs changed or disclosed underlying calls: %d %s", response.Code, response.Body.String())
	}
	callOperator := f.h.admin("model-costs-call-reader@example.test", "ai_call.read", "cost.read")
	callPath := "/api/v1/admin/ai-calls/" + f.attemptID + "/costs?purpose=billing_review&asOf=" + url.QueryEscape(period.AsOf.Format(time.RFC3339Nano))
	call := f.h.call(identity.Admin, "GET", callPath, callOperator.token, nil)
	var callCost struct {
		AsOf     time.Time
		Expenses []json.RawMessage
	}
	var periodEvidence struct {
		Expenses []struct{ Evidence json.RawMessage }
	}
	if call.Code != http.StatusOK || json.Unmarshal(call.Body.Bytes(), &callCost) != nil || !callCost.AsOf.Equal(period.AsOf) ||
		len(callCost.Expenses) != 1 || json.Unmarshal(response.Body.Bytes(), &periodEvidence) != nil ||
		string(callCost.Expenses[0]) != string(periodEvidence.Expenses[0].Evidence) {
		t.Fatalf("original expense was projected differently at the same cutoff: %d %s", call.Code, call.Body.String())
	}
	taskOperator := f.h.admin("model-costs-task-reader@example.test", "video_task.read", "cost.read")
	taskInput, err := json.Marshal(map[string]any{"workspaceId": f.workspaceID, "fromDate": query.Get("fromDate"), "beforeDate": query.Get("beforeDate"),
		"timeZone": "UTC", "asOf": period.AsOf, "costPurpose": "billing_review", "filters": map[string]string{"taskId": f.taskID}})
	if err != nil {
		t.Fatal(err)
	}
	const taskReports = "/api/v1/admin/video-task-reports"
	created := f.h.call(identity.Admin, "POST", taskReports, taskOperator.token, taskInput, "Idempotency-Key", "three-cost-views")
	var report struct{ ID string }
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &report) != nil || report.ID == "" {
		t.Fatalf("create task report at the same cutoff: %d %s", created.Code, created.Body.String())
	}
	task := f.h.call(identity.Admin, "GET", taskReports+"/"+report.ID+"?limit=1", taskOperator.token, nil)
	var taskCost struct {
		Items []struct {
			ID           string
			CostEvidence []json.RawMessage
		}
	}
	if task.Code != http.StatusOK || json.Unmarshal(task.Body.Bytes(), &taskCost) != nil || len(taskCost.Items) != 1 ||
		taskCost.Items[0].ID != f.taskID || len(taskCost.Items[0].CostEvidence) != 1 ||
		string(taskCost.Items[0].CostEvidence[0]) != string(callCost.Expenses[0]) {
		t.Fatalf("task report changed the original expense at the same cutoff: %d %s", task.Code, task.Body.String())
	}
	if denied := f.h.call(identity.Admin, "GET", path, metadata.token, nil); denied.Code != http.StatusForbidden {
		t.Fatalf("metadata permission reached period costs: %d %s", denied.Code, denied.Body.String())
	}
	var audits int
	if err := f.h.db.QueryRow(`SELECT count(*) FROM identity_audit WHERE action='model_costs.read' AND target_id=$1
		AND details->>'purpose'='billing_review' AND details->'eventIds' ? $2`, f.workspaceID, expenseID).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("period expense disclosure lacked its audit record: %d %v", audits, err)
	}
	if _, err := f.h.db.Exec(`ALTER TABLE identity_audit ADD CONSTRAINT test_period_audit_rejected CHECK (action<>'model_costs.read') NOT VALID`); err != nil {
		t.Fatal(err)
	}
	if denied := f.h.call(identity.Admin, "GET", path, operator.token, nil); denied.Code != http.StatusServiceUnavailable || strings.Contains(denied.Body.String(), expenseID) {
		t.Fatalf("period costs were disclosed despite audit failure: %d %s", denied.Code, denied.Body.String())
	}
}

func TestAdminCostDrilldownKeepsFrozenExpenseWhenAnEarlierWriteCommitsLate(t *testing.T) {
	f := recordedAdminAICall(t)
	expenseID, _ := recordUnknownCallExpense(t, f)
	admin := f.h.admin("frozen-cost-reader@example.test", "ai_call.read", "cost.read", "video_task.read")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pending, err := f.h.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer pending.Rollback()
	source, found, err := aireadmodel.NewCostQueries(pending).ReadCostSource(ctx, f.workspaceID, f.attemptID)
	if err != nil || !found {
		t.Fatal("read original source", err)
	}
	actual, evidenceID := "3", kernel.NewID()
	receipt, err := billing.RecordCostTx(ctx, billingstore.New(pending), billing.CostCommand{
		WorkspaceID: f.workspaceID, SourceKind: "ai", SourceID: f.attemptID, Component: "generation",
		ExpectedRevision: 1, Kind: "observation", ActionID: kernel.NewID(), EvidenceID: evidenceID,
	}, func(context.Context, billing.CostCommand) (billing.VerifiedCost, error) {
		return billing.VerifiedCost{PolicyRef: "test:call-policy",
			Origin: billing.CostOrigin{WorkspaceID: f.workspaceID, SourceKind: "ai", SourceID: f.attemptID, UnitID: source.UnitID,
				Provider: source.Provider, AccountRef: source.AccountRef, Region: source.Region, RequestKey: source.RequestKey,
				Component: "generation", OccurredAt: source.OccurredAt},
			CostObservation: billing.CostObservation{Currency: "USD", State: "provider_reported", Actual: &actual, Unit: "job",
				SourceRef: "test:late-report", EvidenceID: evidenceID, OccurredAt: time.Now()},
		}, nil
	})
	if err != nil || receipt.Event.ID != expenseID {
		t.Fatal("write pending actual receipt", err)
	}
	from, before := f.submittedAt.UTC().AddDate(0, 0, -1).Format(time.DateOnly), f.submittedAt.UTC().AddDate(0, 0, 1).Format(time.DateOnly)
	reportInput, err := json.Marshal(map[string]any{"workspaceId": f.workspaceID, "fromDate": from, "beforeDate": before,
		"timeZone": "UTC", "costPurpose": "billing_review", "filters": map[string]string{"taskId": f.taskID}})
	if err != nil {
		t.Fatal(err)
	}
	response := f.h.call(identity.Admin, "POST", "/api/v1/admin/video-task-reports", admin.token, reportInput, "Idempotency-Key", "uncommitted-cost-report")
	var report struct {
		ID      string
		Summary struct{ AsOf time.Time }
	}
	if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &report) != nil || !receipt.RecordedAt.Before(report.Summary.AsOf) {
		t.Fatalf("could not freeze prior expense while receipt was uncommitted: %d %s", response.Code, response.Body.String())
	}
	if err := pending.Commit(); err != nil {
		t.Fatal(err)
	}
	const costs = "/api/v1/admin/ai-calls/"
	parameters := url.Values{"workspaceId": {f.workspaceID}, "asOf": {report.Summary.AsOf.Format(time.RFC3339Nano)}, "purpose": {"billing_review"}}
	open := f.h.call(identity.Admin, "GET", costs+f.attemptID+"/costs?"+parameters.Encode(), admin.token, nil)
	if open.Code != http.StatusOK || !strings.Contains(open.Body.String(), `"actual":"3"`) {
		t.Fatalf("historical reconstruction did not observe the newly committed receipt: %d %s", open.Code, open.Body.String())
	}
	parameters.Set("snapshotId", report.ID)
	parameters.Set("eventId", expenseID)
	call := f.h.call(identity.Admin, "GET", costs+f.attemptID+"/costs?"+parameters.Encode(), admin.token, nil)
	parameters.Set("fromDate", from)
	parameters.Set("beforeDate", before)
	parameters.Set("timeZone", "UTC")
	period := f.h.call(identity.Admin, "GET", "/api/v1/admin/model-costs?"+parameters.Encode(), admin.token, nil)
	for _, result := range []*httptest.ResponseRecorder{call, period} {
		if result.Code != http.StatusOK || !strings.Contains(result.Body.String(), `"actual":null`) ||
			!strings.Contains(result.Body.String(), `"snapshotId":"`+report.ID+`"`) {
			t.Fatalf("drilldown replaced the frozen expense: %d %s", result.Code, result.Body.String())
		}
	}
	other := f.h.admin("other-frozen-cost-reader@example.test", "ai_call.read", "cost.read", "video_task.read")
	if denied := f.h.call(identity.Admin, "GET", "/api/v1/admin/model-costs?"+parameters.Encode(), other.token, nil); denied.Code != http.StatusNotFound {
		t.Fatalf("another admin recovered the snapshot: %d %s", denied.Code, denied.Body.String())
	}
}

func TestAdminAICallListUsesSubmittedAttemptsAndIndependentPermissions(t *testing.T) {
	fixture := marketingConfirmationFixture(t)
	f := recordAdminAICallWithResult(t, fixture, "failed")
	f.h.router = assembledAdminRouter(t, fixture.options)
	ctx := context.Background()
	const replacementModel = "wan-fixture-replacement"
	owner, err := catalogtest.Admin(ctx, f.h.db, "call-fallback-publisher@example.test")
	if err != nil {
		t.Fatal(err)
	}
	const capability = "video.image_to_video"
	replacement, err := catalogtest.Publish(ctx, f.h.db, owner, catalogtest.Chain{Capability: capability,
		CapabilitySpec: catalogtest.ExecutionSpec(capability), CapabilityPublished: true, Route: true,
		RouteCode: "call-fallback", Model: replacementModel})
	if err != nil {
		t.Fatal(err)
	}
	var pendingID string
	if err := f.h.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := aistore.New(tx)
		first, found, err := store.FindAttempt(ctx, f.workspaceID, f.jobID, 1)
		if err != nil {
			return err
		}
		if !found {
			return kernel.ErrNotFound
		}
		if _, err := ai.RecordNativeUsageTx(ctx, store, ai.UsageObservation{WorkspaceID: f.workspaceID, AttemptID: first.ID,
			Capability: first.Selection.CapabilityCode, NativeUsage: ai.NativeUsage{VideoCount: 1, VideoSeconds: 3, ResolutionTier: 720}, ObservedAt: time.Now()}); err != nil {
			return err
		}
		input := first.AttemptInput
		input.Number = 2
		input.Selection.Model = replacementModel
		input.Selection.AssignmentID, input.Selection.AssignmentVersionID = replacement.AssignmentID, replacement.AssignmentVersionID
		input.Selection.RouteID, input.Selection.RouteVersionID = replacement.RouteID, replacement.RouteVersionID
		at := time.Now()
		pending, err := ai.PrepareAttemptTx(ctx, store, input, at)
		if err != nil {
			return err
		}
		pendingID = pending.ID
		permit, err := ai.BeginSubmissionTx(ctx, store, f.workspaceID, pendingID, at)
		if err != nil || !permit {
			return fmt.Errorf("prepare replacement submission: permit=%t, error=%v", permit, err)
		}
		replayed, err := ai.PrepareAttemptTx(ctx, store, input, at.Add(time.Microsecond))
		if err != nil || replayed.ID != pendingID || replayed.ProviderRequestKey != pending.ProviderRequestKey || pending.ProviderRequestKey == first.ProviderRequestKey {
			return fmt.Errorf("incorrect provider request key on attempt replay or model change: %v", err)
		}
		permit, err = ai.BeginSubmissionTx(ctx, store, f.workspaceID, pendingID, at)
		if err != nil || permit {
			return fmt.Errorf("replacement replay acquired a second submission permit: permit=%t, error=%v", permit, err)
		}
		if err := ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.workspaceID,
			AttemptID: pendingID, State: "unknown", ObservedAt: at}); err != nil {
			return err
		}
		external, err := ai.RecordExternalIdentityTx(ctx, store, f.workspaceID, pending.ID, "synthetic-pending-attempt", at)
		if err != nil {
			return err
		}
		if err := ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: f.workspaceID, AttemptID: pending.ID,
			State: "accepted", ExternalID: external.ExternalID, ObservedAt: at}); err != nil {
			return err
		}
		late := ai.EvidenceInput{WorkspaceID: f.workspaceID, AttemptID: first.ID, EventID: kernel.NewID(), Direction: ai.EvidenceCallback,
			ObservedAt: at.Add(time.Microsecond), Metadata: ai.EvidenceMetadata{Model: first.Selection.Model, ExternalID: "synthetic-report-attempt", ProviderState: "FAILED"}}
		callback, err := ai.RecordEvidenceTx(ctx, store, late)
		if err != nil {
			return err
		}
		replay, err := ai.RecordEvidenceTx(ctx, store, late)
		if err != nil || callback.ID != replay.ID || callback.Sequence != replay.Sequence {
			return fmt.Errorf("late callback replay did not reuse the original evidence: %v", err)
		}
		input.Number = 3
		_, err = ai.PrepareAttemptTx(ctx, store, input, at.Add(time.Microsecond))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	reader := f.h.admin("call-list-reader@example.test", "ai_call.read")
	costReader := f.h.admin("call-list-cost-reader@example.test", "ai_call.read", "cost.read")
	taskReader := f.h.admin("call-list-task-reader@example.test", "video_task.read", "cost.read")
	otherReader := f.h.admin("call-list-other-reader@example.test", "ai_call.read")
	path := "/api/v1/admin/ai-calls?fromDate=" + f.submittedAt.UTC().AddDate(0, 0, -1).Format(time.DateOnly) +
		"&beforeDate=" + f.submittedAt.UTC().AddDate(0, 0, 1).Format(time.DateOnly) + "&timeZone=UTC&workspaceId=" + f.workspaceID
	response := f.h.call(identity.Admin, "GET", path+"&limit=1", reader.token, nil)
	var page struct {
		Items []struct {
			ID, JobID, Model, Status, AccountRef, RouteVersionID, ExternalID string
			FirstResponseAt, FinishedAt                                      *time.Time
			Usage                                                            map[string]int
		}
		NextCursor *string
	}
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" ||
		json.Unmarshal(response.Body.Bytes(), &page) != nil || len(page.Items) != 1 ||
		page.Items[0].ID != pendingID || page.Items[0].Model != replacementModel || page.Items[0].RouteVersionID != replacement.RouteVersionID ||
		page.Items[0].Status != "accepted" || page.Items[0].FinishedAt != nil ||
		page.Items[0].FirstResponseAt != nil || page.Items[0].Usage != nil || page.NextCursor == nil {
		t.Fatalf("the latest submitted attempt or its cursor is missing: %d %s", response.Code, response.Body.String())
	}
	cursor := url.QueryEscape(*page.NextCursor)
	response = f.h.call(identity.Admin, "GET", path+"&limit=1&cursor="+cursor, reader.token, nil)
	if response.Code != http.StatusOK ||
		json.Unmarshal(response.Body.Bytes(), &page) != nil || len(page.Items) != 1 ||
		page.Items[0].ID != f.attemptID || page.Items[0].JobID != f.jobID || page.Items[0].Model == replacementModel || page.Items[0].Status != "failed" ||
		page.Items[0].AccountRef == "" || page.Items[0].RouteVersionID == "" || page.Items[0].ExternalID != "synthetic-report-attempt" ||
		page.Items[0].FirstResponseAt == nil || page.Items[0].FinishedAt == nil || page.NextCursor != nil ||
		page.Items[0].Usage["video_seconds"] != 3 || page.Items[0].Usage["videos"] != 1 ||
		strings.Contains(response.Body.String(), "providerRequestKey") || strings.Contains(response.Body.String(), "billingUnitId") {
		t.Fatalf("submitted attempts or authorized metadata missing: %d %s", response.Code, response.Body.String())
	}
	detail := f.h.call(identity.Admin, "GET", "/api/v1/admin/ai-calls/"+f.attemptID, reader.token, nil)
	if detail.Code != http.StatusOK || strings.Count(detail.Body.String(), `"direction":"callback"`) != 1 ||
		strings.Contains(detail.Body.String(), replacementModel) {
		t.Fatalf("the original failed attempt lost its own model or late callback: %d %s", detail.Code, detail.Body.String())
	}
	if invalid := f.h.call(identity.Admin, "GET", path+"&cursor="+cursor+"&jobId="+f.jobID, reader.token, nil); invalid.Code != http.StatusBadRequest {
		t.Fatalf("a cursor accepted different filters: %d %s", invalid.Code, invalid.Body.String())
	}
	if invalid := f.h.call(identity.Admin, "GET", path+"&cursor="+cursor, otherReader.token, nil); invalid.Code != http.StatusBadRequest {
		t.Fatalf("a cursor accepted a different reader: %d %s", invalid.Code, invalid.Body.String())
	}
	if denied := f.h.call(identity.Admin, "GET", path, taskReader.token, nil); denied.Code != http.StatusForbidden {
		t.Fatalf("unrelated permissions reached call metadata: %d %s", denied.Code, denied.Body.String())
	}
	if invalid := f.h.call(identity.Admin, "GET", path+"&limit=101", reader.token, nil); invalid.Code != http.StatusBadRequest {
		t.Fatalf("unbounded page accepted: %d %s", invalid.Code, invalid.Body.String())
	}
	_, unitID := recordUnknownCallExpense(t, f)
	costPath := path + "&costPurpose=billing_review"
	authorized := f.h.call(identity.Admin, "GET", costPath, costReader.token, nil)
	var costPage struct {
		Items []struct {
			ID    string
			Costs *struct {
				BillingUnitID    string
				OriginalExpenses []struct {
					Estimated, KnownActual *string
					UnknownCount           int
				}
			}
		}
	}
	if authorized.Code != http.StatusOK || json.Unmarshal(authorized.Body.Bytes(), &costPage) != nil || len(costPage.Items) != 2 ||
		costPage.Items[0].Costs == nil || len(costPage.Items[0].Costs.OriginalExpenses) != 0 ||
		costPage.Items[1].Costs == nil || costPage.Items[1].Costs.BillingUnitID != unitID || len(costPage.Items[1].Costs.OriginalExpenses) != 1 ||
		costPage.Items[1].Costs.OriginalExpenses[0].KnownActual != nil || costPage.Items[1].Costs.OriginalExpenses[0].UnknownCount != 1 {
		t.Fatalf("no-record and unknown cost became indistinguishable: %d %s", authorized.Code, authorized.Body.String())
	}
	if denied := f.h.call(identity.Admin, "GET", costPath, reader.token, nil); denied.Code != http.StatusForbidden {
		t.Fatalf("list disclosed cost without cost permission: %d %s", denied.Code, denied.Body.String())
	}
}
