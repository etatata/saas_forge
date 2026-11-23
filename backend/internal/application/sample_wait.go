package application

import (
	"context"
	"database/sql"
	"errors"

	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// Open the wait only after the sample's exact technical result and its billed
// source clips are durable. Review and acceptance belong to their own axes.
func recordSampleWaitIfReady(ctx context.Context, tx *sql.Tx, tasks *creationstore.Store, jobs *workflowstore.Store, task creation.TaskOutcome, facts workflow.ExecutionOutcome) error {
	graph := facts.Graph
	if task.Status != "running" || graph == nil || task.Cycle != graph.CurrentCycle || facts.Evaluation.Status != "succeeded" ||
		graph.Scope.CommandKind != "storyboard_production" || !graph.Scope.Production.IsSample() {
		return nil
	}
	wid := task.WorkspaceID
	if _, found, err := jobs.FindSampleContinuationRelease(ctx, wid, graph.Scope.CommandID); err != nil || found {
		return err
	}
	if deadline, err := tasks.CurrentTaskWaitDeadline(ctx, wid, task.TaskID, creation.WaitForSample); err != nil || !deadline.IsZero() {
		return err
	}
	works := mediastore.New(tx)
	version, found, err := works.FindVersionByOrigin(ctx, wid, graph.ID, workflow.SampleComposeNode)
	if err != nil || !found {
		return err
	}
	if version.TaskID != task.TaskID || version.ProjectID != task.ProjectID || version.RequestID != task.RequestID ||
		version.RunID != graph.Scope.RunID || version.ProductionRange != workProductionRange(graph.Scope.Production) {
		return kernel.ErrConflict
	}
	view, err := media.ReadWorkVersionTx(ctx, works, wid, version.ID)
	if err != nil || view.Output == nil || view.Output.Cycle != task.Cycle {
		return err
	}
	assessment, found, err := works.FindTechnicalAssessment(ctx, wid, view.Output.ResultID)
	if err != nil || !found {
		return err
	}
	if assessment.Input.State != "succeeded" || assessment.Evidence.SpecDigest != version.SpecDigest ||
		assessment.Input.WorkVersionID != version.ID || assessment.Input.FileID != view.Output.File.FileID ||
		assessment.Input.FileVersionID != view.Output.File.VersionID || assessment.Input.FileSHA256 != view.Output.File.SHA256 {
		return kernel.ErrConflict
	}
	head, found, err := works.FindAssessmentHead(ctx, wid, version.ID, media.TechnicalStream)
	if err != nil || !found || head.EventID != assessment.ID || head.State != "succeeded" {
		return err
	}
	payments := billingstore.New(tx)
	budget, found, err := payments.ReadMarketingBudget(ctx, wid, task.TaskID, false)
	if err != nil {
		return err
	}
	if !found || budget.ProjectID != task.ProjectID || budget.BaseUnitID != graph.Scope.UnitID || budget.BaseUnitID != version.ProductionRange.UnitID {
		return kernel.ErrConflict
	}
	release, found, err := jobs.FindStoryboardProduction(ctx, wid, task.TaskID, graph.Scope.CommandRevision)
	if err != nil {
		return err
	}
	if !found || release.ID != graph.Scope.CommandID || release.BudgetID != budget.ID || release.JobID != graph.RootJobID ||
		release.Digest != graph.Scope.CommandDigest || release.Production != graph.Scope.Production {
		return kernel.ErrConflict
	}
	doc, err := m1FrozenDocument(release.Snapshot)
	if err != nil {
		return err
	}
	proof, err := verifySampleComposition(ctx, tx, version, *view.Output, doc, *graph, facts.Nodes, budget.Lines)
	if errors.Is(err, errSampleCompositionBindingMissing) {
		return nil
	}
	if err != nil {
		return err
	}
	line, err := m1StageLine(budget.Lines, "video.image_to_video")
	if err != nil {
		return err
	}
	for _, shot := range proof.shots {
		receipt, found, err := payments.ReadSettlementProof(ctx, wid, shot.ResultID)
		if err != nil || !found {
			return err
		}
		if receipt.UnitID != budget.BaseUnitID || receipt.LineKey != line.Key || receipt.Fact.Kind != "complete" ||
			receipt.Fact.RepairScopeID != budget.ID || receipt.Fact.OutputID != shot.OutputID || receipt.Fact.OutputDigest != shot.OutputDigest {
			return kernel.ErrConflict
		}
	}
	return recordTaskWaitTx(ctx, tx, tasks, wid, task.TaskID, creation.WaitForSample)
}
