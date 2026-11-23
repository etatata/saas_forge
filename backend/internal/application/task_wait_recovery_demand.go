package application

import (
	"context"
	"database/sql"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/billing/metering"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// taskWaitRecoveryDemandTx uses the original planner and result state to name
// exact unfinished billable units. Local composition never enters the quote.
func taskWaitRecoveryDemandTx(ctx context.Context, tx *sql.Tx, graph workflow.DAG, source workflow.TaskWaitRecoverySource, released []billing.TaskWaitRemainderLine) (billing.TaskWaitRemainderLine, workflow.TaskWaitRecoveryDemand, error) {
	var line billing.TaskWaitRemainderLine
	var demand workflow.TaskWaitRecoveryDemand
	capability, keyPrefix := "video.image_to_video", "video"
	switch source.CommandKind {
	case "stage_start":
		capability, keyPrefix = "image.generate", "frame"
	case "storyboard_production":
	case workflow.TaskWaitRecoveryKind:
		return continuedTaskWaitRecoveryDemandTx(ctx, tx, graph, source, released)
	default:
		return line, demand, kernel.ErrConflict
	}
	line, err := taskWaitReleasedLine(released, capability)
	if err != nil {
		return line, demand, err
	}
	var content creation.StoryboardContent
	var expected workflow.DAGPlan
	lines := []billing.QuoteLineSnapshot{line.QuoteLineSnapshot}
	if keyPrefix == "frame" {
		output, found, err := creationstore.New(tx, creationstore.References{}).FindPublishedStageOutput(ctx, graph.Scope.WorkspaceID, source.RootResultID)
		if err != nil {
			return line, demand, err
		}
		if !found || output.JobID != source.RootJobID || output.TaskID != graph.Scope.TaskID || output.Kind != "script" || output.Content == nil {
			return line, demand, kernel.ErrConflict
		}
		content = *output.Content
		expected, err = m1PreviewPlan(output, lines)
		if err != nil {
			return line, demand, err
		}
	} else {
		release, found, err := workflowstore.New(tx).FindStoryboardProduction(ctx, graph.Scope.WorkspaceID, graph.Scope.TaskID, source.CommandRevision)
		if err != nil {
			return line, demand, err
		}
		if !found || release.ID != source.CommandID || release.RunID != graph.Scope.RunID || release.JobID != source.RootJobID || release.Digest != source.CommandDigest {
			return line, demand, kernel.ErrConflict
		}
		if release.Production.IsSample() {
			return line, demand, creation.ErrUnavailable
		}
		doc, err := m1FrozenDocument(release.Snapshot)
		if err != nil {
			return line, demand, err
		}
		content = doc.Content
		plans, err := m1SampleProductionPlans(doc, lines, release.Production)
		if err != nil {
			return line, demand, err
		}
		expected = plans.First
	}
	if _, hash, err := workflow.NormalizeDAGPlan(expected); err != nil || hash != source.PlanDigest {
		return line, demand, kernel.ErrConflict
	}
	return meterTaskWaitRecoveryDemand(ctx, tx, graph, source, line, content, keyPrefix)
}

func continuedTaskWaitRecoveryDemandTx(ctx context.Context, tx *sql.Tx, graph workflow.DAG, source workflow.TaskWaitRecoverySource, released []billing.TaskWaitRemainderLine) (billing.TaskWaitRemainderLine, workflow.TaskWaitRecoveryDemand, error) {
	var line billing.TaskWaitRemainderLine
	var demand workflow.TaskWaitRecoveryDemand
	if len(released) != 1 {
		return line, demand, kernel.ErrConflict
	}
	scope := graph.Scope
	jobs := workflowstore.New(tx)
	command, err := jobs.ReadTaskWaitRecoveryCommand(ctx, scope.WorkspaceID, source.RunID, source.RootJobID)
	if err != nil {
		return line, demand, err
	}
	if command.TaskID != scope.TaskID || command.ProjectID != scope.ProjectID || command.UnitID != scope.UnitID || command.ExpiryEventID != source.CommandID {
		return line, demand, kernel.ErrConflict
	}
	terms, err := command.Terms()
	if err != nil {
		return line, demand, err
	}
	capability, keyPrefix := "image.generate", "frame"
	if terms.IsProduction() {
		capability, keyPrefix = "video.image_to_video", "video"
	}
	line, err = taskWaitReleasedLine(released, capability)
	if err != nil || line.Key != terms.Demand.LineKey {
		return line, demand, kernel.ErrConflict
	}
	var content creation.StoryboardContent
	var sample *workflow.TaskWaitRecoveryProduction
	if terms.IsProduction() {
		release, err := jobs.ReadTaskWaitRecoveryStoryboard(ctx, command, terms)
		if err != nil {
			return line, demand, err
		}
		if release.Production.IsSample() {
			lineage, err := jobs.ReadTaskWaitRecoveryLineage(ctx, command, terms)
			if err != nil {
				return line, demand, err
			}
			sample = recoveredSampleProduction(lineage)
			if sample == nil {
				return line, demand, creation.ErrUnavailable
			}
			if err := requireCurrentSampleReview(ctx, tx, sample.Sample); err != nil {
				return line, demand, err
			}
		}
		doc, err := m1FrozenDocument(release.Snapshot)
		if err != nil {
			return line, demand, err
		}
		content = doc.Content
	} else {
		lineage, err := jobs.ReadTaskWaitRecoveryLineage(ctx, command, terms)
		if err != nil {
			return line, demand, err
		}
		origin := lineage[len(lineage)-1].Terms.Source
		script, err := waitRecoveryPreviewScript(ctx, creationstore.New(tx, creationstore.References{}), scope, origin)
		if err != nil {
			return line, demand, err
		}
		content = *script.Content
	}
	line, demand, err = meterTaskWaitRecoveryDemand(ctx, tx, graph, source, line, content, keyPrefix)
	if err != nil || sample == nil {
		return line, demand, err
	}
	return line, demand, requireRepriceableSampleJobs(ctx, tx, scope.WorkspaceID, source, demand)
}

func meterTaskWaitRecoveryDemand(ctx context.Context, tx *sql.Tx, graph workflow.DAG, source workflow.TaskWaitRecoverySource, line billing.TaskWaitRemainderLine, content creation.StoryboardContent, keyPrefix string) (billing.TaskWaitRemainderLine, workflow.TaskWaitRecoveryDemand, error) {
	var demand workflow.TaskWaitRecoveryDemand
	states := make(map[string]string, len(source.Nodes))
	for _, node := range source.Nodes {
		states[node.Key] = node.State
	}
	var usage metering.Facts
	for i, shot := range content.Shots {
		key := m1NodeKey(keyPrefix, i)
		if state := states[key]; state == "" || state == "succeeded" {
			continue
		}
		demand.Nodes = append(demand.Nodes, workflow.TaskWaitDemandNode{NodeKey: key, ItemKey: shot.ID})
		usage.Outputs++
		if keyPrefix == "video" {
			seconds, err := m1FrozenTimelineSeconds(content, shot)
			if err != nil {
				return line, demand, err
			}
			usage.DurationMS += int64(seconds) * 1000
		}
	}
	if usage.Outputs == 0 {
		return line, demand, kernel.ErrConflict
	}
	if err := requireUnmeteredTaskWaitNodes(ctx, tx, graph, line.Key, demand.Nodes); err != nil {
		return line, demand, err
	}
	quantity, err := metering.Quantity(line.CapabilityCode, line.Unit, usage)
	if err != nil {
		return line, demand, err
	}
	demand.LineKey, demand.Quantity = line.Key, quantity
	return line, demand, nil
}

func taskWaitReleasedLine(released []billing.TaskWaitRemainderLine, capability string) (billing.TaskWaitRemainderLine, error) {
	var line billing.TaskWaitRemainderLine
	for _, candidate := range released {
		if candidate.CapabilityCode == capability {
			if line.Key != "" {
				return billing.TaskWaitRemainderLine{}, kernel.ErrConflict
			}
			line = candidate
		}
	}
	if line.Key == "" {
		return line, kernel.ErrConflict
	}
	return line, nil
}

// Settlement logical IDs are currently output IDs. Bind their original result
// to the stable graph node so replacing an output cannot reprice the same shot.
func requireUnmeteredTaskWaitNodes(ctx context.Context, tx *sql.Tx, graph workflow.DAG, line string, pending []workflow.TaskWaitDemandNode) error {
	scope := graph.Scope
	history, err := billingstore.New(tx).ReadSettlementHistory(ctx, scope.WorkspaceID, scope.UnitID, line)
	if err != nil {
		return err
	}
	creates := creationstore.New(tx, creationstore.References{})
	jobs := workflowstore.New(tx)
	for _, receipt := range history {
		if receipt.MeteredQuantity == "" || receipt.MeteredQuantity == "0" {
			continue
		}
		fact := receipt.Fact
		output, found, err := creates.FindPublishedStageOutput(ctx, scope.WorkspaceID, fact.ProofID)
		if err != nil {
			return err
		}
		if !found || output.ID != fact.OutputID || output.Digest != fact.OutputDigest || output.TaskID != scope.TaskID || output.RunID != scope.RunID {
			return kernel.ErrConflict
		}
		graphID, node, err := jobs.LocateDAGCheckpoint(ctx, scope.WorkspaceID, output.JobID, fact.ProofID, output.Digest)
		if err != nil {
			return err
		}
		if graphID != graph.ID {
			continue
		}
		for _, candidate := range pending {
			if candidate.NodeKey == node || candidate.ItemKey == output.ItemKey {
				return kernel.ErrConflict
			}
		}
	}
	return nil
}
