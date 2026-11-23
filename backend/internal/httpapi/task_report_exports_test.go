package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	aireadmodel "dianying.local/backend/internal/ai/readmodel"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

func TestAdminTaskReportExportRechecksOwnerAndCurrentPermission(t *testing.T) {
	f := recordedAdminAICall(t)
	expense, _ := recordUnknownCallExpense(t, f)
	owner := f.h.admin("report-export-owner@example.test", "video_task.read", "cost.read", "task_monitor.export")
	other := f.h.admin("report-export-other@example.test", "video_task.read", "cost.read", "task_monitor.export")
	input, err := json.Marshal(map[string]any{
		"workspaceId": f.workspaceID, "fromDate": f.submittedAt.UTC().AddDate(0, 0, -1).Format(time.DateOnly),
		"beforeDate": f.submittedAt.UTC().AddDate(0, 0, 1).Format(time.DateOnly), "timeZone": "UTC",
		"costPurpose": "operations_review", "filters": map[string]string{"taskId": f.taskID},
	})
	if err != nil {
		t.Fatal(err)
	}
	const reports = "/api/v1/admin/video-task-reports"
	created := f.h.call(identity.Admin, "POST", reports, owner.token, input, "Idempotency-Key", "export-source-report")
	var report struct{ ID string }
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &report) != nil || report.ID == "" {
		t.Fatalf("create source report: %d %s", created.Code, created.Body.String())
	}
	path := reports + "/" + report.ID + "/exports"
	prepare := func(token, fields string) *httptest.ResponseRecorder {
		return f.h.call(identity.Admin, "POST", path, token, []byte(`{"fields":"`+fields+`","purpose":"operations_review"}`))
	}
	body := `{"fields":"costs","purpose":"operations_review"}`
	prepared := prepare(owner.token, "costs")
	var ticket struct{ ID, ReportID, Fields string }
	if prepared.Code != http.StatusCreated || json.Unmarshal(prepared.Body.Bytes(), &ticket) != nil ||
		ticket.ID == "" || ticket.ReportID != report.ID || ticket.Fields != "costs" {
		t.Fatalf("generate private export: %d %s", prepared.Code, prepared.Body.String())
	}
	repeated := f.h.call(identity.Admin, "POST", path, owner.token, []byte(body))
	if repeated.Code != http.StatusCreated || repeated.Body.String() != prepared.Body.String() {
		t.Fatalf("retry did not reuse the same report and fields: %d %s", repeated.Code, repeated.Body.String())
	}
	download := path + "/" + ticket.ID
	got := f.h.call(identity.Admin, "GET", download, owner.token, nil)
	if got.Code != http.StatusOK || !strings.HasPrefix(got.Header().Get("Content-Type"), "text/csv") ||
		got.Header().Get("Cache-Control") != "no-store" || !strings.Contains(got.Body.String(), expense) {
		t.Fatalf("download unchanged snapshot: %d", got.Code)
	}
	recordExportExpenseRevision(t, f)
	updated := f.h.call(identity.Admin, "POST", reports, owner.token, input, "Idempotency-Key", "export-updated-report")
	var latest struct{ ID string }
	if updated.Code != http.StatusCreated || json.Unmarshal(updated.Body.Bytes(), &latest) != nil || latest.ID == "" || latest.ID == report.ID {
		t.Fatalf("create report after the expense revision: %d", updated.Code)
	}
	updatedPath := reports + "/" + latest.ID + "/exports"
	updatedExport := f.h.call(identity.Admin, "POST", updatedPath, owner.token, []byte(body))
	var latestTicket struct{ ID string }
	if updatedExport.Code != http.StatusCreated || json.Unmarshal(updatedExport.Body.Bytes(), &latestTicket) != nil || latestTicket.ID == "" {
		t.Fatalf("prepare export after the expense revision: %d", updatedExport.Code)
	}
	latestCSV := f.h.call(identity.Admin, "GET", updatedPath+"/"+latestTicket.ID, owner.token, nil)
	if latestCSV.Code != http.StatusOK || !strings.Contains(latestCSV.Body.String(), expense+",2,provider_reported,USD,3.125,") {
		t.Fatalf("new export must include the recorded actual expense: %d", latestCSV.Code)
	}
	repeated = prepare(owner.token, "costs")
	replayedCSV := f.h.call(identity.Admin, "GET", download, owner.token, nil)
	if repeated.Code != http.StatusCreated || repeated.Body.String() != prepared.Body.String() ||
		replayedCSV.Code != http.StatusOK || replayedCSV.Body.String() != got.Body.String() {
		t.Fatalf("previous export changed after the expense revision: prepare=%d download=%d", repeated.Code, replayedCSV.Code)
	}
	if denied := f.h.call(identity.Admin, "GET", download, other.token, nil); denied.Code != http.StatusNotFound {
		t.Fatalf("another admin downloaded a private export: %d", denied.Code)
	}
	if _, err := f.h.db.Exec(`UPDATE admin_users SET permissions='["video_task.read","task_monitor.export"]'::jsonb WHERE id=$1`, owner.session.UserID); err != nil {
		t.Fatal(err)
	}
	if denied := f.h.call(identity.Admin, "GET", download, owner.token, nil); denied.Code != http.StatusForbidden || strings.Contains(denied.Body.String(), expense) {
		t.Fatalf("past export survived cost revocation: %d", denied.Code)
	}
	if denied := prepare(owner.token, "costs"); denied.Code != http.StatusForbidden {
		t.Fatalf("cost revocation did not block preparation: %d", denied.Code)
	}
	metadata := prepare(owner.token, "tasks")
	if metadata.Code != http.StatusCreated || json.Unmarshal(metadata.Body.Bytes(), &ticket) != nil {
		t.Fatalf("authorized metadata export: %d %s", metadata.Code, metadata.Body.String())
	}
	clean := f.h.call(identity.Admin, "GET", path+"/"+ticket.ID, owner.token, nil)
	if clean.Code != http.StatusOK || strings.Contains(clean.Body.String(), expense) || strings.Contains(clean.Body.String(), "cost_event_id") {
		t.Fatalf("metadata export disclosed costs: %d", clean.Code)
	}
	var auditCount int
	if err := f.h.db.QueryRow(`SELECT count(*) FROM identity_audit
		WHERE action='task_report.export' AND target_id=$1 AND details->>'reportId'=$2
		AND details->>'fields'='tasks' AND details->>'purpose'='operations_review'`, ticket.ID, report.ID).Scan(&auditCount); err != nil || auditCount != 2 {
		t.Fatalf("both preparation and download must record their scope: %d %v", auditCount, err)
	}
	if _, err := f.h.db.Exec(`ALTER TABLE identity_audit ADD CONSTRAINT test_report_export_audit_rejected CHECK (action<>'task_report.export') NOT VALID`); err != nil {
		t.Fatal(err)
	}
	if denied := f.h.call(identity.Admin, "GET", path+"/"+ticket.ID, owner.token, nil); denied.Code != http.StatusServiceUnavailable || denied.Header().Get("Content-Disposition") != "" {
		t.Fatalf("export was delivered without its audit record: %d", denied.Code)
	}
	if denied := prepare(owner.token, "tasks"); denied.Code != http.StatusServiceUnavailable || strings.Contains(denied.Body.String(), ticket.ID) {
		t.Fatalf("export was issued without its audit record: %d", denied.Code)
	}
	if _, err := f.h.db.Exec(`UPDATE admin_users SET permissions='["video_task.read"]'::jsonb WHERE id=$1`, owner.session.UserID); err != nil {
		t.Fatal(err)
	}
	if denied := f.h.call(identity.Admin, "GET", path+"/"+ticket.ID, owner.token, nil); denied.Code != http.StatusForbidden {
		t.Fatalf("past download survived export permission revocation: %d", denied.Code)
	}
}

