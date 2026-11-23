package application

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"time"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

type SampleContinuationInput struct {
	TaskID             string         `json:"taskId"`
	File               WorkReviewFile `json:"file"`
	StoryboardRevision string         `json:"storyboardRevision"`
	ProjectRevision    string         `json:"projectRevision"`
	StoryboardDigest   string         `json:"storyboardDigest"`
	ActionID           string         `json:"-"`
}

type SampleContinuationReceipt struct {
	ID            string    `json:"id"`
	GraphID       string    `json:"graphId"`
	WorkVersionID string    `json:"workVersionId"`
	TaskID        string    `json:"taskId"`
	CreatedAt     time.Time `json:"createdAt"`
}

func (s *Service) ContinueSampleProduction(ctx context.Context, session identity.Session, wid, project, version string, input SampleContinuationInput) (SampleContinuationReceipt, error) {
	var receipt SampleContinuationReceipt
	if s == nil || s.transactions == nil || s.creation == nil || s.billing == nil || s.assets == nil || !s.sampleProductionReady {
		return receipt, creation.ErrUnavailable
	}
	ref := WorkFileResource{ProjectID: project, TaskID: input.TaskID, WorkVersionID: version, FileID: input.File.FileID, FileVersionID: input.File.FileVersionID, SHA256: input.File.SHA256}
	projectRevision, err := strconv.ParseInt(input.ProjectRevision, 10, 64)
	if err != nil || projectRevision < 0 || strconv.FormatInt(projectRevision, 10) != input.ProjectRevision {
		return receipt, kernel.ErrInvalid
	}
	docRevision, err := strconv.ParseInt(input.StoryboardRevision, 10, 64)
	if err != nil || docRevision < 1 || strconv.FormatInt(docRevision, 10) != input.StoryboardRevision || !ref.Valid() ||
		!resourceIDForOutcome(wid, input.ActionID) || !workReviewDigest.MatchString(input.StoryboardDigest) {
		return receipt, kernel.ErrInvalid
	}
	err = s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		document := StoryboardProductionInput{VideoTaskID: input.TaskID, ExpectedRevision: input.StoryboardRevision, ExpectedProjectRevision: input.ProjectRevision}
		doc, policy, err := s.projectDocumentState(ctx, tx, wid, project, document, true, true)
		if err != nil {
			return err
		}
		if doc.Digest != input.StoryboardDigest || policy != catalog.SampleFirstV1 {
			return kernel.ErrConflict
		}
		if _, err := s.confirmationGatesTx(ctx, tx, session, wid, project, creation.StageIntent{}); err != nil {
			return err
		}
		if _, err := s.authorizeWorkFileTx(ctx, tx, wid, ref, WorkReviewPlayback, checkWorkFunding, filevault.FileFact{}); err != nil {
			return err
		}
		source, plan, err := s.sampleContinuationSource(ctx, tx, wid, ref, doc, projectRevision)
		if err != nil {
			return err
		}
		var deadline time.Time
		creates := creationstore.New(tx, creationstore.References{})
		confirmed, err := workflow.InstallSampleContinuationTx(ctx, workflowstore.New(tx), session.UserID, input.ActionID, source, plan, func() error {
			if err := requireNewSampleContinuation(ctx, tx, source); err != nil {
				return err
			}
			deadline, err = creates.CurrentTaskWaitDeadline(ctx, wid, input.TaskID, creation.WaitForSample)
			if err != nil {
				return err
			}
			if deadline.IsZero() {
				return kernel.ErrConflict
			}
			return requireTaskWaitUnexpired(ctx, creates, deadline)
		})
		if err != nil {
			return err
		}
		if _, err := s.projectDocument(ctx, tx, wid, project, document, true); err != nil {
			return err
		}
		if _, err := s.authorizeWorkFileTx(ctx, tx, wid, ref, WorkReviewPlayback, checkWorkFunding, filevault.FileFact{}); err != nil {
			return err
		}
		if _, err := s.confirmationGatesTx(ctx, tx, session, wid, project, creation.StageIntent{}); err != nil {
			return err
		}
		receipt = SampleContinuationReceipt{ID: confirmed.ID, GraphID: confirmed.GraphID, WorkVersionID: version, TaskID: input.TaskID, CreatedAt: confirmed.CreatedAt}
		return requireTaskWaitUnexpired(ctx, creates, deadline)
	})
	if err != nil {
		return SampleContinuationReceipt{}, err
	}
	return receipt, nil
}

