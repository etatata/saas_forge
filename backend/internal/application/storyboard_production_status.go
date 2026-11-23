package application

import (
	"context"
	"database/sql"
	"strconv"

	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// StoryboardProductionStatus discloses scoped technical facts. It provides
// neither a media reader nor a decision about review, acceptance, or delivery.
type StoryboardProductionStatus struct {
	ReleaseID     string                  `json:"releaseId"`
	VideoTaskID   string                  `json:"videoTaskId"`
	Revision      string                  `json:"revision"`
	Cycle         string                  `json:"cycle"`
	DurationMS    string                  `json:"durationMs"`
	Status        string                  `json:"status"`
	Composition   string                  `json:"composition"`
	WorkVersionID string                  `json:"workVersionId,omitempty"`
	CaptionCount  *int                    `json:"captionCount,omitempty"`
	Shots         []StoryboardShotStatus  `json:"shots"`
	AudioTracks   []StoryboardTrackStatus `json:"audioTracks"`
}

type StoryboardShotStatus struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	StartMS       string `json:"startMs"`
	EndMS         string `json:"endMs"`
	State         string `json:"state"`
	NativeSeconds int    `json:"nativeSeconds,omitempty"`
	FileVersionID string `json:"fileVersionId,omitempty"`
}

type StoryboardTrackStatus struct {
	ID            string `json:"id"`
	FileVersionID string `json:"fileVersionId"`
	Role          string `json:"role,omitempty"`
	StartMS       string `json:"startMs"`
	EndMS         string `json:"endMs"`
	OffsetMS      string `json:"offsetMs"`
	GainMilli     *int   `json:"gainMilli,omitempty"`
	State         string `json:"state"`
}

func (s *Service) ReadStoryboardProductionStatus(ctx context.Context, session identity.Session, wid, project, taskID, revision string) (StoryboardProductionStatus, error) {
	var status StoryboardProductionStatus
	n, err := strconv.ParseInt(revision, 10, 64)
	if !resourceIDForOutcome(wid, project, taskID) || err != nil || n < 1 || strconv.FormatInt(n, 10) != revision {
		return status, identity.ErrInvalid
	}
	err = s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		creates := creationstore.New(tx, s.admissionReferences.Bind(tx))
		if _, _, err := s.creation.LoadProject(ctx, creates, wid, project, true); err != nil {
			return err
		}
		task, found, err := creates.ReadTask(ctx, wid, taskID)
		if err != nil {
			return err
		}
		if !found || task.ProjectRef != project || task.WorkflowType != "marketing_video" {
			return identity.ErrNotFound
		}
		jobs := workflowstore.New(tx)
		release, found, err := jobs.FindStoryboardProduction(ctx, wid, taskID, revision)
		if err != nil {
			return err
		}
		if !found || release.ProjectID != project {
			return identity.ErrNotFound
		}
		doc, err := m1FrozenDocument(release.Snapshot)
		if err != nil || doc.ProjectID != project || doc.WorkspaceID != wid || doc.Revision != release.Revision || doc.Digest != release.Digest {
			return kernel.ErrConflict
		}
		request, err := s.requestPolicySourceTx(ctx, tx, creation.RequestExecutionIdentity{WorkspaceID: wid, ProjectID: project, TaskID: taskID, RequestID: task.RequestID, WorkflowType: task.WorkflowType}, true)
		if err != nil {
			return err
		}
		if err = requireFrozenStoryboardLicenses(ctx, tx, s.creation, wid, request, doc, s.now().UTC()); err != nil {
			return err
		}
		if err = creates.CheckDocumentReferenceFacts(ctx, wid, doc.Content); err != nil {
			return err
		}
		root, lineage, err := currentRecoveredSampleScope(ctx, creates, jobs, release)
		if err != nil {
			return err
		}
		facts, err := jobs.LockExecutionOutcome(ctx, wid, root)
		if err != nil {
			return err
		}
		if facts.Run.VideoTaskID != taskID || facts.Run.RequestID != task.RequestID || facts.Run.ProjectID != project ||
			(root == release.JobID && (facts.CommandID != release.ID || facts.CommandKind != "storyboard_production" || facts.Run.ID != release.RunID)) ||
			(root != release.JobID && (facts.CommandKind != workflow.TaskWaitRecoveryKind || facts.CommandID != lineage[0].Command.ExpiryEventID)) {
			return kernel.ErrConflict
		}
		status, err = productionStatus(ctx, tx, creates, release, doc, facts, lineage)
		return err
	})
	if err != nil {
		return StoryboardProductionStatus{}, err
	}
	return status, nil
}

