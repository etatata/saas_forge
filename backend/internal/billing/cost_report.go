package billing

import (
	"context"
	"errors"
	"math/big"
	"slices"
	"strings"
	"time"

	"dianying.local/backend/internal/kernel"
)

var ErrCostReportLimit = errors.New("cost report exceeds explicit row budget")

type CostReportQueries interface {
	ReadCostRows(context.Context, string, time.Time, time.Time, int) ([]CostReportRow, time.Time, error)
}

type CostPeriodWindow struct{ From, Before time.Time }

type CostPeriodQueries interface {
	ReadCostPeriod(context.Context, string, []CostPeriodWindow, time.Time, int) ([]CostReportRow, time.Time, error)
}

// ReadCostPeriodTx uses the same receipt, allocation and Credits semantics as a frozen task report.
func ReadCostPeriodTx(ctx context.Context, queries CostPeriodQueries, wid string, windows []CostPeriodWindow, asOf time.Time, limit int) (CostReport, error) {
	if queries == nil {
		return CostReport{}, ErrUnavailable
	}
	if !quoteIdentity.MatchString(wid) || len(windows) == 0 || asOf.IsZero() || limit < 1 || limit > 10000 {
		return CostReport{}, kernel.ErrInvalid
	}
	for _, window := range windows {
		if window.From.IsZero() || !window.From.Before(window.Before) {
			return CostReport{}, kernel.ErrInvalid
		}
	}
	rows, at, err := queries.ReadCostPeriod(ctx, wid, windows, asOf.UTC().Truncate(time.Microsecond), limit+1)
	return summarizeReadCosts(rows, nil, at, limit, err)
}

// TaskCostReportQueries reads original expenses for the selected sources and
// expenses shared with selected tasks, once per expense. Credits are restricted
// to postings linked to selected units, independently of expense membership.
type TaskCostReportQueries interface {
	ReadTaskCostRows(ctx context.Context, scopes []TaskCostScope, asOf time.Time, limit int) (rows []CostReportRow, otherPostings []CostLedger, readAt time.Time, err error)
}

type TaskCostScope struct {
	WorkspaceID string
	TaskIDs     []string
	UnitIDs     []string
	AttemptIDs  []string
}

func ReadCostReportTx(ctx context.Context, queries CostReportQueries, wid string, from, to time.Time, limit int) (CostReport, error) {
	if queries == nil {
		return CostReport{}, ErrUnavailable
	}
	if !quoteIdentity.MatchString(wid) || from.IsZero() || to.IsZero() || !from.Before(to) || limit < 1 || limit > 10000 {
		return CostReport{}, kernel.ErrInvalid
	}
	rows, at, err := queries.ReadCostRows(ctx, wid, from.UTC(), to.UTC(), limit+1)
	return summarizeReadCosts(rows, nil, at, limit, err)
}

// ReadTaskCostReportTx reconstructs the cost source rows for a frozen task
// selection. The caller supplies the cutoff and transaction used for the task
// report, along with the billing units associated with those tasks.
// Cost totals describe the matched original expenses and their full allocations.
// A selected-task allocation subtotal must use only that task's effective shares.
func ReadTaskCostReportTx(ctx context.Context, queries TaskCostReportQueries, scopes []TaskCostScope, asOf time.Time, limit int) (CostReport, error) {
	if queries == nil {
		return CostReport{}, ErrUnavailable
	}
	if asOf.IsZero() || limit < 1 || limit > 10000 {
		return CostReport{}, kernel.ErrInvalid
	}
	tasks, units, attempts := 0, 0, 0
	workspaces := make(map[string]struct{}, len(scopes))
	for _, scope := range scopes {
		if _, seen := workspaces[scope.WorkspaceID]; seen || !quoteIdentity.MatchString(scope.WorkspaceID) {
			return CostReport{}, kernel.ErrInvalid
		}
		workspaces[scope.WorkspaceID] = struct{}{}
		tasks += len(scope.TaskIDs)
		units += len(scope.UnitIDs)
		attempts += len(scope.AttemptIDs)
		if tasks > 10000 || units > 10000 || attempts > 10000 {
			return CostReport{}, ErrCostReportLimit
		}
		for _, ids := range [][]string{scope.TaskIDs, scope.UnitIDs, scope.AttemptIDs} {
			for _, id := range ids {
				if !quoteIdentity.MatchString(id) {
					return CostReport{}, kernel.ErrInvalid
				}
			}
		}
	}
	rows, postings, at, err := queries.ReadTaskCostRows(ctx, scopes, asOf.UTC().Truncate(time.Microsecond), limit+1)
	return summarizeReadCosts(rows, postings, at, limit, err)
}

func summarizeReadCosts(rows []CostReportRow, postings []CostLedger, at time.Time, limit int, err error) (CostReport, error) {
	if err != nil {
		return CostReport{}, err
	}
	if len(rows) > limit {
		return CostReport{}, ErrCostReportLimit
	}
	if at.IsZero() {
		return CostReport{}, ErrUnavailable
	}
	report, err := summarizeCosts(rows, postings)
	if err != nil {
		return CostReport{}, err
	}
	report.SourceReadAt = at.UTC()
	return report, nil
}