func (s *Service) sampleContinuationSource(ctx context.Context, tx *sql.Tx, wid string, ref WorkFileResource, doc creation.StoryboardDocument, projectRevision int64) (workflow.SampleContinuationSource, workflow.DAGPlan, error) {
	var source workflow.SampleContinuationSource
	var empty workflow.DAGPlan
	axes, err := media.RequireWorkFileAxesTx(ctx, mediastore.New(tx), wid, ref, WorkReviewPlayback)
	if err != nil {
		return source, empty, err
	}
	v, out := axes.Version, *axes.Output
	if v.ProductionRange.Purpose != media.SampleProduction || v.NodeKey != workflow.SampleComposeNode {
		return source, empty, kernel.ErrConflict
	}
	inspect, _, _, err := workInspectionSourceTx(ctx, tx, axes, WorkQualityPolicy)
	if err != nil {
		return source, empty, err
	}
	if inspect.DurationMS == 0 {
		return source, empty, kernel.ErrConflict
	}
	jobs := workflowstore.New(tx)
	graph, err := jobs.ReadDAG(ctx, wid, v.GraphID)
	if err != nil {
		return source, empty, err
	}
	release, found, err := jobs.FindStoryboardProduction(ctx, wid, v.TaskID, doc.Revision)
	if err != nil {
		return source, empty, err
	}
	if !found || release.ID != graph.Scope.CommandID || release.JobID != graph.RootJobID || release.Digest != doc.Digest ||
		release.Production != graph.Scope.Production || !release.Production.IsSample() || workProductionRange(release.Production) != v.ProductionRange {
		return source, empty, kernel.ErrConflict
	}
	payments := billingstore.New(tx)
	budget, found, err := payments.ReadMarketingBudget(ctx, wid, v.TaskID, true)
	if err != nil {
		return source, empty, err
	}
	if !found || budget.ProjectID != v.ProjectID || budget.ID != release.BudgetID || budget.BaseUnitID != release.Production.UnitID {
		return source, empty, kernel.ErrConflict
	}
	coverage, err := storyboardCoverage(budget, doc.Content)
	if err != nil {
		return source, empty, err
	}
	if len(coverage.Additional) != 0 {
		return source, empty, kernel.ErrConflict
	}
	nodes, err := jobs.ReadDAGNodes(ctx, graph, graph.CurrentCycle)
	if err != nil {
		return source, empty, err
	}
	proof, err := verifySampleComposition(ctx, tx, v, out, doc, graph, nodes, budget.Lines)
	if err != nil {
		return source, empty, err
	}
	source = workflow.SampleContinuationSource{WorkspaceID: wid, ProjectID: v.ProjectID, TaskID: v.TaskID, ReleaseID: release.ID,
		SampleGraphID: graph.ID, SampleVersionID: v.ID, SampleJobID: out.JobID, SampleResultID: out.ResultID,
		Sample: continuationFile(out.File), ProjectRevision: projectRevision, SampleCycle: graph.CurrentCycle,
		DocumentRevision: doc.Revision, DocumentDigest: doc.Digest, BudgetID: budget.ID, BudgetRevision: budget.Revision,
		SpecDigest: v.SpecDigest, ProfileDigest: inspect.ProfileDigest, Production: release.Production}
	raw, _ := json.Marshal(struct {
		SamplePolicy, InspectionPolicy string
		WindowMS                       int64
	}{catalog.SampleFirstV1, inspect.PolicyRef, release.Production.WindowMS})
	sum := sha256.Sum256(raw)
	source.PolicyDigest = hex.EncodeToString(sum[:])
	source.Narration, source.Reused = proof.narration, proof.shots
	return source, proof.continuation, nil
}

type sampleCompositionProof struct {
	continuation workflow.DAGPlan
	narration    []workflow.ContinuationFile
	shots        []workflow.ContinuationShot
	clips        []media.CompositionShot
}

var errSampleCompositionBindingMissing = errors.New("sample composition binding missing")