func recordExportExpenseRevision(t *testing.T, f adminAICallFixture) {
	t.Helper()
	ctx := context.Background()
	err := f.h.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		source, found, err := aireadmodel.NewCostQueries(tx).ReadCostSource(ctx, f.workspaceID, f.attemptID)
		if err != nil {
			return err
		}
		if !found {
			return kernel.ErrNotFound
		}
		actual, evidenceID := "3.125", kernel.NewID()
		_, err = billing.RecordCostTx(ctx, billingstore.New(tx), billing.CostCommand{
			WorkspaceID: f.workspaceID, SourceKind: "ai", SourceID: f.attemptID, Component: "generation",
			ExpectedRevision: 1, Kind: "observation", ActionID: kernel.NewID(), EvidenceID: evidenceID,
		}, func(context.Context, billing.CostCommand) (billing.VerifiedCost, error) {
			return billing.VerifiedCost{PolicyRef: "test:call-policy",
				Origin: billing.CostOrigin{WorkspaceID: f.workspaceID, SourceKind: "ai", SourceID: f.attemptID, UnitID: source.UnitID,
					Provider: source.Provider, AccountRef: source.AccountRef, Region: source.Region, RequestKey: source.RequestKey,
					Component: "generation", OccurredAt: source.OccurredAt},
				CostObservation: billing.CostObservation{Currency: "USD", State: "provider_reported", Actual: &actual, Unit: "job",
					SourceRef: "test:export-late-invoice", EvidenceID: evidenceID, OccurredAt: time.Now()},
			}, nil
		})
		return err
	})
	if err != nil {
		t.Fatalf("record fixture expense revision: %v", err)
	}
}
