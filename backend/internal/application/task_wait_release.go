package application

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// Consume a committed task expiry separately from the task projection. Use the
// project and wallet locks before evaluating the original funding and risk facts.
func (s *Service) releaseExpiredTaskWaitTx(ctx context.Context, tx *sql.Tx, wid, event string) (bool, error) {
	if s == nil || s.billing == nil || tx == nil || !resourceIDForOutcome(wid, event) {
		return false, kernel.ErrInvalid
	}
	creates := creationstore.New(tx, creationstore.References{})
	proof, err := creates.ReadTaskWaitExpiry(ctx, wid, event)
	if err != nil {
		return false, err
	}
	if proof.ScopeID == "" {
		return true, nil
	}
	project, err := creates.LockTaskProject(ctx, wid, proof.TaskID)
	if err != nil {
		return false, err
	}
	current, err := creates.ReadTaskOutcome(ctx, wid, proof.TaskID)
	if err != nil {
		return false, err
	}
	if project != proof.ProjectID {
		return false, kernel.ErrConflict
	}
	if current.Status != "user_not_continued" || current.Revision != proof.Revision || current.ScopeID != proof.ScopeID || current.Cycle != proof.Cycle {
		resumed, err := creates.HasScopedTaskWaitReturn(ctx, wid, proof.TaskID, proof.EventID)
		if err != nil {
			return false, err
		}
		if !resumed {
			return false, kernel.ErrConflict
		}
	}
	store := billingstore.New(tx)
	budget, found, err := store.ReadMarketingBudget(ctx, wid, proof.TaskID, false)
	if err != nil {
		return false, err
	}
	if !found {
		return false, kernel.ErrConflict
	}
	if budget.ProjectID != project {
		return false, kernel.ErrConflict
	}
	funds, err := readTaskWaitFundingTx(ctx, tx, budget, proof)
	if err != nil {
		return false, err
	}
	if err := store.LockWallet(ctx, wid); err != nil {
		return false, err
	}
	complete := true
	for _, funding := range funds {
		closed, err := s.releaseTaskWaitFundingTx(ctx, tx, store, budget, event, funding)
		if err != nil {
			return false, err
		}
		complete = complete && closed
	}
	return complete, nil
}

func (s *Service) releaseTaskWaitFundingTx(ctx context.Context, tx *sql.Tx, store *billingstore.Store, budget billing.MarketingBudget, event string, funding taskWaitFunding) (bool, error) {
	wid := budget.WorkspaceID
	complete := true
	for _, line := range funding.lines {
		closed, err := store.GenerationLineClosed(ctx, wid, funding.unit, line.Key)
		if err != nil {
			return false, err
		}
		if closed {
			continue
		}
		pending, err := m1LineAwaitingSettlement(ctx, tx, wid, funding.unit, line.CapabilityCode)
		if err != nil {
			return false, err
		}
		if pending {
			complete = false
			continue
		}
		protected, err := store.PendingDeliveriesForLine(ctx, wid, funding.unit, line.Key)
		if err != nil {
			return false, err
		}
		if len(protected) != 0 {
			complete = false
			continue
		}
		id, err := store.TaskWaitReleaseActionID(ctx, event, line.Key)
		if err != nil {
			return false, err
		}
		_, err = s.billing.ApplySettlementTx(ctx, store, wid, funding.quote, line.Key, id, id, func(_ context.Context, workspace, unit, key, source string) (billing.SettlementFact, error) {
			if workspace != wid || unit != funding.unit || key != line.Key || source != id {
				return billing.SettlementFact{}, kernel.ErrConflict
			}
			return billing.SettlementFact{Kind: "close", Reason: "unused", PolicyVersion: billing.M1SettlementPolicy, ProofID: id}, nil
		})
		if err != nil {
			return false, err
		}
		if err := store.InsertTaskWaitRelease(ctx, wid, event, budget.ID, funding.unit, line.Key, id); err != nil {
			return false, err
		}
	}
	return complete, nil
}

type taskWaitFunding struct {
	unit, quote string
	lines       []billing.QuoteLineSnapshot
}