// The technical wait and merchant authorization share the same immutable
// composition proof. Merchant review is evaluated separately.
func verifySampleComposition(ctx context.Context, tx *sql.Tx, v media.WorkVersion, out media.WorkOutput, doc creation.StoryboardDocument, graph workflow.DAG, nodes []workflow.DAGNodeFact, lines []billing.QuoteLineSnapshot) (sampleCompositionProof, error) {
	wid := v.WorkspaceID
	binding, found, err := mediastore.New(tx).FindCompositionBinding(ctx, wid, v.ID)
	if err != nil {
		return sampleCompositionProof{}, err
	}
	if !found {
		return sampleCompositionProof{}, errSampleCompositionBindingMissing
	}
	composition, err := verifyCompositionBinding(binding, v)
	if err != nil {
		return sampleCompositionProof{}, err
	}
	plans, err := m1SampleProductionPlans(doc, lines, graph.Scope.Production)
	if err != nil {
		return sampleCompositionProof{}, err
	}
	first, digest, err := workflow.NormalizeDAGPlan(plans.First)
	if err != nil || digest != graph.PlanDigest {
		return sampleCompositionProof{}, kernel.ErrConflict
	}
	parents, err := workVideoParents(first, nodes, v, out)
	if err != nil {
		return sampleCompositionProof{}, err
	}
	manifest := composition.Manifest()
	if len(manifest.Shots) != len(plans.Reuse) {
		return sampleCompositionProof{}, kernel.ErrConflict
	}
	proof := sampleCompositionProof{continuation: plans.Continuation, clips: manifest.Shots}
	var sampleTracks []media.CompositionTrack
	for _, track := range doc.Content.AudioTracks {
		file, err := m1ReadyVersion(ctx, tx, wid, track.FileVersionID)
		if err != nil {
			return sampleCompositionProof{}, err
		}
		if file.Kind != "audio" || track.FileSHA256 != "" && file.SHA256 != track.FileSHA256 {
			return sampleCompositionProof{}, kernel.ErrConflict
		}
		proof.narration = append(proof.narration, continuationFile(file))
		clip, err := m1CompositionTrack(doc.Content, track, file)
		if err != nil {
			return sampleCompositionProof{}, err
		}
		if clip, included := m1SampleTrack(clip, graph.Scope.Production.FirstEndMS); included {
			sampleTracks = append(sampleTracks, clip)
		}
	}
	sampleCaptions := m1SampleCaptions(doc.Content, graph.Scope.Production.FirstEndMS)
	if !slices.Equal(sampleTracks, manifest.Tracks) || !slices.Equal(sampleCaptions, manifest.Captions) {
		return sampleCompositionProof{}, kernel.ErrConflict
	}
	create := creationstore.New(tx, creationstore.References{})
	byKey := make(map[string]workflow.DAGNodeFact, len(parents))
	for _, parent := range parents {
		byKey[parent.Key] = parent
	}
	for i, key := range plans.Reuse {
		parent, found := byKey[key]
		if !found || parent.Checkpoint == nil {
			return sampleCompositionProof{}, kernel.ErrConflict
		}
		stage, found, err := create.FindPublishedStageOutput(ctx, wid, parent.ResultID)
		if err != nil {
			return sampleCompositionProof{}, err
		}
		if !found || stage.Kind != "video" || stage.JobID != parent.JobID || stage.TaskID != v.TaskID ||
			stage.RunID != v.RunID || stage.ProjectID != v.ProjectID || stage.RequestID != v.RequestID || stage.ItemKey != doc.Content.Shots[i].ID || stage.Digest != parent.Checkpoint.OutputDigest {
			return sampleCompositionProof{}, kernel.ErrConflict
		}
		file, err := filevaultstore.NewVersionIdentityQueries(tx).ReadyFileVersion(ctx, wid, stage.FileID, stage.FileVersionID)
		if err != nil {
			return sampleCompositionProof{}, err
		}
		shot, err := m1CompositionShot(doc.Content, doc.Content.Shots[i], file)
		if err != nil || file.Kind != "video" || file.ByteSize != stage.ByteSize || file.SHA256 != stage.Digest || manifest.Shots[i] != shot {
			return sampleCompositionProof{}, kernel.ErrConflict
		}
		proof.shots = append(proof.shots, workflow.ContinuationShot{NodeKey: key, JobID: parent.JobID, ResultID: parent.ResultID,
			OutputID: stage.ID, OutputDigest: stage.Digest, File: continuationFile(file)})
	}
	return proof, nil
}

