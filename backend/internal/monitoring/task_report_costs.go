package monitoring

import (
	"context"
	"fmt"
	"time"

	"dianying.local/backend/internal/ai"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

type TaskReportCostSource struct {
	Costs    billing.CostReport
	Runs     []workflow.CostReportRun
	Attempts []ai.CostReportAttempt
}

type TaskReportCosts struct {
	Purpose         string                `json:"purpose"`
	CriteriaVersion string                `json:"criteriaVersion"`
	ExpenseCount    int                   `json:"expenseCount"`
	Original        []TaskReportCostTotal `json:"originalExpenses"`
	Credits         TaskReportCostCredits `json:"linkedCredits"`
}

type TaskReportCostTotal struct {
	Currency          string  `json:"currency"`
	Estimated         *string `json:"estimated"`
	KnownActual       *string `json:"knownActual"`
	Reported          *string `json:"reported"`
	Reconciled        *string `json:"reconciled"`
	Unallocated       *string `json:"unallocated"`
	CNYKnown          *string `json:"cnyKnown"`
	UnknownCount      int64   `json:"unknownCount"`
	AllocationPending int64   `json:"allocationPending"`
	FXUnknownCount    int64   `json:"fxUnknownCount"`
}

type TaskReportCostCredits struct {
	Settled     string `json:"settled"`
	Returned    string `json:"returned"`
	Net         string `json:"net"`
	LedgerCount int    `json:"ledgerCount"`
}

type TaskReportCostEvidence struct {
	EventID                string                    `json:"eventId"`
	Revision               int64                     `json:"revision"`
	SourceKind             string                    `json:"sourceKind"`
	SourceRef              string                    `json:"sourceRef"`
	EvidenceID             string                    `json:"evidenceId"`
	PriceRef               string                    `json:"priceRef"`
	Unit                   string                    `json:"unit"`
	Quantity               *string                   `json:"quantity"`
	State                  string                    `json:"state"`
	Currency               string                    `json:"currency"`
	Actual                 *string                   `json:"actual"`
	FX                     *TaskReportCostFX         `json:"fx,omitempty"`
	Estimate               *TaskReportCostEstimate   `json:"estimate,omitempty"`
	AllocationState        string                    `json:"allocationState"`
	AllocationVersion      int64                     `json:"allocationVersion,omitempty"`
	AllocationCostRevision int64                     `json:"allocationCostRevision,omitempty"`
	EffectiveShares        []TaskReportCostShare     `json:"effectiveShares,omitempty"`
	OccurredAt             *time.Time                `json:"occurredAt,omitempty"`
	Adjustment             *TaskReportCostAdjustment `json:"adjustment,omitempty"`
}

type TaskReportCostAdjustment struct {
	PreviousCurrency string  `json:"previousCurrency"`
	PreviousActual   *string `json:"previousActual"`
	Delta            *string `json:"delta"`
	ReasonCode       string  `json:"reasonCode"`
}

type TaskReportCostFX struct {
	RateCNY    string    `json:"rateCny"`
	SourceRef  string    `json:"sourceRef"`
	EvidenceID string    `json:"evidenceId"`
	OccurredAt time.Time `json:"occurredAt"`
}

type TaskReportCostEstimate struct {
	Revision   int64             `json:"revision"`
	Currency   string            `json:"currency"`
	Amount     string            `json:"amount"`
	SourceRef  string            `json:"sourceRef"`
	EvidenceID string            `json:"evidenceId"`
	PriceRef   string            `json:"priceRef"`
	FX         *TaskReportCostFX `json:"fx,omitempty"`
}

func taskReportFX(fx *billing.CostFX) *TaskReportCostFX {
	if fx == nil {
		return nil
	}
	return &TaskReportCostFX{RateCNY: fx.RateCNY, SourceRef: fx.SourceRef, EvidenceID: fx.EvidenceID, OccurredAt: fx.OccurredAt}
}

type TaskReportCostShare struct {
	UnitID string `json:"unitId"`
	Amount string `json:"amount"`
}

func validTaskReportCostPurpose(purpose string) bool {
	return purpose == "operations_review" || purpose == "billing_review"
}

func taskReportCostTotals(totals []billing.CostTotal) []TaskReportCostTotal {
	output := make([]TaskReportCostTotal, 0, len(totals))
	for _, total := range totals {
		output = append(output, TaskReportCostTotal{
			Currency: total.Currency, Estimated: total.Estimate, KnownActual: total.KnownActual,
			Reported: total.Reported, Reconciled: total.Reconciled, Unallocated: total.Unallocated, CNYKnown: total.CNYKnown,
			UnknownCount: total.UnknownCount, AllocationPending: total.AllocationPending, FXUnknownCount: total.FXUnknownCount,
		})
	}
	return output
}

func taskReportCostEvidence(row billing.CostReportRow) TaskReportCostEvidence {
	occurredAt := row.Event.Origin.OccurredAt.UTC()
	evidence := TaskReportCostEvidence{
		EventID: row.Event.ID, Revision: row.Receipt.Revision, State: row.Receipt.State, Currency: row.Receipt.Currency,
		SourceKind: row.Event.Origin.SourceKind, SourceRef: row.Receipt.SourceRef, EvidenceID: row.Receipt.EvidenceID,
		PriceRef: row.Receipt.PriceRef, Unit: row.Receipt.Unit, Quantity: row.Receipt.Quantity,
		Actual: row.Receipt.Actual, FX: taskReportFX(row.Receipt.FX), AllocationState: row.AllocationState, OccurredAt: &occurredAt,
	}
	if row.Receipt.Kind == "adjustment" {
		evidence.Adjustment = &TaskReportCostAdjustment{PreviousCurrency: row.Receipt.PreviousCurrency,
			PreviousActual: row.Receipt.PreviousActual, Delta: row.Receipt.Delta, ReasonCode: row.Receipt.ReasonCode}
	}
	if estimate := row.EstimateReceipt; estimate != nil && estimate.Estimate != nil {
		evidence.Estimate = &TaskReportCostEstimate{
			Revision: estimate.Revision, Currency: estimate.Currency, Amount: *estimate.Estimate,
			SourceRef: estimate.SourceRef, EvidenceID: estimate.EvidenceID, PriceRef: estimate.PriceRef, FX: taskReportFX(estimate.FX),
		}
	}
	if allocation := row.Allocation; allocation != nil {
		evidence.AllocationVersion, evidence.AllocationCostRevision = allocation.Version, allocation.CostRevision
	}
	return evidence
}

func freezeTaskReportCosts(items []TaskReportItem, source TaskReportCostSource, purpose string) (*TaskReportCosts, error) {
	report := source.Costs
	out := &TaskReportCosts{
		Purpose: purpose, CriteriaVersion: "task-costs-v1", ExpenseCount: len(report.Rows), Original: taskReportCostTotals(report.Totals),
		Credits: TaskReportCostCredits{Settled: report.Credits.Settled, Returned: report.Credits.Returned, Net: report.Credits.Net, LedgerCount: report.Credits.LedgerCount},
	}
	index := make(map[workflow.CostReportTask]int, len(items))
	for i, item := range items {
		index[workflow.CostReportTask{WorkspaceID: item.WorkspaceID, TaskID: item.ID}] = i
	}
	unitOwners := make(map[string][]int, len(source.Runs))
	runOwners := make(map[ai.CostReportRun]int, len(source.Runs))
	for _, run := range source.Runs {
		i, exists := index[run.CostReportTask]
		if !exists {
			return nil, kernel.ErrConflict
		}
		runOwners[ai.CostReportRun{WorkspaceID: run.WorkspaceID, RunID: run.RunID}] = i
		if run.OwnsCredits {
			unitOwners[run.UnitID] = append(unitOwners[run.UnitID], i)
		}
	}
	attemptOwners := make(map[string]int, len(source.Attempts))
	for _, attempt := range source.Attempts {
		i, exists := runOwners[attempt.CostReportRun]
		if !exists {
			return nil, kernel.ErrConflict
		}
		attemptOwners[attempt.AttemptID] = i
	}
	evidenceCount := 0
	for _, row := range report.Rows {
		evidence := taskReportCostEvidence(row)
		participants := make(map[int][]TaskReportCostShare)
		if row.Event.Origin.SourceKind == "ai" {
			if i, exists := attemptOwners[row.Event.Origin.SourceID]; exists {
				participants[i] = nil
			}
		} else {
			for _, i := range unitOwners[row.Event.Origin.UnitID] {
				participants[i] = nil
			}
		}
		if allocation := row.Allocation; allocation != nil {
			for _, share := range allocation.Shares {
				i, exists := index[workflow.CostReportTask{WorkspaceID: row.Event.Origin.WorkspaceID, TaskID: share.TaskID}]
				if !exists {
					continue
				}
				if row.AllocationState == "current" {
					participants[i] = append(participants[i], TaskReportCostShare{UnitID: share.UnitID, Amount: share.Amount})
				} else {
					participants[i] = nil
				}
			}
		}
		evidenceCount += len(participants)
		if len(participants) == 0 {
			return nil, kernel.ErrConflict
		}
		if evidenceCount > maxReportItems {
			return nil, kernel.ErrInvalid
		}
		for i, shares := range participants {
			evidence.EffectiveShares = shares
			items[i].CostEvidence = append(items[i].CostEvidence, evidence)
		}
	}
	return out, nil
}

func auditTaskReportCosts(ctx context.Context, store TaskReportStore, report TaskReport, operation string, offset, items int) error {
	if report.Costs == nil {
		return nil
	}
	details := map[string]any{
		"purpose": report.Costs.Purpose, "operation": operation, "result": "disclosed",
		"workspaceId": report.WorkspaceID, "asOf": report.Summary.AsOf,
		"offset": offset, "itemCount": items,
	}
	if err := store.AuditTaskReportCosts(ctx, report.ID, details); err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return nil
}
