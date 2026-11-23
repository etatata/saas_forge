package application

import (
	"context"
	"database/sql"
	"encoding/json"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/billing/metering"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func requireRegenerationRecoveryPreview(ctx context.Context, tx *sql.Tx, creates *creationstore.Store, jobs *workflowstore.Store, facts workflow.ExecutionOutcome, production *workflow.TaskWaitRecoveryProduction) error {
	if production == nil {
		return kernel.ErrConflict
	}
	_, frames, err := marketingPreviewOutputs(ctx, tx, creates, jobs, facts)
	if err != nil {
		return err
	}
	doc, err := m1FrozenDocument(production.Snapshot)
	if err != nil {
		return err
	}
	frameByShot := make(map[string]string, len(frames))
	for _, frame := range frames {
		frameByShot[frame.Output.ItemKey] = frame.Output.FileVersionID
	}
	for _, shot := range doc.Content.Shots {
		if shot.KeyframeVersionID == nil || frameByShot[shot.ID] != *shot.KeyframeVersionID {
			return ErrMarketingPreviewNotReady
		}
	}
	return nil
}

func (s *Service) taskWaitProductionPlanTx(ctx context.Context, tx *sql.Tx, expired creation.TaskWaitExpiry, preview workflow.DAG) (billing.TaskWaitRemainderLine, workflow.TaskWaitRecoveryDemand, *workflow.TaskWaitRecoveryProduction, error) {
	var line billing.TaskWaitRemainderLine
	var demand workflow.TaskWaitRecoveryDemand
	scope := preview.Scope
	payments := billingstore.New(tx)
	budget, found, err := payments.ReadMarketingBudget(ctx, scope.WorkspaceID, scope.TaskID, false)
	if err != nil {
		return line, demand, nil, err
	}
	if !found || budget.ProjectID != scope.ProjectID {
		return line, demand, nil, kernel.ErrConflict
	}
	closeEvent, compilerRun, err := taskWaitProductionOrigin(ctx, tx, budget, expired, preview)
	if err != nil {
		return line, demand, nil, err
	}
	return s.planTaskWaitReleasedProductionTx(ctx, tx, budget, scope, closeEvent, compilerRun)
}

func (s *Service) planTaskWaitReleasedProductionTx(ctx context.Context, tx *sql.Tx, budget billing.MarketingBudget, scope workflow.DAGScope, closeEvent, compilerRun string) (billing.TaskWaitRemainderLine, workflow.TaskWaitRecoveryDemand, *workflow.TaskWaitRecoveryProduction, error) {
	var line billing.TaskWaitRemainderLine
	var demand workflow.TaskWaitRecoveryDemand
	payments := billingstore.New(tx)
	original, err := m1StageLine(budget.Lines, "video.image_to_video")
	if err != nil {
		return line, demand, nil, err
	}
	released, err := readTaskWaitReleasedLines(ctx, payments, scope.WorkspaceID, closeEvent, budget.ID, budget.BaseUnitID, []billing.QuoteLineSnapshot{original})
	if err != nil {
		return line, demand, nil, err
	}
	line, err = taskWaitReleasedLine(released, "video.image_to_video")
	if err != nil {
		return line, demand, nil, err
	}
	frozen, err := readFrozenMarketingQuoteScope(budget.SourceScope)
	if err != nil {
		return line, demand, nil, err
	}
	if frozen.Summary.Digest == "" {
		return line, demand, nil, kernel.ErrConflict
	}
	creates := creationstore.New(tx, s.admissionReferences.Bind(tx))
	head, err := creates.ReadDocument(ctx, scope.WorkspaceID, scope.ProjectID, true)
	if err != nil {
		return line, demand, nil, err
	}
	doc, policy, err := s.projectDocumentState(ctx, tx, scope.WorkspaceID, scope.ProjectID, StoryboardProductionInput{
		VideoTaskID: scope.TaskID, ExpectedRevision: head.Revision, ExpectedProjectRevision: head.ProjectRevision,
	}, true, true)
	if err != nil {
		return line, demand, nil, err
	}
	coverage, err := storyboardCoverage(budget, doc.Content)
	if err != nil {
		return line, demand, nil, err
	}
	if len(coverage.Additional) != 0 {
		return line, demand, nil, billing.ErrAdditionalQuoteRequired
	}
	production, err := freezeM1ProductionScope(doc, policy, budget.BaseUnitID)
	if err != nil {
		return line, demand, nil, err
	}
	if production.IsSample() {
		return line, demand, nil, creation.ErrUnavailable
	}
	plan, err := m1ProductionPlan(doc, []billing.QuoteLineSnapshot{line.QuoteLineSnapshot})
	if err != nil {
		return line, demand, nil, err
	}
	history, err := payments.ReadSettlementHistory(ctx, scope.WorkspaceID, budget.BaseUnitID, line.Key)
	if err != nil {
		return line, demand, nil, err
	}
	for _, receipt := range history {
		if receipt.MeteredQuantity != "" && receipt.MeteredQuantity != "0" {
			return line, demand, nil, kernel.ErrConflict
		}
	}
	demand, err = taskWaitProductionDemand(line, doc.Content, 0)
	if err != nil {
		return line, demand, nil, err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return line, demand, nil, err
	}
	prepared := &workflow.TaskWaitRecoveryProduction{Revision: doc.Revision, Digest: doc.Digest, Snapshot: raw, Plan: plan, CompilerRunID: compilerRun}
	if production != (workflow.ProductionScope{}) {
		prepared.Production = &production
	}
	return line, demand, prepared, nil
}