func readSampleContinuationProof(ctx context.Context, tx *sql.Tx, c workflow.SampleContinuation, doc creation.StoryboardDocument, budget billing.MarketingBudget) (sampleCompositionProof, error) {
	return readSamplePrefixProof(ctx, tx, c.Source, c.PlanDigest, doc, budget)
}

func readSamplePrefixProof(ctx context.Context, tx *sql.Tx, source workflow.SampleContinuationSource, planDigest string, doc creation.StoryboardDocument, budget billing.MarketingBudget) (sampleCompositionProof, error) {
	wid := source.WorkspaceID
	if source.DocumentRevision != doc.Revision || source.DocumentDigest != doc.Digest || source.BudgetID != budget.ID || source.Production.UnitID != budget.BaseUnitID {
		return sampleCompositionProof{}, kernel.ErrConflict
	}
	jobs := workflowstore.New(tx)
	graph, err := jobs.ReadDAG(ctx, wid, source.SampleGraphID)
	if err != nil {
		return sampleCompositionProof{}, err
	}
	if graph.Scope.CommandKind != "storyboard_production" || graph.Scope.CommandID != source.ReleaseID || graph.Scope.TaskID != source.TaskID || graph.Scope.ProjectID != source.ProjectID ||
		graph.CurrentCycle != source.SampleCycle || graph.Scope.Production != source.Production {
		return sampleCompositionProof{}, kernel.ErrConflict
	}
	view, err := media.ReadWorkVersionTx(ctx, mediastore.New(tx), wid, source.SampleVersionID)
	if err != nil {
		return sampleCompositionProof{}, err
	}
	v, o := view.Version, view.Output
	if o == nil || o.ResultID != source.SampleResultID || o.JobID != source.SampleJobID || continuationFile(o.File) != source.Sample ||
		v.GraphID != graph.ID || v.RunID != graph.Scope.RunID || v.TaskID != source.TaskID || v.ProjectID != source.ProjectID ||
		v.NodeKey != workflow.SampleComposeNode || v.SpecDigest != source.SpecDigest || v.ProductionRange != workProductionRange(source.Production) {
		return sampleCompositionProof{}, kernel.ErrConflict
	}
	nodes, err := jobs.ReadDAGNodes(ctx, graph, source.SampleCycle)
	if err != nil {
		return sampleCompositionProof{}, err
	}
	proof, err := verifySampleComposition(ctx, tx, v, *o, doc, graph, nodes, budget.Lines)
	if err != nil {
		return sampleCompositionProof{}, err
	}
	if _, digest, err := workflow.NormalizeDAGPlan(proof.continuation); err != nil || digest != planDigest ||
		!reflect.DeepEqual(proof.shots, source.Reused) || !reflect.DeepEqual(proof.narration, source.Narration) {
		return sampleCompositionProof{}, kernel.ErrConflict
	}
	return proof, nil
}

func continuedFilmPrefixFunding(ctx context.Context, tx *sql.Tx, creates *creationstore.Store, graph workflow.DAG, budget billing.MarketingBudget, version media.WorkVersion, suffixCount int) ([]creationstore.PublishedStageOutput, error) {
	wid := version.WorkspaceID
	command, err := workflowstore.New(tx).ReadExecutionCommand(ctx, workflow.LeasedJob{WorkspaceID: wid, RunID: version.RunID, VideoTaskID: version.TaskID,
		RequestID: version.RequestID, JobID: graph.RootJobID, Kind: workflow.SampleContinuationCommand})
	if err != nil {
		return nil, err
	}
	if command.SampleContinuation == nil || command.GraphID != graph.ID || version.ProductionRange != continuedFilmRange(command.Production) {
		return nil, kernel.ErrConflict
	}
	doc, err := m1FrozenDocument(command.Storyboard)
	if err != nil {
		return nil, err
	}
	proof, err := readSampleContinuationProof(ctx, tx, *command.SampleContinuation, doc, budget)
	if err != nil {
		return nil, err
	}
	return samplePrefixOutputs(ctx, tx, creates, version, proof, suffixCount)
}