func currentRecoveredSampleScope(ctx context.Context, creates *creationstore.Store, jobs *workflowstore.Store, release workflow.StoryboardProduction) (string, []workflow.TaskWaitRecoveryLink, error) {
	if !release.Production.IsSample() {
		return release.JobID, nil, nil
	}
	current, err := creates.ReadTaskOutcome(ctx, release.WorkspaceID, release.VideoTaskID)
	if err != nil || current.ScopeID == release.JobID || current.ScopeID == "" {
		return release.JobID, nil, err
	}
	scope, found, err := creates.FindExecutionScope(ctx, release.WorkspaceID, current.ScopeID)
	if err != nil || !found || scope.Phase != "production" || scope.CommandKind != workflow.TaskWaitRecoveryKind {
		return release.JobID, nil, err
	}
	command, err := jobs.ReadTaskWaitRecoveryCommand(ctx, release.WorkspaceID, scope.RunID, scope.RootJobID)
	if err != nil {
		return "", nil, err
	}
	terms, err := command.Terms()
	if err != nil {
		return "", nil, err
	}
	lineage, err := jobs.ReadTaskWaitRecoveryLineage(ctx, command, terms)
	if err != nil {
		return "", nil, err
	}
	sample := recoveredSampleProduction(lineage)
	if sample == nil || sample.Sample.ReleaseID != release.ID {
		return release.JobID, nil, nil
	}
	return scope.RootJobID, lineage, nil
}

func productionStatus(ctx context.Context, tx *sql.Tx, creates *creationstore.Store, release workflow.StoryboardProduction, doc creation.StoryboardDocument, facts workflow.ExecutionOutcome, lineage []workflow.TaskWaitRecoveryLink) (StoryboardProductionStatus, error) {
	rootState := facts.RootStatus
	if rootState == "succeeded" && facts.Graph == nil {
		return StoryboardProductionStatus{}, kernel.ErrConflict
	}
	out := StoryboardProductionStatus{ReleaseID: release.ID, VideoTaskID: release.VideoTaskID, Revision: release.Revision, Cycle: "0", DurationMS: doc.Content.DurationMs, Status: rootState, Composition: rootState, Shots: []StoryboardShotStatus{}, AudioTracks: []StoryboardTrackStatus{}}
	if doc.Content.CaptionCues != nil {
		count := len(*doc.Content.CaptionCues)
		out.CaptionCount = &count
	}
	nodes := make(map[string]workflow.DAGNodeFact, len(facts.Nodes))
	prefix := make(map[string]string)
	awaitingContinuation := release.Production.IsSample() && facts.SampleContinuation == nil && len(lineage) == 0
	commandID := facts.CommandID
	if c, recovered := facts.SampleContinuation, recoveredSampleProduction(lineage); c != nil || recovered != nil {
		budget, found, err := billingstore.New(tx).ReadMarketingBudget(ctx, release.WorkspaceID, release.VideoTaskID, false)
		if err != nil {
			return out, err
		}
		if !found {
			return out, kernel.ErrConflict
		}
		var proof sampleCompositionProof
		if c != nil {
			if c.Source.ReleaseID != release.ID || facts.Graph == nil || c.GraphID != facts.Graph.ID || facts.Graph.Scope.ContinuationID != c.ID {
				return out, kernel.ErrConflict
			}
			commandID = c.ID
			proof, err = readSampleContinuationProof(ctx, tx, *c, doc, budget)
		} else {
			proof, err = readWaitRecoverySampleProof(ctx, tx, recovered, doc, budget)
		}
		if err != nil {
			return out, err
		}
		for _, shot := range proof.shots {
			prefix[shot.NodeKey] = shot.File.VersionID
		}
	}
	if err := addPreviouslyRecoveredShots(ctx, tx, creates, release, doc.Content, lineage, prefix); err != nil {
		return out, err
	}
	activeRelease := release
	activeRelease.RunID = facts.Run.ID
	if graph := facts.Graph; graph != nil {
		if graph.Scope.CommandID != commandID || graph.Scope.CommandDigest != doc.Digest || graph.Scope.TaskID != release.VideoTaskID || graph.Scope.ProjectID != release.ProjectID {
			return out, kernel.ErrConflict
		}
		out.Cycle = strconv.FormatInt(facts.TaskCycle(), 10)
		out.Status = facts.Evaluation.Status
		composeKey := "compose"
		if awaitingContinuation {
			composeKey = workflow.SampleComposeNode
		}
		out.Composition = facts.Evaluation.States[composeKey]
		if out.Composition == "" {
			return out, kernel.ErrConflict
		}
		for _, node := range facts.Nodes {
			nodes[node.Key] = node
		}
		if out.Composition == "succeeded" && awaitingContinuation {
			out.Status, out.Composition = "running", "queued"
		} else if out.Composition == "succeeded" {
			final, found, err := creates.FindFinalTaskOutput(ctx, release.WorkspaceID, facts.Run.JobID, facts.TaskCycle())
			if err != nil {
				return out, err
			}
			out.Composition = "awaiting_evidence"
			if found {
				scope := creation.ExecutionScope{WorkspaceID: release.WorkspaceID, TaskID: release.VideoTaskID, RunID: facts.Run.ID}
				tech, err := taskFinalTechnicalState(ctx, tx, scope, facts, final)
				if err != nil {
					return out, err
				}
				if tech == "succeeded" {
					out.Composition, out.WorkVersionID = tech, final.WorkVersionID
				} else if tech == "failed" {
					out.Composition = tech
				}
			}
			out.Status = out.Composition
		}
	}
	for i, shot := range doc.Content.Shots {
		item := StoryboardShotStatus{ID: shot.ID, Title: shot.Title, StartMS: shot.StartMs, EndMS: shot.EndMs, State: rootState}
		if plan := doc.Content.NativeVideoPlan; plan != nil {
			item.NativeSeconds = plan.Shots[i].NativeSeconds
		}
		key := m1NodeKey("video", i)
		switch {
		case prefix[key] != "":
			item.State, item.FileVersionID = "succeeded", prefix[key]
		case facts.Graph != nil:
			if awaitingContinuation && i >= release.Production.FirstShotCount {
				item.State = "queued"
			} else {
				node, found := nodes[key]
				if !found {
					return out, kernel.ErrConflict
				}
				item.State = facts.Evaluation.States[key]
				if item.State == "succeeded" {
					version, err := publishedShotVersion(ctx, tx, creates, activeRelease, shot.ID, node)
					if err != nil {
						return out, err
					}
					item.FileVersionID = version
				}
			}
		}
		out.Shots = append(out.Shots, item)
	}
	trackState := "source_ready"
	if out.Composition == "succeeded" {
		trackState = "included"
	}
	for _, track := range doc.Content.AudioTracks {
		out.AudioTracks = append(out.AudioTracks, StoryboardTrackStatus{ID: track.ID, FileVersionID: track.FileVersionID, Role: track.Role, StartMS: track.StartMs, EndMS: track.EndMs, OffsetMS: track.OffsetMs, GainMilli: track.GainMilli, State: trackState})
	}
	return out, nil
}

