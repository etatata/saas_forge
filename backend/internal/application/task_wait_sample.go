package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"strconv"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func (s *Service) taskWaitSamplePlanTx(ctx context.Context, tx *sql.Tx, expired creation.TaskWaitExpiry, facts workflow.ExecutionOutcome, source workflow.TaskWaitRecoverySource) (billing.TaskWaitRemainderLine, workflow.TaskWaitRecoveryDemand, *workflow.TaskWaitRecoveryProduction, error) {
	var line billing.TaskWaitRemainderLine
	var demand workflow.TaskWaitRecoveryDemand
	if !s.sampleProductionReady {
		return line, demand, nil, creation.ErrUnavailable
	}
	graph := *facts.Graph
	continuation := facts.SampleContinuation
	if continuation != nil {
		var err error
		graph, err = workflowstore.New(tx).ReadDAG(ctx, expired.WorkspaceID, continuation.Source.SampleGraphID)
		if err != nil {
			return line, demand, nil, err
		}
	}
	scope := graph.Scope
	if scope.CommandKind != "storyboard_production" || !scope.Production.IsSample() || graph.RootJobID != expired.ScopeID || facts.TaskCycle() != expired.Cycle {
		return line, demand, nil, kernel.ErrConflict
	}
	released, err := readTaskWaitRemaindersTx(ctx, tx, scope.WorkspaceID, expired.EventID)
	if err != nil {
		return line, demand, nil, err
	}
	line, err = taskWaitReleasedLine(released, "video.image_to_video")
	if err != nil {
		return line, demand, nil, err
	}
	doc, err := s.projectDocument(ctx, tx, scope.WorkspaceID, scope.ProjectID, StoryboardProductionInput{
		VideoTaskID: scope.TaskID, ExpectedRevision: scope.CommandRevision, ExpectedProjectRevision: strconv.FormatInt(scope.ProjectRevision, 10),
	}, true)
	if err != nil {
		return line, demand, nil, err
	}
	works := mediastore.New(tx)
	version, found, err := works.FindVersionByOrigin(ctx, scope.WorkspaceID, graph.ID, workflow.SampleComposeNode)
	if err != nil {
		return line, demand, nil, err
	}
	if !found {
		return line, demand, nil, kernel.ErrConflict
	}
	view, err := media.ReadWorkVersionTx(ctx, works, scope.WorkspaceID, version.ID)
	if err != nil {
		return line, demand, nil, err
	}
	if view.Output == nil {
		return line, demand, nil, kernel.ErrConflict
	}
	file := view.Output.File
	ref := WorkFileResource{ProjectID: scope.ProjectID, TaskID: scope.TaskID, WorkVersionID: version.ID, FileID: file.FileID, FileVersionID: file.VersionID, SHA256: file.SHA256}
	if _, err := s.authorizeWorkFileTx(ctx, tx, scope.WorkspaceID, ref, WorkReviewPlayback, checkWorkFunding, filevault.FileFact{}); err != nil {
		return line, demand, nil, err
	}
	sample, plan, err := s.sampleContinuationSource(ctx, tx, scope.WorkspaceID, ref, doc, scope.ProjectRevision)
	if err != nil {
		return line, demand, nil, err
	}
	if continuation == nil {
		demand, err = taskWaitProductionDemand(line, doc.Content, sample.Production.FirstShotCount)
		if err == nil {
			err = requireUnmeteredTaskWaitNodes(ctx, tx, graph, line.Key, demand.Nodes)
		}
	} else {
		if !reflect.DeepEqual(continuation.Source, sample) || continuation.PlanDigest != source.PlanDigest {
			return line, demand, nil, kernel.ErrConflict
		}
		line, demand, err = meterTaskWaitRecoveryDemand(ctx, tx, *facts.Graph, source, line, doc.Content, "video")
		if err == nil {
			err = requireRepriceableSampleJobs(ctx, tx, scope.WorkspaceID, source, demand)
		}
	}
	if err != nil {
		return line, demand, nil, err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return line, demand, nil, err
	}
	return line, demand, &workflow.TaskWaitRecoveryProduction{Revision: doc.Revision, Digest: doc.Digest, Snapshot: raw, Plan: plan, Production: &sample.Production, Sample: &sample}, nil
}
