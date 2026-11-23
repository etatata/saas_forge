package monitoring

import (
	"context"
	"time"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring/permissions"
)

type CallCosts struct {
	BillingUnitID string                   `json:"billingUnitId"`
	AsOf          time.Time                `json:"asOf"`
	SourceReadAt  time.Time                `json:"sourceReadAt"`
	Expenses      []TaskReportCostEvidence `json:"expenses"`
	Totals        []TaskReportCostTotal    `json:"originalExpenses"`
	SnapshotID    string                   `json:"snapshotId,omitempty"`
}

type CostSnapshotRef struct{ ID, EventID string }

func (ref *CostSnapshotRef) valid() bool {
	return ref == nil || resourceID.MatchString(ref.ID) && resourceID.MatchString(ref.EventID)
}

func CallCostsFromBilling(unitID string, asOf time.Time, report billing.CostReport) CallCosts {
	view := CallCosts{
		BillingUnitID: unitID, AsOf: asOf, SourceReadAt: report.SourceReadAt,
		Expenses: make([]TaskReportCostEvidence, 0, len(report.Rows)),
		Totals:   taskReportCostTotals(report.Totals),
	}
	for _, row := range report.Rows {
		view.Expenses = append(view.Expenses, expenseWithShares(row))
	}
	return view
}

func expenseWithShares(row billing.CostReportRow) TaskReportCostEvidence {
	evidence := taskReportCostEvidence(row)
	if row.AllocationState == "current" && row.Allocation != nil {
		for _, share := range row.Allocation.Shares {
			evidence.EffectiveShares = append(evidence.EffectiveShares, TaskReportCostShare{UnitID: share.UnitID, Amount: share.Amount})
		}
	}
	return evidence
}

func (service *Calls) ReadCosts(ctx context.Context, workspaceID, attemptID, purpose string, asOf *time.Time, snapshot *CostSnapshotRef) (CallCosts, error) {
	if service == nil || service.within == nil {
		return CallCosts{}, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var output CallCosts
	err := service.within(ctx, permissions.AICallRead, func(reader CallReader) error {
		if err := reader.AuthorizeCost(ctx); err != nil {
			return err
		}
		if !resourceID.MatchString(attemptID) || workspaceID != "" && !resourceID.MatchString(workspaceID) || !validTaskReportCostPurpose(purpose) || !snapshot.valid() {
			return kernel.ErrInvalid
		}
		attempt, found, err := reader.SubmittedAttempt(ctx, workspaceID, attemptID)
		if err != nil {
			return err
		}
		if !found {
			return kernel.ErrNotFound
		}
		output, err = reader.CallCosts(ctx, attempt, purpose, asOf, snapshot)
		return err
	})
	if err != nil {
		return CallCosts{}, err
	}
	return output, nil
}
