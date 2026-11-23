package application

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

var errM1GenerationSuspended = errors.New("M1 generation suspended; local risk maintenance remains active")

const m1ControlConsumer = "m1-credits-closure-v1"

type m1SuppressedCharge struct{ proof string }

func (e *m1SuppressedCharge) Error() string { return "M1 source charging range closed" }

func m1Suspension(e error) error {
	var blocked *assets.LicenseBlockedError
	if errors.Is(e, kernel.ErrForbidden) || errors.Is(e, workspace.ErrWorkspaceRestricted) || errors.Is(e, assets.ErrLicenseCheckRequired) || errors.As(e, &blocked) {
		return errors.Join(errM1GenerationSuspended, e)
	}
	return e
}

// This authority maintains already accepted local risk. Only quote-funded
// execution may close an original charging range. It cannot decrypt input or
// grant any HTTP permit.
func (g *m1Generator) controlAuthority(ctx context.Context, tx *sql.Tx, o ai.ExecutionControlOrigin) (billing.MarketingBudget, billing.QuoteLineSnapshot, error) {
	var zero billing.MarketingBudget
	var line billing.QuoteLineSnapshot
	a := o.Attempt
	if a.WorkspaceID != g.cfg.WorkspaceID || o.TaskID != g.cfg.TaskID || o.Reference != g.cfg.Budget.Reference {
		return zero, line, kernel.ErrForbidden
	}
	creates := creationstore.New(tx, creationstore.References{})
	id := creation.RequestExecutionIdentity{WorkspaceID: a.WorkspaceID, ProjectID: o.ProjectID, TaskID: o.TaskID, RequestID: o.RequestID, WorkflowType: "marketing_video"}
	origin, found, e := creates.ReadExecutionRequestOrigin(ctx, id)
	if e != nil {
		return zero, line, e
	}
	if !found || origin.Identity != id || origin.ActorID == "" || len(origin.Ciphertext) != 0 {
		return zero, line, kernel.ErrConflict
	}
	budgetTask := o.TaskID
	if g.cfg.RepairID != "" {
		budgetTask, e = g.repairControlSourceTask(ctx, tx, o)
		if e != nil {
			return zero, line, e
		}
	}
	b, found, e := billingstore.New(tx).ReadMarketingBudget(ctx, a.WorkspaceID, budgetTask, false)
	if e != nil {
		return zero, line, e
	}
	if !found || b.ProjectID != o.ProjectID {
		return zero, line, kernel.ErrConflict
	}
	payments := billingstore.New(tx)
	if a.UnitID == b.BaseUnitID {
		if _, e = payments.GenerationQuoteID(ctx, a.WorkspaceID, a.UnitID); e != nil {
			return zero, line, e
		}
		line, e = m1StageLine(b.Lines, a.Selection.CapabilityCode)
		if e != nil {
			return zero, line, e
		}
	} else {
		if g.cfg.RepairID != "" {
			return zero, line, kernel.ErrConflict
		}
		regeneration, found, e := findRegenerationForJob(ctx, tx, a.WorkspaceID, a.JobID)
		if e != nil {
			return zero, line, e
		}
		if found {
			_, line, e = paidRegenerationFunding(ctx, payments, b, regeneration)
			if e != nil {
				return zero, line, e
			}
			if regeneration.FundingUnitID != a.UnitID {
				return zero, line, kernel.ErrConflict
			}
			if regeneration.Kind == billing.RegenerateScriptAndStoryboard && a.Selection.CapabilityCode == "image.generate" {
				line, e = m1StageLine(b.Lines, a.Selection.CapabilityCode)
				if e != nil {
					return zero, line, e
				}
			}
			if line.CapabilityCode != a.Selection.CapabilityCode {
				return zero, line, kernel.ErrConflict
			}
		} else {
			job, e := workflowstore.New(tx).ReadTaskWaitRecoveryJob(ctx, a.WorkspaceID, a.RunID, a.JobID)
			if e != nil {
				return zero, line, e
			}
			funding, e := readM1WaitRecoveryFunding(ctx, payments, b, job.Command)
			if e != nil {
				return zero, line, e
			}
			if funding.UnitID != a.UnitID || funding.Line.CapabilityCode != a.Selection.CapabilityCode {
				return zero, line, kernel.ErrConflict
			}
			line = funding.Line
		}
	}
	bound, ok := g.cfg.Models[a.Selection.CapabilityCode]
	if !ok || bound.Model != a.Selection.Model || bound.SpecDigest != m1SpecDigest(line.TierSpec) || a.Selection.CapabilityVersionID != line.CapabilityVersionID || a.Selection.TierVersionID != line.TierVersionID || a.Selection.Provider != g.cfg.Budget.Provider || a.Selection.AccountRef != g.cfg.Budget.AccountRef || a.Selection.Region != g.cfg.Budget.Region {
		return zero, line, kernel.ErrConflict
	}
	return b, line, nil
}

