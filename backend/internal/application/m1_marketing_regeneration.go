package application

import (
	"context"
	"database/sql"
	"encoding/json"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func (g *m1Generator) regenerationAwareScript(ctx context.Context, in WorkflowStageInput) (WorkflowStageResult, error) {
	var plan *workflow.DAGPlan
	err := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		record, found, err := billingstore.New(tx).FindMarketingRegenerationScope(ctx, in.Job.WorkspaceID, in.Job.JobID)
		if err != nil || !found || record.Kind == billing.RegenerateScriptAndStoryboard {
			return err
		}
		scope, err := g.gates(ctx, tx, in)
		if err != nil {
			return err
		}
		script, _, err := regenerationSourcePreview(ctx, tx, record)
		if err != nil {
			return err
		}
		full, err := m1PreviewPlan(script.Output, scope.budget.Lines)
		if err != nil {
			return err
		}
		for i, shot := range script.Output.Content.Shots {
			if shot.ID == record.TargetKey {
				node := full.Nodes[i]
				node.Kind = workflow.RegenerationKeyframeKind
				plan = &workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{node}}
				return nil
			}
		}
		return kernel.ErrConflict
	})
	if err != nil {
		return WorkflowStageResult{}, err
	}
	if plan == nil {
		return g.script(ctx, in)
	}
	return WorkflowStageResult{Status: "succeeded",
		AuthorizePublish: func(ctx context.Context, tx *sql.Tx) error {
			return g.authorizeScopedPublication(ctx, tx, in)
		},
		Publish: func(ctx context.Context, tx *sql.Tx, result workflow.JobResult) error {
			_, err := workflow.InstallDAGTx(ctx, workflowstore.New(tx), result, *plan)
			return err
		},
	}, nil
}

func regenerationSourcePreview(ctx context.Context, tx *sql.Tx, record billing.MarketingRegeneration) (creationstore.PublishedStageOutput, []creationstore.PublishedStageOutput, error) {
	jobs := workflowstore.New(tx)
	origin, err := regenerationSourceOutcome(ctx, jobs, record)
	if err != nil {
		return creationstore.PublishedStageOutput{}, nil, err
	}
	return marketingPreviewOutputs(ctx, tx, creationstore.New(tx, creationstore.References{}), jobs, origin)
}

func regenerationSourceOutcome(ctx context.Context, jobs *workflowstore.Store, record billing.MarketingRegeneration) (workflow.ExecutionOutcome, error) {
	origin, err := jobs.ReadExecutionOutcome(ctx, record.WorkspaceID, record.SourceRootJobID)
	if err != nil {
		return workflow.ExecutionOutcome{}, err
	}
	if origin.Run.VideoTaskID != record.TaskID || origin.Graph == nil || origin.RootStatus != "succeeded" || origin.Evaluation.Status != "succeeded" {
		return workflow.ExecutionOutcome{}, kernel.ErrConflict
	}
	return origin, nil
}