type CostLedger struct {
	ID, WorkspaceID, UnitID, Kind string
	Amount                        int64
}
type CostReportRow struct {
	Event                  CostEvent
	Receipt                CostReceipt
	EstimateReceipt        *CostReceipt
	LastAdjustmentRevision int64
	Allocation             *CostAllocation
	AllocationState        string
	Ledgers                []CostLedger
}
type CostTotal struct {
	SourceKind, Currency                            string
	Estimate, KnownActual, Reported, Reconciled     *string
	Allocated, Unallocated, CNYKnown                *string
	UnknownCount, AllocationPending, FXUnknownCount int64
}
type CostCreditTotal struct {
	Settled, Returned, Net string
	LedgerCount            int
}
type CostReport struct {
	SourceReadAt   time.Time
	Rows           []CostReportRow
	Totals         []CostTotal
	ByKind         []CostTotal
	Credits        CostCreditTotal
	CreditPostings []CostLedger `json:"-"`
}
type costAccumulator struct {
	view                                                                CostTotal
	estimate, actual, reported, reconciled, allocated, unallocated, cny *big.Rat
}

func addCost(sum **big.Rat, value *big.Rat) {
	if *sum == nil {
		*sum = new(big.Rat)
	}
	(*sum).Add(*sum, value)
}
func decimalCostPointer(sum *big.Rat, precision int) *string {
	if sum == nil {
		return nil
	}
	return costPointer(canonicalQuantity(sum.FloatString(precision)))
}
func (a *costAccumulator) total() CostTotal {
	v := a.view
	v.Estimate = decimalCostPointer(a.estimate, 18)
	v.KnownActual = decimalCostPointer(a.actual, 18)
	v.Reported = decimalCostPointer(a.reported, 18)
	v.Reconciled = decimalCostPointer(a.reconciled, 18)
	v.Allocated = decimalCostPointer(a.allocated, 18)
	v.Unallocated = decimalCostPointer(a.unallocated, 18)
	v.CNYKnown = decimalCostPointer(a.cny, 36)
	return v
}

// SummarizeCosts aggregates original-currency costs and original Credits
// postings independently, retaining explicit source versions in the rows.
func SummarizeCosts(input []CostReportRow) (CostReport, error) {
	return summarizeCosts(input, nil)
}

func SummarizeCostCredits(postings []CostLedger) (CostCreditTotal, error) {
	report, err := summarizeCosts(nil, postings)
	return report.Credits, err
}