// Read immutable authority and origin metadata only: maintenance must remain
// available after revocation without loading a frozen storyboard/private body.
func (g *m1Generator) repairControlSourceTask(ctx context.Context, tx *sql.Tx, o ai.ExecutionControlOrigin) (string, error) {
	a := o.Attempt
	origin, found, e := creationstore.New(tx, creationstore.References{}).FindRepairTaskOrigin(ctx, a.WorkspaceID, g.cfg.RepairID)
	if e != nil {
		return "", e
	}
	if !found || origin.TaskID != o.TaskID || origin.RequestID != o.RequestID || origin.ProjectID != o.ProjectID || a.Number != 1 || o.ItemKey != g.cfg.RepairID {
		return "", kernel.ErrConflict
	}
	authority, found, e := aistore.New(tx).FindRepairExecutionAuthority(ctx, a.WorkspaceID, g.cfg.RepairID)
	if e != nil {
		return "", e
	}
	if !found || authority.TaskID != o.TaskID || authority.RequestID != o.RequestID || authority.RunID != a.RunID || authority.UnitID != a.UnitID || authority.Reference != o.Reference || authority.SourceDigest != origin.ScopeDigest || authority.CompilerRule != a.Metadata.CompilationRule || authority.ProfileDigest != m1ExecutionProfile(g.cfg.WorkspaceID, g.cfg.TaskID, g.cfg.Models) {
		return "", kernel.ErrConflict
	}
	for _, stage := range authority.Stages {
		if stage.Selection == a.Selection && stage.VerificationID == a.Metadata.ExecutionVerificationID && ((stage.ConstraintSourceDigest != "" && stage.ConstraintSourceDigest == a.Metadata.ExecutionSourceDigest) || (stage.ConstraintsDigest != "" && stage.ConstraintsDigest == a.Metadata.ExecutionConstraintsDigest)) {
			return origin.SourceTaskID, nil
		}
	}
	return "", kernel.ErrConflict
}

func (g *m1Generator) maintenanceBudget(ctx context.Context, tx *sql.Tx) (ai.ExecutionBudgetPolicy, error) {
	p, e := aistore.New(tx).ReadExecutionBudgetPolicy(ctx, g.cfg.Budget.Reference)
	if e != nil {
		return p, e
	}
	original := g.cfg.Budget
	if p.MaxCalls < original.MaxCalls {
		return p, kernel.ErrConflict
	}
	original.MaxCalls = p.MaxCalls
	if original != p {
		return p, kernel.ErrConflict
	}
	return p, nil
}

