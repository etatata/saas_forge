package monitoring

import (
	"context"
	"time"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring/permissions"
)

type CostPeriodFilter struct {
	WorkspaceID, FromDate, BeforeDate, TimeZone, Purpose string
	AsOf                                                 *time.Time
	Snapshot                                             *CostSnapshotRef
}

type PeriodExpense struct {
	Evidence  TaskReportCostEvidence `json:"evidence"`
	Provider  string                 `json:"provider"`
	Model     string                 `json:"model"`
	AttemptID *string                `json:"attemptId"`
}

type CostPeriod struct {
	AsOf          time.Time             `json:"asOf"`
	SourceReadAt  time.Time             `json:"sourceReadAt"`
	Expenses      []PeriodExpense       `json:"expenses"`
	Totals        []TaskReportCostTotal `json:"originalExpenses"`
	LinkedCredits TaskReportCostCredits `json:"linkedCredits"`
	SnapshotID    string                `json:"snapshotId,omitempty"`
}

func CostPeriodFromBilling(asOf time.Time, report billing.CostReport, models map[string]string, showAttempts bool) CostPeriod {
	view := CostPeriod{AsOf: asOf, SourceReadAt: report.SourceReadAt, Totals: taskReportCostTotals(report.Totals),
		Expenses: make([]PeriodExpense, 0, len(report.Rows)),
		LinkedCredits: TaskReportCostCredits{Settled: report.Credits.Settled, Returned: report.Credits.Returned,
			Net: report.Credits.Net, LedgerCount: report.Credits.LedgerCount},
	}
	for _, row := range report.Rows {
		source := row.Event.Origin
		expense := PeriodExpense{Evidence: expenseWithShares(row), Provider: source.Provider}
		if source.SourceKind == "ai" {
			expense.Model = models[source.SourceID]
			if showAttempts {
				expense.AttemptID = &source.SourceID
			}
		}
		view.Expenses = append(view.Expenses, expense)
	}
	return view
}

func (s *Calls) ReadCostPeriod(ctx context.Context, query CostPeriodFilter) (CostPeriod, error) {
	if s == nil || s.within == nil {
		return CostPeriod{}, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var output CostPeriod
	err := s.within(ctx, permissions.CostRead, func(reader CallReader) error {
		if !resourceID.MatchString(query.WorkspaceID) || !validTaskReportCostPurpose(query.Purpose) || !query.Snapshot.valid() {
			return kernel.ErrInvalid
		}
		windows, err := taskDateWindows(query.FromDate, query.BeforeDate, query.TimeZone)
		if err != nil {
			return err
		}
		output, err = reader.PeriodCosts(ctx, query, windows)
		return err
	})
	if err != nil {
		return CostPeriod{}, err
	}
	return output, nil
}