func summarizeCosts(input []CostReportRow, postings []CostLedger) (CostReport, error) {
	out := CostReport{Rows: make([]CostReportRow, 0, len(input)), Totals: []CostTotal{}, ByKind: []CostTotal{}}
	if len(input) > 10000 {
		return out, kernel.ErrInvalid
	}
	byCurrency, byKind := map[string]*costAccumulator{}, map[string]*costAccumulator{}
	events := map[string]bool{}
	ledgers := map[string]CostLedger{}
	settled, returned := new(big.Int), new(big.Int)
	addLedger := func(ledger CostLedger) error {
		if !quoteIdentity.MatchString(ledger.ID) || !quoteIdentity.MatchString(ledger.UnitID) || !quoteIdentity.MatchString(ledger.WorkspaceID) || ledger.Amount <= 0 || (ledger.Kind != "generation_settle" && ledger.Kind != "generation_refund") {
			return kernel.ErrConflict
		}
		if previous, exists := ledgers[ledger.ID]; exists {
			if previous != ledger {
				return kernel.ErrConflict
			}
			return nil
		}
		ledgers[ledger.ID] = ledger
		if ledger.Kind == "generation_settle" {
			settled.Add(settled, big.NewInt(ledger.Amount))
		} else {
			returned.Add(returned, big.NewInt(ledger.Amount))
		}
		return nil
	}
	associated := len(postings)
	if associated > 10000 {
		return CostReport{}, ErrCostReportLimit
	}
	for _, row := range input {
		associated += len(row.Ledgers)
		if row.Allocation != nil {
			associated += len(row.Allocation.Shares)
		}
		if associated > 10000 {
			return CostReport{}, ErrCostReportLimit
		}
		if !quoteIdentity.MatchString(row.Event.ID) || !validCostOrigin(row.Event.Origin) || row.Receipt.Event != row.Event || row.Receipt.Revision < 1 || row.LastAdjustmentRevision < 0 || row.LastAdjustmentRevision > row.Receipt.Revision || events[row.Event.ID] {
			return CostReport{}, kernel.ErrConflict
		}
		events[row.Event.ID] = true
		observation, err := canonicalCostObservation(row.Receipt.CostObservation)
		if err != nil {
			return CostReport{}, kernel.ErrConflict
		}
		row.Receipt.CostRevision = cloneCostRevision(row.Receipt.CostRevision)
		row.Receipt.CostObservation = observation
		row.Ledgers = slices.Clone(row.Ledgers)
		kind, currency := row.Event.Origin.SourceKind, row.Receipt.Currency
		groupsFor := func(c string) []*costAccumulator {
			if byCurrency[c] == nil {
				byCurrency[c] = &costAccumulator{view: CostTotal{Currency: c}}
			}
			key := kind + ":" + c
			if byKind[key] == nil {
				byKind[key] = &costAccumulator{view: CostTotal{SourceKind: kind, Currency: c}}
			}
			return []*costAccumulator{byCurrency[c], byKind[key]}
		}
		groups := groupsFor(currency)
		if row.EstimateReceipt == nil && observation.Estimate != nil {
			estimated := row.Receipt
			row.EstimateReceipt = &estimated
		}
		if row.EstimateReceipt != nil {
			estimated := *row.EstimateReceipt
			if estimated.Event != row.Event || estimated.Revision < 1 || estimated.Revision > row.Receipt.Revision || estimated.Estimate == nil {
				return CostReport{}, kernel.ErrConflict
			}
			estimatedObservation, err := canonicalCostObservation(estimated.CostObservation)
			if err != nil {
				return CostReport{}, kernel.ErrConflict
			}
			estimated.CostRevision = cloneCostRevision(estimated.CostRevision)
			estimated.CostObservation = estimatedObservation
			row.EstimateReceipt = &estimated
			v, _ := costDecimal(*estimated.Estimate)
			for _, group := range groupsFor(estimated.Currency) {
				addCost(&group.estimate, v)
			}
		}
		if observation.Actual == nil {
			if row.Allocation != nil {
				return CostReport{}, kernel.ErrConflict
			}
			row.AllocationState = "unknown"
			for _, group := range groups {
				group.view.UnknownCount++
			}
		} else {
			amount, _ := costDecimal(*observation.Actual)
			allocated, unallocated := new(big.Rat), new(big.Rat).Set(amount)
			row.AllocationState = "pending"
			if row.Allocation != nil {
				old := *row.Allocation
				old.Shares = slices.Clone(old.Shares)
				row.Allocation = &old
				row.AllocationState = "stale"
				if old.Version < 1 || old.CostRevision < 1 || old.CostRevision > row.Receipt.Revision || !costCurrency.MatchString(old.Currency) {
					return CostReport{}, kernel.ErrConflict
				}
				if old.Currency == currency && row.LastAdjustmentRevision <= old.CostRevision {
					// Reconciliation or new evidence can keep the same economic
					// amount. Recheck conservation without rewriting the original
					// allocation's source revision or scaling any saved share.
					source := row.Receipt.CostRevision
					source.Revision = old.CostRevision
					allocation, err := PlanCostAllocation(source, old.Version-1, old.Shares, old.Unallocated)
					if err == nil {
						row.Allocation, row.AllocationState = &allocation, "current"
						unallocated, _ = costDecimal(allocation.Unallocated)
						allocated.Sub(amount, unallocated)
					} else if old.CostRevision == row.Receipt.Revision {
						return CostReport{}, kernel.ErrConflict
					}
				} else if old.CostRevision == row.Receipt.Revision {
					return CostReport{}, kernel.ErrConflict
				}
			}
			var cny *big.Rat
			if currency == "CNY" {
				cny = amount
			} else if observation.FX != nil {
				rate, _ := costDecimal(observation.FX.RateCNY)
				cny = new(big.Rat).Mul(amount, rate)
			}
			for _, group := range groups {
				addCost(&group.actual, amount)
				addCost(&group.allocated, allocated)
				addCost(&group.unallocated, unallocated)
				if row.AllocationState != "current" {
					group.view.AllocationPending++
				}
				if observation.State == "reconciled" {
					addCost(&group.reconciled, amount)
				} else {
					addCost(&group.reported, amount)
				}
				if cny != nil {
					addCost(&group.cny, cny)
				} else {
					group.view.FXUnknownCount++
				}
			}
		}
		for _, ledger := range row.Ledgers {
			if ledger.WorkspaceID != row.Event.Origin.WorkspaceID {
				return CostReport{}, kernel.ErrConflict
			}
			if err := addLedger(ledger); err != nil {
				return CostReport{}, err
			}
		}
		out.Rows = append(out.Rows, row)
	}
	for _, posting := range postings {
		if err := addLedger(posting); err != nil {
			return CostReport{}, err
		}
	}
	for _, group := range byCurrency {
		out.Totals = append(out.Totals, group.total())
	}
	for _, group := range byKind {
		out.ByKind = append(out.ByKind, group.total())
	}
	slices.SortFunc(out.Totals, func(a, b CostTotal) int { return strings.Compare(a.Currency, b.Currency) })
	slices.SortFunc(out.ByKind, func(a, b CostTotal) int {
		return strings.Compare(a.SourceKind+":"+a.Currency, b.SourceKind+":"+b.Currency)
	})
	out.Credits = CostCreditTotal{Settled: settled.String(), Returned: returned.String(), Net: new(big.Int).Sub(settled, returned).String(), LedgerCount: len(ledgers)}
	for _, ledger := range ledgers {
		out.CreditPostings = append(out.CreditPostings, ledger)
	}
	slices.SortFunc(out.CreditPostings, func(a, b CostLedger) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}
