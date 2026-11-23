package application

import (
	"context"
	"database/sql"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// A finished task may still have a native result to publish. Its unused
// reservation can no longer authorize a fresh generated result.
func requireOpenTaskForNativeRequest(ctx context.Context, tx *sql.Tx, scope m1GenerationScope) error {
	job := scope.input.Job
	outcome, err := creationstore.New(tx, creationstore.References{}).ReadTaskOutcome(ctx, job.WorkspaceID, job.VideoTaskID)
	if err != nil {
		return err
	}
	if outcome.Status == "succeeded" || outcome.Status == "user_not_continued" {
		return kernel.ErrConflict
	}
	return requireCurrentSampleReview(ctx, tx, scope.sampleSource)
}

// Close unused capacity after committed technical success. The accounting
// transaction holds the project before the wallet, without job or DAG locks.
func (g *m1Generator) closeCompletedProduction(ctx context.Context) error {
	if g.cfg.RepairID != "" {
		return nil
	}
	return g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		creates := creationstore.New(tx, creationstore.References{})
		outcome, err := creates.ReadTaskOutcome(ctx, g.cfg.WorkspaceID, g.cfg.TaskID)
		if err != nil || outcome.Status != "succeeded" {
			return err
		}
		policy, err := g.taskPolicy(ctx, tx)
		if err != nil {
			return err
		}
		outcome, err = creates.ReadTaskOutcome(ctx, g.cfg.WorkspaceID, g.cfg.TaskID)
		if err != nil || outcome.Status != "succeeded" {
			return err
		}
		return g.closeCompletedProductionTx(ctx, tx, policy, outcome)
	})
}

func (g *m1Generator) closeCompletedProductionTx(ctx context.Context, tx *sql.Tx, policy m1TaskPolicy, outcome creation.TaskOutcome) error {
	wid, task := outcome.WorkspaceID, outcome.TaskID
	if outcome.ScopeID == "" || outcome.Cycle < 1 || wid != policy.identity.WorkspaceID || task != policy.identity.TaskID || outcome.RequestID != policy.identity.RequestID || outcome.ProjectID != policy.identity.ProjectID {
		return kernel.ErrConflict
	}
	creates := creationstore.New(tx, creationstore.References{})
	scope, found, err := creates.FindExecutionScope(ctx, wid, outcome.ScopeID)
	if err != nil {
		return err
	}
	if !found || scope.TaskID != task || scope.Phase != "production" || (scope.CommandKind != "storyboard_production" && scope.CommandKind != workflow.TaskWaitRecoveryKind) {
		return kernel.ErrConflict
	}
	final, found, err := creates.FindFinalTaskOutput(ctx, wid, scope.RootJobID, outcome.Cycle)
	if err != nil {
		return err
	}
	if !found {
		return kernel.ErrConflict
	}
	jobs := workflowstore.New(tx)
	root, err := jobs.ReadExecutionRoot(ctx, wid, scope.RootJobID)
	if err != nil {
		return err
	}
	store := billingstore.New(tx)
	budget, found, err := store.ReadMarketingBudget(ctx, wid, task, false)
	if err != nil {
		return err
	}
	if !found || budget.ProjectID != outcome.ProjectID || root.Run.ID != scope.RunID || root.CommandKind != scope.CommandKind || root.Run.VideoTaskID != task {
		return kernel.ErrConflict
	}
	unit, lines := root.Run.UnitID, budget.Lines
	var quote string
	if scope.CommandKind == workflow.TaskWaitRecoveryKind {
		command, err := jobs.ReadTaskWaitRecoveryCommand(ctx, wid, root.Run.ID, root.Run.JobID)
		if err != nil {
			return err
		}
		funding, err := readM1WaitRecoveryFunding(ctx, store, budget, command)
		if err != nil || funding.UnitID != unit {
			if err != nil {
				return err
			}
			return kernel.ErrConflict
		}
		quote, lines = funding.QuoteID, []billing.QuoteLineSnapshot{funding.Line}
	} else {
		if unit != budget.BaseUnitID {
			return kernel.ErrConflict
		}
		quote, err = store.GenerationQuoteID(ctx, wid, unit)
		if err != nil {
			return err
		}
	}
	bill := billing.New(nil, g.cfg.Clock)
	for _, line := range lines {
		closed, err := store.GenerationLineClosed(ctx, wid, unit, line.Key)
		if err != nil {
			return err
		}
		if closed {
			continue
		}
		pending, err := m1LineAwaitingSettlement(ctx, tx, wid, unit, line.CapabilityCode)
		if err != nil {
			return err
		}
		if pending {
			continue
		}

		id := m1InternalID(final.ResultID, "production-close", line.Key)
		_, err = bill.ApplySettlementTx(ctx, store, wid, quote, line.Key, id, id, func(_ context.Context, space, funded, key, proof string) (billing.SettlementFact, error) {
			if space != wid || funded != unit || key != line.Key || proof != id {
				return billing.SettlementFact{}, kernel.ErrConflict
			}
			return billing.SettlementFact{Kind: "close", Reason: "unused", PolicyVersion: billing.M1SettlementPolicy, ProofID: id}, nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
