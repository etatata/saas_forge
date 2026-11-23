package application

import (
	"context"
	"database/sql"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/kernel"
)

// Every operation keeps the original account/budget serialization while an
// explicit repair runtime uses only its own immutable native authority.
func (g *m1Generator) stepControlTx(ctx context.Context, tx *sql.Tx, budget ai.ExecutionBudgetPolicy, op ai.ExecutionControlOperation) (ai.ExecutionControlDecision, error) {
	if g.cfg.Controls == nil {
		return ai.ExecutionControlDecision{}, kernel.ErrConflict
	}
	store := aistore.New(tx)
	if g.cfg.RepairID != "" {
		return ai.StepRepairExecutionTx(ctx, store, *g.cfg.Controls, budget, g.cfg.RepairID, m1ExecutionProfile(g.cfg.WorkspaceID, g.cfg.TaskID, g.cfg.Models), op)
	}
	return ai.StepExecutionTx(ctx, store, *g.cfg.Controls, budget, op)
}

// Missing policy is allowed only for recovery of an already submitted identity
// or cached output. It never authorizes a new POST or backfills legacy timing.
func (g *m1Generator) prepareControl(ctx context.Context, tx *sql.Tx, s *m1GenerationScope, needsPost bool) error {
	store := aistore.New(tx)
	_, found, e := store.LoadExecutionTicket(ctx, s.attempt.WorkspaceID, s.attempt.ID)
	if e != nil {
		return e
	}
	if found {
		if g.cfg.Controls == nil {
			return kernel.ErrConflict
		}
		s.controlled = true
		return nil
	}
	if !needsPost {
		if g.cfg.RepairID != "" {
			return kernel.ErrConflict
		}
		return nil
	}
	if g.cfg.RepairID != "" {
		if s.repair == nil {
			return kernel.ErrConflict
		}
		o := ai.ExecutionControlOrigin{Attempt: s.attempt, ProjectID: s.repair.origin.ProjectID, TaskID: s.repair.origin.TaskID, RequestID: s.repair.origin.RequestID, Reference: g.cfg.Budget.Reference, ItemKey: g.cfg.RepairID}
		if _, _, e := g.controlAuthority(ctx, tx, o); e != nil {
			return e
		}
		if proof, e := store.ControlAttemptClosure(ctx, s.attempt.WorkspaceID, s.attempt.ID); e != nil {
			return e
		} else if proof != "" {
			return errM1GenerationSuspended
		}
	} else if e := g.requireControlLineOpen(ctx, tx, *s); e != nil {
		return e
	}
	if g.cfg.Controls == nil {
		return kernel.ErrInvalid
	}
	item := "script"
	if s.attempt.Selection.CapabilityCode != "script.generate" {
		item = s.shot.ID
	}
	if g.cfg.RepairID != "" {
		item = g.cfg.RepairID
	}
	if s.regeneration != nil {
		item = m1InternalID(s.regeneration.RootJobID, "included-regeneration", item)
	}
	_, e = ai.QueueExecutionTx(ctx, store, *g.cfg.Controls, g.cfg.Budget, ai.ExecutionControlInput{WorkspaceID: s.attempt.WorkspaceID, AttemptID: s.attempt.ID, ItemKey: item, QuerySupported: s.attempt.Selection.CapabilityCode == "video.image_to_video"})
	s.controlled = e == nil
	return e
}

func (g *m1Generator) controlStep(ctx context.Context, s m1GenerationScope, kind string) (ai.ExecutionControlDecision, error) {
	var d ai.ExecutionControlDecision
	e := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if s.validationSource != "" {
			if _, e := g.revalidationScope(ctx, tx, s.attempt.Selection.CapabilityCode); e != nil {
				return e
			}
		} else if _, e := g.gates(ctx, tx, s.input); e != nil {
			return e
		}
		if e := g.checkExecutionConstraints(ctx, tx, s, false); e != nil {
			return e
		}
		var e error
		d, e = g.stepControlTx(ctx, tx, g.cfg.Budget, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: s.attempt.WorkspaceID, AttemptID: s.attempt.ID, Kind: kind})
		return e
	})
	return d, e
}

func m1ControlDeferral(d ai.ExecutionControlDecision, forceQueryWait bool) (*WorkflowStageResult, error) {
	switch d.Action {
	case "ready", "ready_query":
		if d.Action == "ready" || !forceQueryWait {
			return nil, nil
		}
	case "completed":
		if d.AllowPublish {
			return nil, nil
		}
		return nil, kernel.ErrConflict
	case "closed", "risk_closed", "queue_expired", "attempt_limit", "scope_closed", "canceled":
		return nil, errM1GenerationSuspended
	case "wait", "reconcile":
	default:
		return nil, kernel.ErrConflict
	}
	if d.NextCheckAt.IsZero() {
		return nil, kernel.ErrConflict
	}
	reason := "account_wait"
	if d.HoldSlot {
		reason = "external_wait"
		if d.ExternalID == "" {
			reason = "reconciling"
		}
	}
	return &WorkflowStageResult{Deferral: &WorkflowStageDeferral{Until: d.NextCheckAt, Reason: reason}}, nil
}
func (g *m1Generator) controlWait(ctx context.Context, s m1GenerationScope, forceQueryWait bool) (*WorkflowStageResult, error) {
	if !s.controlled {
		return nil, nil
	}
	d, e := g.controlStep(ctx, s, "advance")
	if e != nil {
		return nil, e
	}
	return m1ControlDeferral(d, forceQueryWait)
}
func (g *m1Generator) controlledError(ctx context.Context, s m1GenerationScope, cause error) (WorkflowStageResult, error) {
	if s.validationSource == "" {
		e := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error { return g.requireControlLineOpen(ctx, tx, s) })
		if e != nil {
			return WorkflowStageResult{}, e
		}
	}

	if wait, e := g.controlWait(ctx, s, true); e != nil {
		return WorkflowStageResult{}, e
	} else if wait != nil {
		return *wait, nil
	}
	return WorkflowStageResult{}, cause
}

// Run inside the existing result transaction; no actor/wallet locks are taken
// after the job lock. The original control deadline is checked again at publish.
func (g *m1Generator) requireControlPublication(ctx context.Context, tx *sql.Tx, s m1GenerationScope) error {
	if !s.controlled {
		if e := aistore.New(tx).LockExecutionAccount(ctx, s.attempt.Selection.Provider, s.attempt.Selection.AccountRef, s.attempt.Selection.Region); e != nil {
			return e
		}
		return g.requireControlLineOpen(ctx, tx, s)
	}
	d, e := g.stepControlTx(ctx, tx, g.cfg.Budget, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: s.attempt.WorkspaceID, AttemptID: s.attempt.ID, Kind: "advance"})
	if e != nil {
		return e
	}
	if e := g.requireControlLineOpen(ctx, tx, s); e != nil {
		return e
	}
	if d.Action != "completed" || !d.AllowPublish {
		return kernel.ErrConflict
	}
	return nil
}

func (g *m1Generator) observationTime(ctx context.Context, tx *sql.Tx, s m1GenerationScope) (time.Time, error) {
	if s.controlled {
		return aistore.New(tx).ControlNow(ctx)
	}
	return g.cfg.Clock(), nil
}
