package application

import (
	"context"
	"database/sql"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

// Each source is consumed under the project identity lock, then wallet/account,
// then the task. No job lock, private input, native call or job result is used.
func (g *m1Generator) consumeTaskControl(ctx context.Context, c ai.ExecutionControlClosure) error {
	return g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		o := c.Origin
		if o.Attempt.Number != 1 {
			return kernel.ErrForbidden
		}
		b, _, e := g.controlAuthority(ctx, tx, o)
		if e != nil {
			return e
		}
		tasks := creationstore.New(tx, creationstore.References{})
		if e = workspacestore.New(tx).LockIdentity(ctx, o.Attempt.WorkspaceID); e != nil {
			return e
		}
		project, e := tasks.LockTaskProject(ctx, o.Attempt.WorkspaceID, o.TaskID)
		if e != nil {
			return e
		}
		if project != o.ProjectID {
			return kernel.ErrConflict
		}
		jobs := workflowstore.New(tx)
		source, e := jobs.ControlJobScope(ctx, o.Attempt.WorkspaceID, o.Attempt.JobID)
		if e != nil {
			return e
		}
		if source.TaskID != o.TaskID {
			return kernel.ErrConflict
		}
		scope, found, e := tasks.FindExecutionScope(ctx, o.Attempt.WorkspaceID, source.RootJobID)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrConflict
		}
		regeneration, regenerated, e := findRegenerationScope(ctx, tx, o.Attempt.WorkspaceID, scope.RootJobID, scope.CommandKind)
		if e != nil {
			return e
		}
		if regenerated && regeneration.FundingUnitID != "" && creation.IsTaskControlClosure(c.Kind) {
			// A prior control receipt may have left the reservation open
			// while the provider or delivery evidence was unresolved.
			if e := g.closePaidRegenerationControlTx(ctx, tx, b, regeneration, c); e != nil {
				return e
			}
		}
		if _, found, e := tasks.FindTaskControlReceipt(ctx, o.Attempt.WorkspaceID, c.ID); e != nil {
			return e
		} else if found {
			return nil
		}
		cycle, e := jobs.ScopeCurrentCycle(ctx, o.Attempt.WorkspaceID, source.RootJobID)
		if e != nil {
			return e
		}
		fact := creation.TaskControlFact{WorkspaceID: o.Attempt.WorkspaceID, TaskID: o.TaskID, ScopeID: scope.RootJobID, SourceID: c.ID, Kind: c.Kind, SourceCycle: source.Cycle, Cycle: cycle, OccurredAt: c.At}
		current, e := tasks.ReadTaskOutcome(ctx, fact.WorkspaceID, fact.TaskID)
		if e != nil {
			return e
		}
		closed, e := tasks.TaskScopeClosed(ctx, fact.WorkspaceID, fact.ScopeID)
		if e != nil {
			return e
		}
		plan, e := creation.PlanTaskControl(current, scope, fact, closed)
		if e != nil {
			return e
		}
		if plan.Outcome == "applied" && creation.IsTaskControlClosure(c.Kind) && scope.Phase == "preview" && scope.CommandKind != workflow.TaskWaitRecoveryKind && !regenerated {
			if e = g.closeUnusedFrontier(ctx, tx, b, c, fact); e != nil {
				return e
			}
		}
		receipt, e := creation.RecordTaskControlTx(ctx, tasks, scope, fact)
		if e != nil {
			return e
		}
		if g.cfg.TrackTaskWaits && receipt.Outcome == "applied" && plan.Status == "failed" && fact.Cycle > 0 &&
			regenerated && regeneration.Kind == billing.RegenerateKeyframe {
			return recordTaskWaitTx(ctx, tx, tasks, fact.WorkspaceID, fact.TaskID, creation.WaitForRecovery)
		}
		return nil
	})
}

