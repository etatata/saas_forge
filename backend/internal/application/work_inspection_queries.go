package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"time"

	"dianying.local/backend/internal/catalog"
	creationstore "dianying.local/backend/internal/creation/store"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

type WorkInspectionChecks struct {
	Product     string `json:"product"`
	Captions    string `json:"captions"`
	Sync        string `json:"sync"`
	Composition string `json:"composition"`
	Sound       string `json:"sound"`
	Style       string `json:"style"`
}

type WorkInspectionReport struct {
	ID         string               `json:"id"`
	Digest     string               `json:"digest"`
	StartMS    int64                `json:"startMs"`
	EndMS      int64                `json:"endMs"`
	Checks     WorkInspectionChecks `json:"checks"`
	RecordedAt time.Time            `json:"recordedAt"`
}

type WorkInspectionView struct {
	WorkVersionID       string                  `json:"workVersionId"`
	TaskID              string                  `json:"taskId"`
	File                *WorkReviewFile         `json:"file,omitempty"`
	OutputResultID      string                  `json:"outputResultId,omitempty"`
	SpecDigest          string                  `json:"specDigest"`
	ProfileDigest       string                  `json:"profileDigest,omitempty"`
	PolicyRef           string                  `json:"policyRef,omitempty"`
	DurationMS          int64                   `json:"durationMs,omitempty"`
	TargetMS            int64                   `json:"targetMs,omitempty"`
	Status              string                  `json:"status"`
	Window              *media.InspectionWindow `json:"window,omitempty"`
	PlaybackRequestable bool                    `json:"playbackRequestable"`
	Evidence            []WorkInspectionReport  `json:"evidence"`
	QualityEvidence     *WorkInspectionReport   `json:"qualityEvidence,omitempty"`
}

func (s *Service) ReadWorkInspections(ctx context.Context, session identity.Session, wid, project, version string) (WorkInspectionView, error) {
	if s == nil || s.transactions == nil || s.creation == nil {
		return WorkInspectionView{}, media.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, project, version) {
		return WorkInspectionView{}, kernel.ErrInvalid
	}
	var result WorkInspectionView
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		if _, _, err := s.creation.LoadProject(ctx, creationstore.New(tx, s.admissionReferences.Bind(tx)), wid, project, false); err != nil {
			return err
		}
		axes, err := media.ReadVersionAxesTx(ctx, mediastore.New(tx), wid, version)
		if err != nil {
			return err
		}
		if axes.Version.ProjectID != project {
			return kernel.ErrNotFound
		}
		result, err = readWorkInspectionsTx(ctx, tx, axes, WorkQualityPolicy)
		if err != nil {
			return err
		}
		return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
	})
	if err != nil {
		return WorkInspectionView{}, err
	}
	return result, nil
}

func (a *WorkAssessments) ReadAdminInspections(ctx context.Context, session identity.Session, wid, version string) (WorkInspectionView, error) {
	if !resourceIDForOutcome(wid, version) {
		return WorkInspectionView{}, kernel.ErrInvalid
	}
	var result WorkInspectionView
	_, err := a.readAdminAxes(ctx, session, wid, version, func(tx *sql.Tx, axes media.VersionAxes) error {
		var err error
		result, err = readWorkInspectionsTx(ctx, tx, axes, a.config.QualityPolicyRef)
		result.PlaybackRequestable = false
		return err
	})
	if err != nil {
		return WorkInspectionView{}, err
	}
	return result, nil
}

func readWorkInspectionsTx(ctx context.Context, tx *sql.Tx, axes media.VersionAxes, policy string) (WorkInspectionView, error) {
	version := axes.Version
	view := WorkInspectionView{
		WorkVersionID: version.ID, TaskID: version.TaskID, SpecDigest: version.SpecDigest,
		Status: "pending_output", Evidence: []WorkInspectionReport{},
	}
	if axes.Output == nil || axes.Technical.State != "succeeded" {
		return view, nil
	}
	o := axes.Output
	view.File = &WorkReviewFile{FileID: o.File.FileID, FileVersionID: o.File.VersionID, SHA256: o.File.SHA256}
	view.OutputResultID = o.ResultID
	source, window, target, err := workInspectionSourceTx(ctx, tx, axes, policy)
	if err != nil {
		return WorkInspectionView{}, err
	}
	if source.DurationMS == 0 {
		view.Status = "source_unavailable"
		return view, nil
	}
	view.DurationMS, view.TargetMS, view.PolicyRef = source.DurationMS, target, source.PolicyRef
	view.Status = "no_complete_shot"
	if window.EndMS > window.StartMS {
		view.Status, view.Window = "ready", &window
		view.PlaybackRequestable = media.EvaluateVersionAxes(axes).Review
	}
	if source.ProfileDigest == "" {
		return view, nil
	}
	view.ProfileDigest = source.ProfileDigest
	store := mediastore.New(tx)
	reports, err := store.RecentWorkInspections(ctx, version.WorkspaceID, source)
	if err != nil {
		return WorkInspectionView{}, err
	}
	for _, report := range reports {
		view.Evidence = append(view.Evidence, workInspectionReport(report))
	}
	if axes.Quality.EventID != "" {
		linked, err := store.WorkInspectionForAssessment(ctx, version.WorkspaceID, axes.Quality.EventID)
		if err != nil {
			return WorkInspectionView{}, err
		}
		if linked != "" {
			report, found, err := store.FindWorkInspection(ctx, version.WorkspaceID, linked)
			if err != nil {
				return WorkInspectionView{}, err
			}
			if !found || report.Source != source {
				return WorkInspectionView{}, kernel.ErrConflict
			}
			quality := workInspectionReport(report)
			view.QualityEvidence = &quality
		}
	}
	return view, nil
}