func (g *m1Generator) maintainControlDispositions(ctx context.Context) error {
	if g.cfg.Controls == nil {
		return nil
	}
	var origins []ai.ExecutionControlOrigin
	e := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var e error
		origins, e = aistore.New(tx).ListPendingTaskControls(ctx, g.cfg.WorkspaceID, g.cfg.TaskID, g.cfg.Budget.Reference)
		return e
	})
	if e != nil {
		return e
	}
	for _, o := range origins {
		if e = g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
			if _, _, e := g.controlAuthority(ctx, tx, o); e != nil {
				return e
			}
			b, e := g.maintenanceBudget(ctx, tx)
			if e != nil {
				return e
			}
			// advance never returns an HTTP permit, regardless of actor/license state.
			_, e = g.stepControlTx(ctx, tx, b, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: o.Attempt.WorkspaceID, AttemptID: o.Attempt.ID, Kind: "advance"})
			return e
		}); e != nil {
			return e
		}
	}
	var closures []ai.ExecutionControlClosure
	e = g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var e error
		closures, e = aistore.New(tx).ListPendingControlClosures(ctx, g.cfg.WorkspaceID, g.cfg.TaskID, g.cfg.Budget.Reference, m1ControlConsumer)
		return e
	})
	if e != nil {
		return e
	}
	for _, c := range closures {
		if e = g.consumeControlClosure(ctx, c); e != nil {
			return e
		}
	}
	var signals []ai.ExecutionControlClosure
	e = g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var e error
		signals, e = aistore.New(tx).ListTaskControlSignals(ctx, g.cfg.WorkspaceID, g.cfg.TaskID, g.cfg.Budget.Reference)
		return e
	})
	if e != nil {
		return e
	}
	for _, signal := range signals {
		if e = g.consumeTaskControl(ctx, signal); e != nil {
			return e
		}
	}
	return g.suppressClosedStageOutputs(ctx)
}
func (g *m1Generator) consumeControlClosure(ctx context.Context, c ai.ExecutionControlClosure) error {
	if g.cfg.RepairID != "" {
		return g.consumeTaskControl(ctx, c)
	}
	return g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		o := c.Origin
		a := o.Attempt
		if a.Number != 1 {
			return kernel.ErrForbidden
		}
		// An included regeneration carries its own control scope. Its
		// closure is consumed by the task control path without closing the
		// original paid line.
		if _, found, err := findRegenerationForJob(ctx, tx, a.WorkspaceID, a.JobID); err != nil || found {
			return err
		}
		_, line, e := g.controlAuthority(ctx, tx, o)
		if e != nil {
			return e
		}
		if e = workspacestore.New(tx).LockIdentity(ctx, a.WorkspaceID); e != nil {
			return e
		}
		return g.settleControlClosureTx(ctx, tx, c, line)
	})
}

func (g *m1Generator) settleControlClosureTx(ctx context.Context, tx *sql.Tx, c ai.ExecutionControlClosure, line billing.QuoteLineSnapshot) error {
	a := c.Origin.Attempt
	quote, e := billingstore.New(tx).GenerationQuoteID(ctx, a.WorkspaceID, a.UnitID)
	if e != nil {
		return e
	}
	fact := billing.SettlementFact{Kind: "close", Reason: "no_delivery", PolicyVersion: billing.M1SettlementPolicy, ProofID: c.ID}
	if c.Kind == "canceled" {
		fact.Reason = "canceled"
	}
	_, e = billing.New(nil, g.cfg.Clock).ApplySettlementTx(ctx, billingstore.New(tx), a.WorkspaceID, quote, line.Key, c.ID, c.ID, func(ctx context.Context, wid, unit, key, proof string) (billing.SettlementFact, error) {
		if wid != a.WorkspaceID || unit != a.UnitID || key != line.Key || proof != c.ID {
			return billing.SettlementFact{}, kernel.ErrConflict
		}
		source, e := aistore.New(tx).ControlClosure(ctx, wid, proof)
		if e != nil {
			return billing.SettlementFact{}, e
		}
		if source.ID != c.ID || source.Kind != c.Kind || source.Origin.Attempt.ID != a.ID || source.Origin.Attempt.Number != 1 {
			return billing.SettlementFact{}, kernel.ErrConflict
		}
		effective, e := g.maintenanceBudget(ctx, tx)
		if e != nil {
			return billing.SettlementFact{}, e
		}
		d, e := g.stepControlTx(ctx, tx, effective, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: wid, AttemptID: a.ID, Kind: "advance"})
		if e != nil {
			return billing.SettlementFact{}, e
		}
		if d.Action != "closed" {
			return billing.SettlementFact{}, kernel.ErrConflict
		}
		return fact, nil
	})
	if e != nil {
		return e
	}
	return aistore.New(tx).ConsumeControlClosure(ctx, ai.ExecutionControlConsumption{WorkspaceID: a.WorkspaceID, AttemptID: a.ID, EventID: c.ID, Consumer: m1ControlConsumer, UnitID: a.UnitID, LineKey: line.Key, EffectID: c.ID})
}

