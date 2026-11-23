package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"dianying.local/backend/internal/identity"
)

func TestAdminVideoTaskListFinancialSummaryRequiresAuditedCostRead(t *testing.T) {
	f := recordedAdminAICall(t)
	eventID, _ := recordUnknownCallExpense(t, f)
	reader := f.h.admin("task-list-finance-denied@example.test", "video_task.read")
	operator := f.h.admin("task-list-finance@example.test", "video_task.read", "cost.read")
	path := "/api/v1/admin/video-tasks?taskId=" + f.taskID
	read := f.h.call(identity.Admin, "GET", path, reader.token, nil)
	if read.Code != 200 || strings.Contains(read.Body.String(), "finances") || strings.Contains(read.Body.String(), eventID) {
		t.Fatalf("ordinary list exposed cost information: %d %s", read.Code, read.Body.String())
	}
	path += "&costPurpose=operations_review"
	denied := f.h.call(identity.Admin, "GET", path, reader.token, nil)
	if denied.Code != 403 || strings.Contains(denied.Body.String(), eventID) {
		t.Fatalf("task-only reader received finance data: %d %s", denied.Code, denied.Body.String())
	}
	got := f.h.call(identity.Admin, "GET", path, operator.token, nil)
	var page struct {
		Items []struct {
			Finances *struct {
				SettlementStates []string
				Expenses         []struct {
					EventID, Currency, State string
					Actual                   *string
				}
			}
		}
	}
	if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &page) != nil || len(page.Items) != 1 || page.Items[0].Finances == nil {
		t.Fatalf("authorized finance list has no summary: %d %s", got.Code, got.Body.String())
	}
	finances := page.Items[0].Finances
	if len(finances.Expenses) != 1 || finances.Expenses[0].EventID != eventID ||
		finances.Expenses[0].State != "unknown" || finances.Expenses[0].Currency != "USD" ||
		finances.Expenses[0].Actual != nil || len(finances.SettlementStates) != 1 || finances.SettlementStates[0] != "open" {
		t.Fatalf("unexpected financial summary: %+v", finances)
	}
	var audits int
	if err := f.h.db.QueryRow(`SELECT count(*) FROM identity_audit WHERE action='video_task.list_cost_read'
		AND details->>'purpose'='operations_review' AND details->'eventIds' ? $1`, eventID).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("missing list disclosure audit: %d %v", audits, err)
	}
	if _, err := f.h.db.Exec(`ALTER TABLE identity_audit ADD CONSTRAINT test_task_list_audit_failure CHECK (action<>'video_task.list_cost_read') NOT VALID`); err != nil {
		t.Fatal(err)
	}
	if failed := f.h.call(identity.Admin, "GET", path, operator.token, nil); failed.Code != 503 || strings.Contains(failed.Body.String(), eventID) {
		t.Fatalf("list disclosed without an audit: %d %s", failed.Code, failed.Body.String())
	}
}