func workInspectionReport(report media.InspectionEvidence) WorkInspectionReport {
	return WorkInspectionReport{ID: report.ID, Digest: report.Digest, StartMS: report.StartMS, EndMS: report.EndMS,
		Checks: WorkInspectionChecks(report.Checks), RecordedAt: report.RecordedAt}
}

func verifyCompositionBinding(binding media.CompositionBinding, version media.WorkVersion) (media.CompositionPlan, error) {
	var manifest media.CompositionManifest
	if json.Unmarshal(binding.Manifest, &manifest) != nil {
		return media.CompositionPlan{}, kernel.ErrConflict
	}
	plan, err := compileM1Composition(manifest)
	if err != nil || !media.CompositionBindingMatches(binding, version, plan) {
		return media.CompositionPlan{}, kernel.ErrConflict
	}
	return plan, nil
}

func workInspectionSourceTx(ctx context.Context, tx *sql.Tx, axes media.VersionAxes, policy string) (media.InspectionSource, media.InspectionWindow, int64, error) {
	var source media.InspectionSource
	var window media.InspectionWindow
	v, o := axes.Version, axes.Output
	if o == nil || axes.Technical.State != "succeeded" || policy == "" {
		return source, window, 0, nil
	}
	store := mediastore.New(tx)
	binding, found, err := store.FindCompositionBinding(ctx, v.WorkspaceID, v.ID)
	if err != nil || !found {
		return source, window, 0, err
	}
	technical, found, err := store.FindTechnicalAssessment(ctx, v.WorkspaceID, o.ResultID)
	if err != nil {
		return source, window, 0, err
	}
	if !found || technical.Input.State != "succeeded" || technical.Input.WorkVersionID != v.ID || technical.Input.FileID != o.File.FileID ||
		technical.Input.FileVersionID != o.File.VersionID || technical.Input.FileSHA256 != o.File.SHA256 || technical.Evidence.SpecDigest != v.SpecDigest {
		return source, window, 0, kernel.ErrConflict
	}
	plan, err := verifyCompositionBinding(binding, v)
	if err != nil {
		return source, window, 0, err
	}
	manifest := plan.Manifest()
	jobs := workflowstore.New(tx)
	graph, err := jobs.ReadDAG(ctx, v.WorkspaceID, v.GraphID)
	if err != nil {
		return source, window, 0, err
	}
	if graph.Scope.ProjectID != v.ProjectID || graph.Scope.TaskID != v.TaskID || graph.Scope.RequestID != v.RequestID || graph.Scope.RunID != v.RunID {
		return source, window, 0, kernel.ErrConflict
	}
	command, err := jobs.ReadExecutionCommand(ctx, workflow.LeasedJob{WorkspaceID: v.WorkspaceID, RunID: v.RunID, RequestID: v.RequestID, VideoTaskID: v.TaskID, JobID: graph.RootJobID, Kind: graph.Scope.CommandKind, WorkflowType: "marketing_video"})
	if err != nil || len(command.Storyboard) == 0 {
		return source, window, 0, err
	}
	doc, err := m1FrozenDocument(command.Storyboard)
	if err != nil || doc.WorkspaceID != v.WorkspaceID || doc.ProjectID != v.ProjectID || command.ProjectID != v.ProjectID ||
		((graph.Scope.CommandKind == "storyboard_production" || graph.Scope.CommandKind == workflow.TaskWaitRecoveryKind || graph.Scope.CommandKind == workflow.SampleContinuationCommand) && doc.Digest != graph.Scope.CommandDigest) {
		return source, window, 0, kernel.ErrConflict
	}
	target := catalog.SampleFirstV1WindowMS
	shots := len(doc.Content.Shots)
	if graph.Scope.Production != (workflow.ProductionScope{}) {
		production := command.Production
		if graph.Scope.CommandKind == workflow.TaskWaitRecoveryKind && production != (workflow.ProductionScope{}) {
			production.UnitID = graph.Scope.UnitID
		}
		expected := workProductionRange(graph.Scope.Production)
		if command.SampleContinuation != nil || command.WaitRecovery != nil && production.IsSample() {
			expected = continuedFilmRange(graph.Scope.Production)
		}
		if production != graph.Scope.Production || v.ProductionRange != expected {
			return source, window, 0, kernel.ErrConflict
		}
		target = graph.Scope.Production.WindowMS
		if expected.Purpose == media.SampleProduction {
			shots = graph.Scope.Production.FirstShotCount
		}
	}
	if shots != len(manifest.Shots) || shots > len(doc.Content.Shots) {
		return source, window, 0, kernel.ErrConflict
	}
	for i, shot := range doc.Content.Shots[:shots] {
		start, _ := strconv.ParseInt(shot.StartMs, 10, 64)
		end, _ := strconv.ParseInt(shot.EndMs, 10, 64)
		if manifest.Shots[i].DurationMS != end-start {
			return source, window, 0, kernel.ErrConflict
		}
	}
	duration, err := filevaultstore.ReadyVideoDurationMS(ctx, tx, o.File)
	if err != nil {
		return source, window, 0, err
	}
	window, err = media.PlanInspectionPlayback(plan, duration, target)
	if err != nil {
		return source, window, 0, err
	}
	source = media.InspectionSource{WorkVersionID: v.ID, ResultID: o.ResultID, FileID: o.File.FileID, FileVersionID: o.File.VersionID,
		FileSHA256: o.File.SHA256, SpecDigest: v.SpecDigest, PolicyRef: policy, DurationMS: duration}
	if doc.Content.ProductionProfile != nil {
		source.ProfileDigest = doc.Content.ProductionProfile.Digest
	}
	return source, window, target, nil
}