func (g *m1Generator) closeFailedPaidRegenerationRootTx(ctx context.Context, tx *sql.Tx, jobs *workflowstore.Store, current creation.TaskOutcome) error {
	if g.cfg.RepairID != "" || current.ScopeID == "" || current.Cycle != 0 || (current.Status != "failed" && current.Status != "canceled") {
		return nil
	}
	scope, found, err := creationstore.New(tx, creationstore.References{}).FindExecutionScope(ctx, current.WorkspaceID, current.ScopeID)
	if err != nil || !found || scope.CommandKind != workflow.MarketingRegenerationKind {
		return err
	}
	payments := billingstore.New(tx)
	action, found, err := payments.FindMarketingRegenerationScope(ctx, current.WorkspaceID, current.ScopeID)
	if err != nil || !found || action.FundingUnitID == "" {
		return err
	}
	result, found, err := jobs.FindJobResult(ctx, current.WorkspaceID, current.ScopeID)
	if err != nil || !found || (result.Status != "failed" && result.Status != "canceled") {
		return err
	}
	if _, found, err := aistore.New(tx).FindAttempt(ctx, current.WorkspaceID, current.ScopeID, 1); err != nil || found {
		// An existing attempt requires its own native or control proof.
		return err
	}
	budget, found, err := payments.ReadMarketingBudget(ctx, current.WorkspaceID, current.TaskID, false)
	if err != nil {
		return err
	}
	if !found {
		return kernel.ErrConflict
	}
	quote, line, err := paidRegenerationFunding(ctx, payments, budget, action)
	if err != nil {
		return err
	}
	id := m1InternalID(result.ID, "regeneration-not-started", line.Key)
	bill := billing.New(nil, g.cfg.Clock)
	_, err = bill.ApplySettlementTx(ctx, payments, current.WorkspaceID, quote, line.Key, id, id, func(_ context.Context, wid, unit, key, proof string) (billing.SettlementFact, error) {
		if wid != current.WorkspaceID || unit != action.FundingUnitID || key != line.Key || proof != id {
			return billing.SettlementFact{}, kernel.ErrConflict
		}
		return billing.SettlementFact{Kind: "close", Reason: "unused", PolicyVersion: billing.M1SettlementPolicy, ProofID: id}, nil
	})
	return err
}

func m1PublishedAttempt(ctx context.Context, tx *sql.Tx, output creation.StageOutput) (ai.Attempt, error) {
	a, found, e := aistore.New(tx).FindAttempt(ctx, output.WorkspaceID, output.JobID, 1)
	if e != nil {
		return ai.Attempt{}, e
	}
	if !found || a.ID != output.AttemptID || a.RunID != output.RunID {
		return ai.Attempt{}, kernel.ErrConflict
	}
	return a, nil
}

