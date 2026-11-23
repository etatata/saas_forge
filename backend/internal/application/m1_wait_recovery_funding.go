package application

import (
	"context"
	"database/sql"
	"slices"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

type m1WaitRecoveryFunding struct {
	UnitID, QuoteID string
	Line            billing.QuoteLineSnapshot
	Terms           workflow.TaskWaitRecoveryTerms
	lineage         []workflow.TaskWaitRecoveryLink
}

func recoveredSampleProduction(lineage []workflow.TaskWaitRecoveryLink) *workflow.TaskWaitRecoveryProduction {
	if len(lineage) == 0 {
		return nil
	}
	doc := lineage[len(lineage)-1].Terms.Storyboard
	if doc == nil || doc.Sample == nil {
		return nil
	}
	return doc
}

func readWaitRecoverySampleProof(ctx context.Context, tx *sql.Tx, plan *workflow.TaskWaitRecoveryProduction, doc creation.StoryboardDocument, budget billing.MarketingBudget) (sampleCompositionProof, error) {
	_, digest, err := workflow.NormalizeDAGPlan(plan.Plan)
	if err != nil {
		return sampleCompositionProof{}, err
	}
	return readSamplePrefixProof(ctx, tx, *plan.Sample, digest, doc, budget)
}

// A recovery command extends the same task while funding its own execution run.
// Resolve the separately confirmed quote without using the current task scope.
func readM1WaitRecoveryFunding(ctx context.Context, store *billingstore.Store, original billing.MarketingBudget, command workflow.TaskWaitRecoveryCommand) (m1WaitRecoveryFunding, error) {
	var out m1WaitRecoveryFunding
	if original.WorkspaceID != command.WorkspaceID || original.ProjectID != command.ProjectID || original.VideoTaskID != command.TaskID || original.BaseUnitID == command.UnitID {
		return out, kernel.ErrConflict
	}
	terms, err := command.Terms()
	if err != nil {
		return out, err
	}
	quote, err := store.GenerationQuoteID(ctx, command.WorkspaceID, command.UnitID)
	if err != nil {
		return out, err
	}
	binding, err := billing.New(nil, nil).QuoteContextTx(ctx, store, command.WorkspaceID, quote)
	if err != nil {
		return out, err
	}
	if binding.UnitID != command.UnitID || binding.ProjectRef != command.ProjectID || binding.ConfirmationID != command.ConfirmationID ||
		m1SpecDigest(binding.Scope) != m1SpecDigest(command.QuoteScope) || len(binding.Lines) != 1 || binding.Lines[0].Key != terms.Demand.LineKey {
		return out, kernel.ErrConflict
	}
	return m1WaitRecoveryFunding{UnitID: command.UnitID, QuoteID: quote, Line: binding.Lines[0], Terms: terms}, nil
}

// Settlement uses the exact published child and metered attempt. Reused old
// graph checkpoints cannot supply a new charge proof on this unit.
func m1PublishedRecoveryFunding(ctx context.Context, tx *sql.Tx, original billing.MarketingBudget, output creation.StageOutput, result string) (m1WaitRecoveryFunding, error) {
	jobs := workflowstore.New(tx)
	job, err := jobs.ReadTaskWaitRecoveryJob(ctx, output.WorkspaceID, output.RunID, output.JobID)
	if err != nil {
		return m1WaitRecoveryFunding{}, err
	}
	funding, err := readM1WaitRecoveryFunding(ctx, billingstore.New(tx), original, job.Command)
	if err != nil {
		return funding, err
	}
	switch funding.Line.CapabilityCode {
	case "image.generate":
		if job.NodeKind != workflow.TaskWaitRecoveryKeyframe || output.Kind != "keyframe" {
			return funding, kernel.ErrConflict
		}
	case "video.image_to_video":
		if job.NodeKind != workflow.TaskWaitRecoveryVideo || output.Kind != "video" {
			return funding, kernel.ErrConflict
		}
	default:
		return funding, kernel.ErrConflict
	}
	graph, key, err := jobs.LocateDAGCheckpoint(ctx, output.WorkspaceID, output.JobID, result, output.Digest)
	if err != nil {
		return funding, err
	}
	if job.GraphID != graph || job.NodeKey != key || !slices.Contains(funding.Terms.Demand.Nodes, workflow.TaskWaitDemandNode{NodeKey: key, ItemKey: output.ItemKey}) {
		return funding, kernel.ErrConflict
	}
	return funding, nil
}