func addPreviouslyRecoveredShots(ctx context.Context, tx *sql.Tx, creates *creationstore.Store, release workflow.StoryboardProduction, content creation.StoryboardContent, lineage []workflow.TaskWaitRecoveryLink, completed map[string]string) error {
	if len(lineage) == 0 {
		return nil
	}
	shots := make(map[string]string, len(content.Shots))
	for i, shot := range content.Shots {
		shots[m1NodeKey("video", i)] = shot.ID
	}
	for _, link := range lineage {
		release.RunID = link.Terms.Source.RunID
		for _, node := range link.Terms.Source.Nodes {
			shot := shots[node.Key]
			if shot == "" || node.State != "succeeded" || completed[node.Key] != "" {
				continue
			}
			file, err := publishedShotVersion(ctx, tx, creates, release, shot, workflow.DAGNodeFact{JobID: node.JobID, ResultID: node.ResultID, Checkpoint: node.Checkpoint})
			if err != nil {
				return err
			}
			completed[node.Key] = file
		}
	}
	return nil
}

func publishedShotVersion(ctx context.Context, tx *sql.Tx, creates *creationstore.Store, release workflow.StoryboardProduction, shotID string, node workflow.DAGNodeFact) (string, error) {
	output, found, err := creates.FindStageOutput(ctx, release.WorkspaceID, node.JobID)
	if err != nil {
		return "", err
	}
	if !found || output.Kind != "video" || output.ItemKey != shotID || output.TaskID != release.VideoTaskID || output.RunID != release.RunID || output.ProjectID != release.ProjectID || node.Checkpoint == nil || node.Checkpoint.OutputDigest != output.Digest {
		return "", kernel.ErrConflict
	}
	result, found, err := creates.FindStagePublication(ctx, release.WorkspaceID, node.JobID)
	if err != nil {
		return "", err
	}
	if !found || result != node.ResultID || result != node.Checkpoint.ResultID {
		return "", kernel.ErrConflict
	}
	file, err := filevaultstore.NewVersionIdentityQueries(tx).ReadyFileVersion(ctx, release.WorkspaceID, output.FileID, output.FileVersionID)
	if err != nil {
		return "", err
	}
	if file.Kind != "video" || file.SHA256 != output.Digest || file.ByteSize != output.ByteSize {
		return "", kernel.ErrConflict
	}
	return file.VersionID, nil
}