// Called by the settlement verifier AFTER its wallet lock, never followed by a
// job/DAG lock in this transaction. All account-level gates serialize together.
func (g *m1Generator) requireControlCharge(ctx context.Context, tx *sql.Tx, output creation.StageOutput) error {
	s := aistore.New(tx)
	a, e := m1PublishedAttempt(ctx, tx, output)
	if e != nil {
		return e
	}
	_, controlled, e := s.LoadExecutionTicket(ctx, a.WorkspaceID, a.ID)
	if e != nil {
		return e
	}
	if controlled {
		if g.cfg.Controls == nil {
			return kernel.ErrConflict
		}
		b, e := g.maintenanceBudget(ctx, tx)
		if e != nil {
			return e
		}
		d, e := g.stepControlTx(ctx, tx, b, ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: a.WorkspaceID, AttemptID: a.ID, Kind: "advance"})
		if e != nil {
			return e
		}
		if !d.AllowCharge {
			proof, e := s.ControlAttemptClosure(ctx, a.WorkspaceID, a.ID)
			if e != nil {
				return e
			}
			if proof != "" {
				return &m1SuppressedCharge{proof: proof}
			}
			return kernel.ErrConflict
		}
	} else if e = s.LockExecutionAccount(ctx, a.Selection.Provider, a.Selection.AccountRef, a.Selection.Region); e != nil {
		return e
	}
	proof, e := s.ControlAttemptClosure(ctx, a.WorkspaceID, a.ID)
	if e != nil {
		return e
	}
	if proof != "" {
		return &m1SuppressedCharge{proof: proof}
	}
	return nil
}

// The merchant reader can confirm an already published original charge using
// persisted policy under the wallet and account locks. It issues no control
// events or permits. Terminal native observations are immutable.
func requirePublishedVideoCharge(ctx context.Context, tx *sql.Tx, output creation.StageOutput, unitID string) error {
	s := aistore.New(tx)
	wid := output.WorkspaceID
	a, found, err := s.FindAttempt(ctx, wid, output.JobID, 1)
	if err != nil {
		return err
	}
	if !found || a.ID != output.AttemptID || a.RunID != output.RunID || a.UnitID != unitID || a.Selection.CapabilityCode != "video.image_to_video" {
		return kernel.ErrConflict
	}
	if err = s.LockExecutionAccount(ctx, a.Selection.Provider, a.Selection.AccountRef, a.Selection.Region); err != nil {
		return err
	}
	proof, err := s.ControlAttemptClosure(ctx, wid, a.ID)
	if err != nil {
		return err
	}
	if proof != "" {
		return kernel.ErrConflict
	}
	ticket, controlled, err := s.LoadExecutionTicket(ctx, wid, a.ID)
	if err != nil || !controlled {
		return err
	}
	policy, err := s.ReadExecutionControlPolicy(ctx, ticket.Reference)
	if err != nil {
		return err
	}
	history, err := s.ReadSubmissionHistory(ctx, wid, a.ID)
	if err != nil {
		return err
	}
	if len(history) == 0 || ticket.AdmittedAt.IsZero() {
		return kernel.ErrConflict
	}
	last := history[len(history)-1]
	if last.State != "succeeded" {
		return kernel.ErrConflict
	}
	n, closed, err := s.ExecutionItemSubmissions(ctx, a, ticket.ItemKey)
	if err != nil {
		return err
	}
	now, err := s.ControlNow(ctx)
	if err != nil {
		return err
	}
	v := ai.ExecutionControlView{Ticket: ticket, NativeState: last.State, NativeObservedAt: last.ObservedAt, SentAttempts: n, ItemClosed: closed}
	d, err := ai.PlanExecutionControl(policy, v, ai.ExecutionQueueState{}, now)
	if err != nil {
		return err
	}
	if !d.AllowCharge {
		return kernel.ErrConflict
	}
	return nil
}