func taskWaitProductionDemand(line billing.TaskWaitRemainderLine, doc creation.StoryboardContent, first int) (workflow.TaskWaitRecoveryDemand, error) {
	var demand workflow.TaskWaitRecoveryDemand
	if first < 0 || first >= len(doc.Shots) {
		return demand, kernel.ErrConflict
	}
	var usage metering.Facts
	for i, shot := range doc.Shots[first:] {
		n := i + first
		demand.Nodes = append(demand.Nodes, workflow.TaskWaitDemandNode{NodeKey: m1NodeKey("video", n), ItemKey: shot.ID})
		usage.Outputs++
		seconds, err := m1FrozenTimelineSeconds(doc, shot)
		if err != nil {
			return demand, err
		}
		usage.DurationMS += int64(seconds) * 1000
	}
	quantity, err := metering.Quantity(line.CapabilityCode, line.Unit, usage)
	if err != nil {
		return demand, err
	}
	demand.LineKey, demand.Quantity = line.Key, quantity
	return demand, nil
}

// The recovered preview has its own funded image line. The remaining video
// authority comes from the exact original release that preceded that recovery.
func taskWaitProductionOrigin(ctx context.Context, tx *sql.Tx, budget billing.MarketingBudget, expired creation.TaskWaitExpiry, preview workflow.DAG) (event, compilerRun string, err error) {
	scope := preview.Scope
	if (scope.CommandKind == "stage_start" || scope.CommandKind == workflow.MarketingRegenerationKind) && scope.UnitID == budget.BaseUnitID {
		return expired.EventID, "", nil
	}
	if scope.CommandKind != workflow.TaskWaitRecoveryKind {
		return "", "", kernel.ErrConflict
	}
	payments := billingstore.New(tx)
	completed, err := payments.TaskWaitReleaseCompleted(ctx, expired.EventID)
	if err != nil {
		return "", "", err
	}
	if !completed {
		return "", "", kernel.ErrConflict
	}
	jobs := workflowstore.New(tx)
	command, err := jobs.ReadTaskWaitRecoveryCommand(ctx, scope.WorkspaceID, scope.RunID, preview.RootJobID)
	if err != nil {
		return "", "", err
	}
	funding, err := readM1WaitRecoveryFunding(ctx, payments, budget, command)
	if err != nil {
		return "", "", err
	}
	if funding.UnitID != scope.UnitID || funding.Line.CapabilityCode != "image.generate" || funding.Terms.IsProduction() {
		return "", "", kernel.ErrConflict
	}
	lineage, err := jobs.ReadTaskWaitRecoveryLineage(ctx, command, funding.Terms)
	if err != nil {
		return "", "", err
	}
	origin := lineage[len(lineage)-1]
	source := origin.Terms.Source
	original, err := jobs.ReadExecutionRoot(ctx, scope.WorkspaceID, source.RootJobID)
	if err != nil {
		return "", "", err
	}
	if original.Run.ID != source.RunID || original.Run.VideoTaskID != scope.TaskID || original.Run.RequestID != scope.RequestID ||
		original.Run.ProjectID != scope.ProjectID || original.Run.UnitID != budget.BaseUnitID || original.CommandKind != "stage_start" {
		return "", "", kernel.ErrConflict
	}
	return origin.Command.ExpiryEventID, original.Run.ID, nil
}