func (g *m1Generator) closePaidRegenerationControlTx(ctx context.Context, tx *sql.Tx, budget billing.MarketingBudget, regeneration billing.MarketingRegeneration, closure ai.ExecutionControlClosure) error {
	payments := billingstore.New(tx)
	_, line, err := paidRegenerationFunding(ctx, payments, budget, regeneration)
	if err != nil {
		return err
	}
	attempt := closure.Origin.Attempt
	if attempt.UnitID != regeneration.FundingUnitID {
		return kernel.ErrConflict
	}
	if attempt.Selection.CapabilityCode != line.CapabilityCode {
		return nil
	}
	wid, unit := attempt.WorkspaceID, attempt.UnitID
	if err := payments.LockWallet(ctx, wid); err != nil {
		return err
	}
	closed, err := payments.GenerationLineClosed(ctx, wid, unit, line.Key)
	if err != nil || closed {
		return err
	}
	pending, err := m1LineAwaitingSettlement(ctx, tx, wid, unit, line.CapabilityCode)
	if err != nil || pending {
		return err
	}
	protected, err := payments.PendingDeliveriesForLine(ctx, wid, unit, line.Key)
	if err != nil || len(protected) != 0 {
		return err
	}
	return g.settleControlClosureTx(ctx, tx, closure, line)
}
func (g *m1Generator) closeUnusedFrontier(ctx context.Context, tx *sql.Tx, b billing.MarketingBudget, c ai.ExecutionControlClosure, f creation.TaskControlFact) error {
	bill := billingstore.New(tx)
	if e := bill.LockWallet(ctx, f.WorkspaceID); e != nil {
		return e
	}
	a := c.Origin.Attempt
	store := aistore.New(tx)
	if e := store.LockExecutionAccount(ctx, a.Selection.Provider, a.Selection.AccountRef, a.Selection.Region); e != nil {
		return e
	}
	targets := []string{}
	switch a.Selection.CapabilityCode {
	case "script.generate":
		targets = []string{"image.generate", "video.image_to_video"}
	case "image.generate":
		targets = []string{"video.image_to_video"}
	}
	for _, capability := range targets {
		line, e := m1StageLine(b.Lines, capability)
		if e != nil {
			return e
		}
		started, e := store.UnitCapabilityStarted(ctx, f.WorkspaceID, b.BaseUnitID, capability)
		if e != nil {
			return e
		}
		if started {
			continue
		}
		history, e := bill.ReadSettlementHistory(ctx, f.WorkspaceID, b.BaseUnitID, line.Key)
		if e != nil {
			return e
		}
		if len(history) != 0 {
			continue
		}
		pending, e := bill.PendingDeliveriesForLine(ctx, f.WorkspaceID, b.BaseUnitID, line.Key)
		if e != nil {
			return e
		}
		if len(pending) != 0 {
			continue
		}
		id := m1InternalID(c.ID, "frontier-close", line.Key)
		quote, e := bill.GenerationQuoteID(ctx, f.WorkspaceID, b.BaseUnitID)
		if e != nil {
			return e
		}
		_, e = billing.New(nil, g.cfg.Clock).ApplySettlementTx(ctx, bill, f.WorkspaceID, quote, line.Key, id, id, func(_ context.Context, wid, unit, key, proof string) (billing.SettlementFact, error) {
			if wid != f.WorkspaceID || unit != b.BaseUnitID || key != line.Key || proof != id {
				return billing.SettlementFact{}, kernel.ErrConflict
			}
			return billing.SettlementFact{Kind: "close", Reason: "unused", PolicyVersion: billing.M1SettlementPolicy, ProofID: id}, nil
		})
		if e != nil {
			return e
		}
		if e = bill.InsertControlFrontierClosure(ctx, billing.ControlFrontierClosure{ID: id, WorkspaceID: f.WorkspaceID, UnitID: b.BaseUnitID, LineKey: line.Key, CapabilityCode: capability, SourceEventID: c.ID, TaskID: f.TaskID, ScopeID: f.ScopeID, Cycle: f.Cycle}); e != nil {
			return e
		}
	}
	return nil
}

// Project locking serializes this read with permits for the same original
// task. A native success can still need publication before charging is done.
func m1LineAwaitingSettlement(ctx context.Context, tx *sql.Tx, wid, unit, capability string) (bool, error) {
	jobs, err := aistore.New(tx).NativeSettlementCandidates(ctx, wid, unit, capability)
	if err != nil {
		return false, err
	}
	creates := creationstore.New(tx, creationstore.References{})
	for job, attempt := range jobs {
		output, found, err := creates.FindStageOutput(ctx, wid, job)
		if err != nil {
			return false, err
		}
		if !found {
			return true, nil
		}
		if output.AttemptID != attempt {
			return false, kernel.ErrConflict
		}
		consumed, err := creates.StageConsumed(ctx, wid, output.ID)
		if err != nil || !consumed {
			return !consumed, err
		}
	}
	return false, nil
}

func requireRepriceableSampleJobs(ctx context.Context, tx *sql.Tx, wid string, source workflow.TaskWaitRecoverySource, demand workflow.TaskWaitRecoveryDemand) error {
	keys := make([]string, 0, len(demand.Nodes))
	for _, node := range demand.Nodes {
		keys = append(keys, node.NodeKey)
	}
	return requireReplaceableSampleJobs(ctx, tx, wid, source, keys)
}

func requireReplaceableSampleJobs(ctx context.Context, tx *sql.Tx, wid string, source workflow.TaskWaitRecoverySource, keys []string) error {
	jobs, err := workflowstore.New(tx).ListTaskWaitSourceJobs(ctx, wid, source, keys)
	if err != nil {
		return err
	}
	if len(jobs) < len(keys) {
		return kernel.ErrConflict
	}
	store := aistore.New(tx)
	for _, job := range jobs {
		attempt, found, err := store.FindAttempt(ctx, wid, job, 1)
		if err != nil {
			return err
		}
		if found {
			if err := ai.RequireReplaceableSubmission(ctx, store, wid, attempt.ID); err != nil {
				return err
			}
		}
	}
	return nil
}