func samplePrefixOutputs(ctx context.Context, tx *sql.Tx, creates *creationstore.Store, version media.WorkVersion, proof sampleCompositionProof, suffixCount int) ([]creationstore.PublishedStageOutput, error) {
	wid := version.WorkspaceID
	binding, found, err := mediastore.New(tx).FindCompositionBinding(ctx, wid, version.ID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, kernel.ErrConflict
	}
	composition, err := verifyCompositionBinding(binding, version)
	if err != nil {
		return nil, err
	}
	clips := composition.Manifest().Shots
	if len(clips) != len(proof.clips)+suffixCount || !slices.Equal(clips[:len(proof.clips)], proof.clips) {
		return nil, kernel.ErrConflict
	}
	stages := make([]creationstore.PublishedStageOutput, 0, len(proof.shots)+suffixCount)
	for _, shot := range proof.shots {
		output, found, err := creates.FindPublishedStageOutput(ctx, wid, shot.ResultID)
		if err != nil {
			return nil, err
		}
		if !found || output.ID != shot.OutputID || output.Digest != shot.OutputDigest {
			return nil, kernel.ErrConflict
		}
		stages = append(stages, creationstore.PublishedStageOutput{Output: output, ResultID: shot.ResultID})
	}
	return stages, nil
}

func requireNewSampleContinuation(ctx context.Context, tx *sql.Tx, source workflow.SampleContinuationSource) error {
	// The sample's delivery check already holds the wallet lock in this transaction.
	wid := source.WorkspaceID
	task, err := creationstore.New(tx, creationstore.References{}).LockTaskOutcome(ctx, wid, source.TaskID)
	if err != nil {
		return err
	}
	graph, err := workflowstore.New(tx).ReadDAG(ctx, wid, source.SampleGraphID)
	if err != nil {
		return err
	}
	if task.Status != "running" || task.ScopeID != graph.RootJobID || task.Cycle != source.SampleCycle {
		return kernel.ErrConflict
	}
	return requireSampleContinuationVideoFunding(ctx, billingstore.New(tx), source)
}

func requireSampleContinuationVideoFunding(ctx context.Context, payments *billingstore.Store, source workflow.SampleContinuationSource) error {
	wid, unit := source.WorkspaceID, source.Production.UnitID
	if err := payments.RequireGenerationAuthority(ctx, wid, unit); err != nil {
		return err
	}
	budget, found, err := payments.ReadMarketingBudget(ctx, wid, source.TaskID, false)
	if err != nil {
		return err
	}
	if !found || budget.ID != source.BudgetID || budget.Revision != source.BudgetRevision || budget.BaseUnitID != unit {
		return kernel.ErrConflict
	}
	video, err := m1StageLine(budget.Lines, "video.image_to_video")
	if err != nil {
		return err
	}
	closed, err := payments.GenerationLineClosed(ctx, wid, unit, video.Key)
	if err != nil {
		return err
	}
	if closed {
		return kernel.ErrConflict
	}
	return nil
}

func continuationFile(file filevault.ReadyFileVersion) workflow.ContinuationFile {
	return workflow.ContinuationFile{FileID: file.FileID, VersionID: file.VersionID, SHA256: file.SHA256}
}

func sampleWorkRef(source workflow.SampleContinuationSource) WorkFileResource {
	return WorkFileResource{ProjectID: source.ProjectID, TaskID: source.TaskID, WorkVersionID: source.SampleVersionID,
		FileID: source.Sample.FileID, FileVersionID: source.Sample.VersionID, SHA256: source.Sample.SHA256}
}

func requireCurrentSampleReview(ctx context.Context, tx *sql.Tx, source *workflow.SampleContinuationSource) error {
	if source == nil {
		return nil
	}
	axes, err := media.RequireWorkFileAxesTx(ctx, mediastore.New(tx), source.WorkspaceID, sampleWorkRef(*source), WorkReviewPlayback)
	if err != nil {
		return m1Suspension(err)
	}
	if axes.Output == nil || axes.Output.ResultID != source.SampleResultID || axes.Output.JobID != source.SampleJobID {
		return kernel.ErrConflict
	}
	return nil
}