func includedRegenerationSettlementFact(ctx context.Context, tx *sql.Tx, output creation.StageOutput, budget billing.MarketingBudget, line billing.QuoteLineSnapshot, fact billing.SettlementFact) (billing.SettlementFact, error) {
	if output.Kind != "script" && output.Kind != "keyframe" {
		return fact, nil
	}
	payments := billingstore.New(tx)
	regeneration, found, err := findRegenerationForJob(ctx, tx, output.WorkspaceID, output.JobID)
	if err != nil || !found {
		return fact, err
	}
	if regeneration.TaskID != output.TaskID || regeneration.BudgetID != budget.ID {
		return fact, kernel.ErrConflict
	}
	if (output.Kind == "script" && regeneration.Kind != billing.RegenerateScriptAndStoryboard) ||
		(regeneration.Kind == billing.RegenerateKeyframe && output.ItemKey != regeneration.TargetKey) {
		return fact, kernel.ErrConflict
	}
	for action := regeneration; ; {
		script, frames, err := regenerationSourcePreview(ctx, tx, action)
		if err != nil {
			return fact, err
		}
		source := script
		if output.Kind == "keyframe" {
			source = creationstore.PublishedStageOutput{}
			for _, frame := range frames {
				if frame.Output.ItemKey == output.ItemKey {
					source = frame
					break
				}
			}
		}
		if action.RootJobID == regeneration.RootJobID && regeneration.Kind == billing.RegenerateKeyframe && source.Output.ID != regeneration.SourceOutputID {
			return fact, kernel.ErrConflict
		}
		if source.Output.ID != "" {
			prior, found, err := payments.ReadSettlementProof(ctx, output.WorkspaceID, source.ResultID)
			if err != nil {
				return fact, err
			}
			if found && prior.UnitID == budget.BaseUnitID {
				if prior.LineKey != line.Key || prior.Fact.Kind != "complete" || prior.Fact.OutputID != source.Output.ID ||
					prior.Fact.OutputDigest != source.Output.Digest || prior.Fact.RepairScopeID != budget.ID {
					return fact, kernel.ErrConflict
				}
				fact.Reason = "included_regeneration"
				fact.LogicalUnitID = prior.Fact.LogicalUnitID
				fact.AuthorizationID = regeneration.RootJobID
				fact.OriginalActionID = prior.ActionID
				return fact, nil
			}
		}
		previous, found, err := payments.FindMarketingRegenerationScope(ctx, output.WorkspaceID, action.SourceRootJobID)
		if err != nil {
			return fact, err
		}
		// A paid scope may have replaced the frame without producing a
		// settlement receipt on the original unit. Keep its previous
		// matching logical unit as the basis for an included regeneration.
		if !found || previous.FundingUnitID == "" || previous.BudgetID != budget.ID || previous.TaskID != output.TaskID {
			return fact, kernel.ErrConflict
		}
		action = previous
	}
}

func findRegenerationForJob(ctx context.Context, tx *sql.Tx, wid, job string) (billing.MarketingRegeneration, bool, error) {
	jobs := workflowstore.New(tx)
	source, err := jobs.ControlJobScope(ctx, wid, job)
	if err != nil {
		return billing.MarketingRegeneration{}, false, err
	}
	return findRegenerationScope(ctx, tx, wid, source.RootJobID, source.RootKind)
}

func findRegenerationScope(ctx context.Context, tx *sql.Tx, wid, root, kind string) (billing.MarketingRegeneration, bool, error) {
	if kind != workflow.MarketingRegenerationKind {
		return billing.MarketingRegeneration{}, false, nil
	}
	record, found, err := billingstore.New(tx).FindMarketingRegenerationScope(ctx, wid, root)
	if err == nil && !found {
		err = kernel.ErrConflict
	}
	return record, found, err
}

func paidRegenerationFunding(ctx context.Context, store *billingstore.Store, budget billing.MarketingBudget, record billing.MarketingRegeneration) (string, billing.QuoteLineSnapshot, error) {
	var empty billing.QuoteLineSnapshot
	if record.FundingUnitID == "" || record.FundingUnitID == budget.BaseUnitID || record.BudgetID != budget.ID ||
		record.TaskID != budget.VideoTaskID || record.WorkspaceID != budget.WorkspaceID {
		return "", empty, kernel.ErrConflict
	}
	quote, err := store.GenerationQuoteID(ctx, record.WorkspaceID, record.FundingUnitID)
	if err != nil {
		return "", empty, err
	}
	binding, err := billing.New(nil, nil).QuoteContextTx(ctx, store, record.WorkspaceID, quote)
	if err != nil {
		return "", empty, err
	}
	var scope marketingRegenerationQuoteScope
	if json.Unmarshal(binding.Scope, &scope) != nil || scope.Kind != billing.MarketingRegenerationQuoteKind ||
		binding.UnitID != record.FundingUnitID || binding.ProjectRef != budget.ProjectID || scope.BudgetID != budget.ID || scope.TaskID != record.TaskID ||
		scope.SourceRootID != record.SourceRootJobID || scope.SourceOutputID != record.SourceOutputID || scope.ActionKind != record.Kind ||
		scope.Target != record.TargetKey || scope.ExpiryEventID != record.ExpiryEventID || len(binding.Lines) != 1 {
		return "", empty, kernel.ErrConflict
	}
	return quote, binding.Lines[0], nil
}