func readTaskWaitFundingTx(ctx context.Context, tx *sql.Tx, budget billing.MarketingBudget, proof creation.TaskWaitExpiry) ([]taskWaitFunding, error) {
	jobs := workflowstore.New(tx)
	root, err := jobs.ReadExecutionRoot(ctx, proof.WorkspaceID, proof.ScopeID)
	if err != nil {
		return nil, err
	}
	if root.Run.VideoTaskID != proof.TaskID || root.Run.ProjectID != proof.ProjectID || budget.VideoTaskID != proof.TaskID || budget.ProjectID != proof.ProjectID {
		return nil, kernel.ErrConflict
	}
	payments := billingstore.New(tx)
	if root.CommandKind == workflow.TaskWaitRecoveryKind {
		command, err := jobs.ReadTaskWaitRecoveryCommand(ctx, proof.WorkspaceID, root.Run.ID, root.Run.JobID)
		if err != nil {
			return nil, err
		}
		funding, err := readM1WaitRecoveryFunding(ctx, payments, budget, command)
		if err != nil || funding.UnitID != root.Run.UnitID {
			if err != nil {
				return nil, err
			}
			return nil, kernel.ErrConflict
		}
		return []taskWaitFunding{{unit: funding.UnitID, quote: funding.QuoteID, lines: []billing.QuoteLineSnapshot{funding.Line}}}, nil
	}
	quote, err := payments.GenerationQuoteID(ctx, proof.WorkspaceID, budget.BaseUnitID)
	if err != nil {
		return nil, err
	}
	base := taskWaitFunding{unit: budget.BaseUnitID, quote: quote, lines: budget.Lines}
	if root.Run.UnitID == budget.BaseUnitID {
		return []taskWaitFunding{base}, nil
	}
	record, found, err := findRegenerationScope(ctx, tx, proof.WorkspaceID, proof.ScopeID, root.CommandKind)
	if err != nil {
		return nil, err
	}
	if !found || record.FundingUnitID != root.Run.UnitID {
		return nil, kernel.ErrConflict
	}
	quote, line, err := paidRegenerationFunding(ctx, payments, budget, record)
	if err != nil {
		return nil, err
	}
	return []taskWaitFunding{base, {unit: record.FundingUnitID, quote: quote, lines: []billing.QuoteLineSnapshot{line}}}, nil
}

func sweepTaskWaitReleaseTx(ctx context.Context, tx *sql.Tx, retryAfter time.Duration, after *billingstore.TaskWaitReleasePosition) (bool, error) {
	store := billingstore.New(tx)
	candidates, err := store.TaskWaitReleaseCandidates(ctx, *after)
	if err == nil && len(candidates) == 0 && after.EventID != "" {
		*after = billingstore.TaskWaitReleasePosition{}
		candidates, err = store.TaskWaitReleaseCandidates(ctx, *after)
	}
	if err != nil {
		return false, err
	}
	creates := creationstore.New(tx, creationstore.References{})
	for _, candidate := range candidates {
		*after = candidate.TaskWaitReleasePosition
		locked, err := creates.TryLockProject(ctx, candidate.WorkspaceID, candidate.ProjectID)
		if err != nil {
			return false, err
		}
		if !locked {
			continue
		}
		due, err := store.TaskWaitReleaseDue(ctx, candidate.EventID)
		if err != nil {
			return false, err
		}
		if !due {
			continue
		}
		locked, err = store.TryLockTaskWaitWallet(ctx, candidate.WorkspaceID)
		if err != nil {
			return false, err
		}
		if !locked {
			continue
		}
		service := Service{billing: billing.New(nil, time.Now)}
		var complete bool
		releaseErr, txErr := store.WithReleaseSavepoint(ctx, func() error {
			var err error
			complete, err = service.releaseExpiredTaskWaitTx(ctx, tx, candidate.WorkspaceID, candidate.EventID)
			return err
		})
		if txErr != nil {
			return false, txErr
		}
		var failureCode string
		if errors.Is(releaseErr, kernel.ErrConflict) {
			failureCode = "source_conflict"
		} else if releaseErr != nil {
			return false, releaseErr
		}
		return true, store.RecordTaskWaitReleaseProgress(ctx, candidate.EventID, complete, retryAfter, failureCode)
	}
	return false, nil
}

func readTaskWaitRemaindersTx(ctx context.Context, tx *sql.Tx, wid, event string) ([]billing.TaskWaitRemainderLine, error) {
	creates := creationstore.New(tx, creationstore.References{})
	proof, err := creates.ReadTaskWaitExpiry(ctx, wid, event)
	if err != nil {
		return nil, err
	}
	store := billingstore.New(tx)
	budget, found, err := store.ReadMarketingBudget(ctx, wid, proof.TaskID, false)
	if err != nil || !found {
		return nil, err
	}
	funds, err := readTaskWaitFundingTx(ctx, tx, budget, proof)
	if err != nil {
		return nil, err
	}
	var lines []billing.TaskWaitRemainderLine
	for _, funding := range funds {
		released, err := readTaskWaitReleasedLines(ctx, store, wid, event, budget.ID, funding.unit, funding.lines)
		if err != nil {
			return nil, err
		}
		lines = append(lines, released...)
	}
	return lines, nil
}

func readTaskWaitReleasedLines(ctx context.Context, store *billingstore.Store, wid, event, budgetID, unit string, source []billing.QuoteLineSnapshot) ([]billing.TaskWaitRemainderLine, error) {
	var lines []billing.TaskWaitRemainderLine
	for _, line := range source {
		close, found, err := store.ReadTaskWaitRelease(ctx, wid, event, budgetID, unit, line.Key)
		if err != nil {
			return nil, err
		}
		if !found || close.Released == 0 {
			continue
		}
		history, err := store.ReadSettlementHistory(ctx, wid, unit, line.Key)
		if err != nil {
			return nil, err
		}
		remaining, err := billing.PlanTaskWaitRemainder(line, history, unit, close.ActionID)
		if err != nil {
			return nil, err
		}
		lines = append(lines, remaining)
	}
	return lines, nil
}
