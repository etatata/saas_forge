package monitoring

import (
	"bytes"
	"context"
	"encoding/csv"
	"strings"
	"testing"
	"time"
)

func TestTaskReportCSVKeepsExactCostsAndEscapesFormulaCells(t *testing.T) {
	value := "123456789012345678.000000000000000001"
	correction := "-0.000000000000000001"
	report := TaskReport{ID: "64dc6258-c24a-4a6b-a3ad-b62fa098a3a9", FromDate: "2026-11-01", BeforeDate: "2026-11-02",
		TimeZone: "UTC", CriteriaVersion: "task-outcomes-v4", Summary: TaskOutcomeSummary{AsOf: time.Unix(100, 0).UTC()}}
	items := []TaskReportItem{{ID: "task-1", Outcome: "failed", CostEvidence: []TaskReportCostEvidence{{
		EventID: "expense-1", Revision: 2, State: "provider_reported", Currency: "USD", Actual: &value,
		SourceRef: "\u200b\t=HYPERLINK(\"fixture\")", AllocationState: "current",
		Adjustment: &TaskReportCostAdjustment{PreviousCurrency: "USD", Delta: &correction},
	}}}}
	for _, includeCosts := range []bool{false, true} {
		data, err := encodeTaskReportCSV(context.Background(), report, items, includeCosts)
		if err != nil {
			t.Fatal(err)
		}
		if !includeCosts {
			for _, private := range []string{"expense-1", "USD", value, correction, "cost_event_id", "HYPERLINK"} {
				if bytes.Contains(data, []byte(private)) {
					t.Fatalf("metadata export included %q", private)
				}
			}
			continue
		}
		rows, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
		if err != nil || len(rows) != 2 {
			t.Fatalf("invalid CSV rows: %q %v", data, err)
		}
		cells := make(map[string]string, len(rows[0]))
		for index, key := range rows[0] {
			cells[key] = rows[1][index]
		}
		if cells["cost_actual"] != value || cells["cost_adjustment_delta"] != correction || cells["cost_currency"] != "USD" ||
			cells["cost_state"] != "provider_reported" || cells["snapshot_as_of"] != "1970-01-01T00:01:40Z" ||
			!strings.HasPrefix(cells["cost_source"], "'\u200b\t=") {
			t.Fatalf("CSV changed exact or unsafe cells: %q", cells)
		}
	}
}

func TestTaskReportCSVEmitsOneOriginalExpenseAndEachFrozenShare(t *testing.T) {
	actual := "5.000000000000000001"
	first := TaskReportCostEvidence{EventID: "expense-1", Revision: 3, State: "reconciled", Currency: "USD", Actual: &actual,
		AllocationState: "current", EffectiveShares: []TaskReportCostShare{{UnitID: "unit-a", Amount: "2.000000000000000001"}, {UnitID: "unit-b", Amount: "1"}}}
	second := first
	second.EffectiveShares = []TaskReportCostShare{{UnitID: "unit-c", Amount: "2"}}
	items := []TaskReportItem{{ID: "task-1", CostEvidence: []TaskReportCostEvidence{first}}, {ID: "task-2", CostEvidence: []TaskReportCostEvidence{second}}}
	data, err := encodeTaskReportCSV(context.Background(), TaskReport{}, items, true)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
	if err != nil || len(rows) != 4 {
		t.Fatalf("expected one row per frozen share: %q %v", data, err)
	}
	columns := make(map[string]int, len(rows[0]))
	for index, key := range rows[0] {
		columns[key] = index
	}
	for _, name := range []string{"cost_actual", "cost_share_unit_id", "cost_share_actual"} {
		if _, exists := columns[name]; !exists {
			t.Fatal("missing column", name)
		}
	}
	for i, expect := range []struct{ task, total, unit, share string }{
		{"task-1", actual, "unit-a", "2.000000000000000001"}, {"task-1", "", "unit-b", "1"}, {"task-2", "", "unit-c", "2"},
	} {
		row := rows[i+1]
		if row[columns["task_id"]] != expect.task || row[columns["cost_event_id"]] != "expense-1" ||
			row[columns["cost_actual"]] != expect.total || row[columns["cost_share_unit_id"]] != expect.unit || row[columns["cost_share_actual"]] != expect.share {
			t.Fatalf("incorrect shared allocation row: %v", row)
		}
	}
}