func (g *m1Generator) taskControlClosed(ctx context.Context) (bool, error) {
	var closed bool
	e := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var e error
		closed, e = creationstore.New(tx, creationstore.References{}).CurrentTaskControlClosed(ctx, g.cfg.WorkspaceID, g.cfg.TaskID)
		return e
	})
	return closed, e
}
func (g *m1Generator) requireControlLineOpen(ctx context.Context, tx *sql.Tx, s m1GenerationScope) error {
	// An operator's independent verification does not borrow merchant delivery or
	// billing authority, and is excluded from merchant line-closing consumption.
	if s.validationSource != "" {
		return nil
	}
	if g.cfg.RepairID != "" {
		origin, e := aistore.New(tx).ControlOrigin(ctx, s.attempt.WorkspaceID, s.attempt.ID)
		if e != nil {
			return e
		}
		if _, _, e = g.controlAuthority(ctx, tx, origin); e != nil {
			return e
		}
		closed, e := creationstore.New(tx, creationstore.References{}).CurrentTaskControlClosed(ctx, s.attempt.WorkspaceID, g.cfg.TaskID)
		if e != nil {
			return e
		}
		if closed {
			return errM1GenerationSuspended
		}
		proof, e := aistore.New(tx).ControlAttemptClosure(ctx, s.attempt.WorkspaceID, s.attempt.ID)
		if e != nil {
			return e
		}
		if proof != "" {
			return errM1GenerationSuspended
		}
		return nil
	}
	closed, e := billingstore.New(tx).GenerationLineClosed(ctx, s.attempt.WorkspaceID, s.attempt.UnitID, s.line.Key)
	if e != nil {
		return e
	}
	if closed {
		return errM1GenerationSuspended
	}
	proof, e := aistore.New(tx).ControlAttemptClosure(ctx, s.attempt.WorkspaceID, s.attempt.ID)
	if e != nil {
		return e
	}
	if proof != "" {
		return errM1GenerationSuspended
	}
	return nil
}

func (g *m1Generator) suspendedWait(ctx context.Context, j workflow.LeasedJob) (WorkflowStageDeferral, error) {
	var wait WorkflowStageDeferral
	if j.WorkspaceID != g.cfg.WorkspaceID || j.VideoTaskID != g.cfg.TaskID || g.cfg.Controls == nil {
		return wait, kernel.ErrConflict
	}
	e := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		now, e := workflowstore.New(tx).DBNow(ctx)
		if e != nil {
			return e
		}
		wait = WorkflowStageDeferral{Until: now.Add(g.cfg.Controls.BackoffMax), Reason: "reconciling"}
		return nil
	})
	return wait, e
}

func (g *m1Generator) suppressClosedStageOutputs(ctx context.Context) error {
	var origins []creation.StageConsumptionOrigin
	e := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var e error
		origins, e = creationstore.New(tx, creationstore.References{}).ListUnconsumedStageOrigins(ctx, g.cfg.WorkspaceID, g.cfg.TaskID)
		return e
	})
	if e != nil {
		return e
	}
	for _, o := range origins {
		if e = g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
			store := aistore.New(tx)
			a, found, e := store.FindAttempt(ctx, o.WorkspaceID, o.JobID, 1)
			if e != nil {
				return e
			}
			if !found || a.ID != o.AttemptID || a.RunID != o.RunID {
				return kernel.ErrConflict
			}
			proof, e := store.ControlAttemptClosure(ctx, o.WorkspaceID, a.ID)
			if e != nil {
				return e
			}
			if proof == "" {
				return nil
			}
			// Legacy ordinary outputs may predate control tickets. Their
			// immutable publication still identifies the original line.
			origin := ai.ExecutionControlOrigin{Attempt: a, ProjectID: o.ProjectID, TaskID: o.TaskID, RequestID: o.RequestID, Reference: g.cfg.Budget.Reference}
			if g.cfg.RepairID != "" {
				origin, e = store.ControlOrigin(ctx, o.WorkspaceID, a.ID)
				if e != nil {
					return e
				}
				if origin.ProjectID != o.ProjectID || origin.TaskID != o.TaskID || origin.RequestID != o.RequestID {
					return kernel.ErrConflict
				}
			}
			if _, _, e = g.controlAuthority(ctx, tx, origin); e != nil {
				return e
			}
			if e = store.LockExecutionAccount(ctx, a.Selection.Provider, a.Selection.AccountRef, a.Selection.Region); e != nil {
				return e
			}
			return creationstore.New(tx, creationstore.References{}).SuppressStageOrigin(ctx, o, proof)
		}); e != nil {
			return e
		}
	}
	return nil
}
