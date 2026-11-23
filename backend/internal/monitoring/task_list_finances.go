package monitoring

import (
	"context"
	"slices"
	"time"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/workflow"
)

type TaskListFinances struct {
	SettlementStates []string                 `json:"settlementStates"`
	Expenses         []TaskReportCostEvidence `json:"expenses"`
	Credits          *TaskReportCostCredits   `json:"linkedCredits,omitempty"`
}

type TaskListFinanceReader interface {
	ReadListFinances(context.Context, []TaskSummary, time.Time, string) error
}

func SetTaskListFinances(tasks []TaskSummary, items []TaskReportItem, source TaskReportCostSource, settlement map[string]string, purpose string) error {
	if _, err := freezeTaskReportCosts(items, source, purpose); err != nil {
		return err
	}
	type creditGroup struct {
		units    map[string]string
		postings []billing.CostLedger
	}
	groups := make(map[workflow.CostReportTask]*creditGroup)
	postings := make(map[string][]billing.CostLedger)
	for _, posting := range source.Costs.CreditPostings {
		postings[posting.UnitID] = append(postings[posting.UnitID], posting)
	}
	for _, run := range source.Runs {
		if !run.OwnsCredits {
			continue
		}
		group := groups[run.CostReportTask]
		if group == nil {
			group = &creditGroup{units: make(map[string]string)}
			groups[run.CostReportTask] = group
		}
		if _, seen := group.units[run.UnitID]; !seen {
			group.units[run.UnitID] = settlement[run.UnitID]
			group.postings = append(group.postings, postings[run.UnitID]...)
		}
	}
	for i, item := range items {
		finances := &TaskListFinances{SettlementStates: []string{}, Expenses: item.CostEvidence}
		if finances.Expenses == nil {
			finances.Expenses = []TaskReportCostEvidence{}
		}
		key := workflow.CostReportTask{WorkspaceID: item.WorkspaceID, TaskID: item.ID}
		if group := groups[key]; group != nil {
			for _, status := range group.units {
				if status != "" {
					finances.SettlementStates = append(finances.SettlementStates, status)
				}
			}
			slices.Sort(finances.SettlementStates)
			finances.SettlementStates = slices.Compact(finances.SettlementStates)
			credits, err := billing.SummarizeCostCredits(group.postings)
			if err != nil {
				return err
			}
			finances.Credits = &TaskReportCostCredits{Settled: credits.Settled, Returned: credits.Returned, Net: credits.Net, LedgerCount: credits.LedgerCount}
		}
		tasks[i].Finances = finances
	}
	return nil
}
