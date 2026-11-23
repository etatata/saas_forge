package application

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// A completed paid frame keeps its own preview scope. The released video
// line belongs to the historical expiry, while creative approval follows
// the current preview and document.
func releasedPreviewExpiry(ctx context.Context, tx *sql.Tx, current creation.TaskOutcome) (string, error) {
	if current.Status != "awaiting_confirmation" || current.ScopeID == "" || current.Cycle < 1 {
		return "", kernel.ErrConflict
	}
	creates := creationstore.New(tx, creationstore.References{})
	scope, found, err := creates.FindExecutionScope(ctx, current.WorkspaceID, current.ScopeID)
	if err != nil {
		return "", err
	}
	if !found || scope.CommandKind != workflow.MarketingRegenerationKind || scope.Phase != "preview" {
		return "", kernel.ErrConflict
	}
	record, found, err := billingstore.New(tx).FindMarketingRegenerationScope(ctx, current.WorkspaceID, current.ScopeID)
	if err != nil {
		return "", err
	}
	if !found || record.FundingUnitID == "" || record.ExpiryEventID == "" || record.TaskID != current.TaskID {
		return "", kernel.ErrConflict
	}
	deadline, err := creates.CurrentTaskWaitDeadline(ctx, current.WorkspaceID, current.TaskID, creation.WaitForStoryboard)
	if err != nil {
		return "", err
	}
	if err := requireTaskWaitUnexpired(ctx, creates, deadline); err != nil {
		return "", err
	}
	return record.ExpiryEventID, nil
}

func (s *Service) releasedPreviewProductionTermsTx(ctx context.Context, tx *sql.Tx, expired creation.TaskWaitExpiry, current creation.TaskOutcome, revision int64) (taskWaitRecoveryQuoteScope, billing.QuoteLineSpec, error) {
	var empty taskWaitRecoveryQuoteScope
	var noLine billing.QuoteLineSpec
	payments := billingstore.New(tx)
	budget, found, err := payments.ReadMarketingBudget(ctx, current.WorkspaceID, current.TaskID, false)
	if err != nil {
		return empty, noLine, err
	}
	if !found || budget.ProjectID != current.ProjectID {
		return empty, noLine, kernel.ErrConflict
	}
	release, err := payments.PaidPreviewVideoReleaseEvent(ctx, current.WorkspaceID, budget.ID, current.ScopeID)
	if err != nil {
		return empty, noLine, err
	}
	jobs := workflowstore.New(tx)
	facts, err := jobs.LockExecutionOutcome(ctx, current.WorkspaceID, current.ScopeID)
	if err != nil {
		return empty, noLine, err
	}
	if facts.Graph == nil || facts.Run.ProjectID != current.ProjectID || facts.Run.VideoTaskID != current.TaskID ||
		facts.Graph.Scope.ProjectRevision != revision || facts.Evaluation.Status != "succeeded" || facts.TaskCycle() != current.Cycle {
		return empty, noLine, kernel.ErrConflict
	}
	creates := creationstore.New(tx, creationstore.References{})
	script, _, err := marketingPreviewOutputs(ctx, tx, creates, jobs, facts)
	if err != nil {
		return empty, noLine, err
	}
	line, demand, storyboard, err := s.planTaskWaitReleasedProductionTx(ctx, tx, budget, facts.Graph.Scope, release, script.Output.RunID)
	if err != nil {
		return empty, noLine, err
	}
	if err := requireRegenerationRecoveryPreview(ctx, tx, creates, jobs, facts, storyboard); err != nil {
		return empty, noLine, err
	}
	source, err := workflow.FreezeTaskWaitRecoverySource(facts, current.Cycle)
	if err != nil {
		return empty, noLine, err
	}
	consumed, err := payments.TaskWaitReleaseConsumed(ctx, current.WorkspaceID, line.CloseActionID)
	if err != nil {
		return empty, noLine, err
	}
	if consumed {
		return empty, noLine, kernel.ErrConflict
	}
	spec, err := line.CumulativeQuoteSpec(demand.Quantity)
	if err != nil {
		return empty, noLine, err
	}
	approvedRevision := current.Revision
	if current.Status == "user_not_continued" {
		approvedRevision--
	}
	return taskWaitRecoveryQuoteScope{
		TaskWaitRecoveryTerms: workflow.TaskWaitRecoveryTerms{
			ExpiryEventID: expired.EventID, VideoTaskID: current.TaskID, OriginalScopeID: expired.ScopeID, OriginalCycle: expired.Cycle,
			Source: source, Demand: demand, Storyboard: storyboard, ReleasedPreviewRevision: approvedRevision,
		},
		Kind: billing.TaskWaitRecoveryQuoteKind, TaskOutcomeRevision: expired.Revision, Remainder: []billing.TaskWaitRemainderLine{line},
	}, spec, nil
}

func liveReleasedPreviewExpiry(ctx context.Context, tx *sql.Tx, current creation.TaskOutcome) (string, error) {
	event, err := releasedPreviewExpiry(ctx, tx, current)
	if errors.Is(err, kernel.ErrConflict) {
		return "", nil
	}
	return event, err
}
