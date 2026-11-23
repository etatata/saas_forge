package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"

	"dianying.local/backend/internal/assets"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

type CompositionStageConfig struct {
	Render media.CompositionRenderConfig
	Clock  kernel.Clock
	// Plan reconstructs a recipe from immutable confirmed stage facts. It must
	// not call a provider or use current draft/UI values. Its digest must match
	// the already frozen DAG node, independently checked below.
	Plan func(context.Context, WorkflowStageInput) (media.CompositionPlan, error)
	// Optional mode-specific current authorization. Source runs in the private
	// load transaction and after the result gate; the pre-lock hook is metadata only.
	AuthorizeSource  func(context.Context, *sql.Tx, WorkflowStageInput) error
	AuthorizePublish func(context.Context, *sql.Tx, WorkflowStageInput) error
}
type compositionScope struct {
	version media.WorkVersion
	creator string
	region  string
	handles map[string]filevault.ReadHandle
}

func compositionReferences(m media.CompositionManifest) []assets.StoryboardReference {
	refs := []assets.StoryboardReference{}
	for _, shot := range m.Shots {
		refs = append(refs, assets.StoryboardReference{Kind: "file", ID: shot.File.VersionID})
	}
	for _, track := range m.Tracks {
		refs = append(refs, assets.StoryboardReference{Kind: "file", ID: track.File.VersionID})
	}
	return refs
}
func compositionGates(ctx context.Context, tx *sql.Tx, create *creation.Service, m media.CompositionManifest, region string, clock kernel.Clock) error {
	if err := workspace.RequireUnrestricted(ctx, workspacestore.New(tx), m.WorkspaceID); err != nil {
		return err
	}
	if !creation.ValidLicenseRegion(region) {
		return creation.ErrRequestRegionRequired
	}
	if err := assets.RequireReferenceLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, create)), m.WorkspaceID, region, compositionReferences(m), clock().UTC()); err != nil {
		return err
	}
	queries := filevaultstore.NewVersionIdentityQueries(tx)
	for _, shot := range m.Shots {
		fact, err := queries.ReadyFileVersion(ctx, m.WorkspaceID, shot.File.FileID, shot.File.VersionID)
		if err != nil {
			return err
		}
		if fact != shot.File {
			return kernel.ErrConflict
		}
	}
	for _, track := range m.Tracks {
		fact, err := queries.ReadyFileVersion(ctx, m.WorkspaceID, track.File.FileID, track.File.VersionID)
		if err != nil {
			return err
		}
		if fact != track.File {
			return kernel.ErrConflict
		}
	}
	return nil
}
func loadCompositionScope(ctx context.Context, tx *sql.Tx, create *creation.Service, objects *filevault.LocalStore, job workflow.LeasedJob, plan media.CompositionPlan, clock kernel.Clock) (compositionScope, error) {
	jobs := workflowstore.New(tx)
	command, err := workflow.ExecutionCommandTx(ctx, jobs, job)
	if err != nil {
		return compositionScope{}, err
	}
	m := plan.Manifest()
	if !workflow.IsCompositionJobKind(job.Kind) || job.WorkflowType != "marketing_video" || command.Node == nil || command.Node.Kind != job.Kind || m.WorkspaceID != job.WorkspaceID {
		return compositionScope{}, kernel.ErrConflict
	}
	v, found, err := mediastore.New(tx).FindVersionByOrigin(ctx, job.WorkspaceID, command.GraphID, command.Node.Key)
	if err != nil {
		return compositionScope{}, err
	}
	if !found || v.RunID != job.RunID || v.TaskID != job.VideoTaskID || v.RequestID != job.RequestID || v.ProjectID != command.ProjectID ||
		v.SpecDigest != plan.SpecDigest() || command.Node.InputDigest != v.InputDigest || command.Node.SpecDigest != plan.SpecDigest() {
		return compositionScope{}, kernel.ErrConflict
	}
	if v.InputDigest != plan.InputDigest() {
		binding, found, err := mediastore.New(tx).FindCompositionBinding(ctx, job.WorkspaceID, v.ID)
		if err != nil {
			return compositionScope{}, err
		}
		if !found || !media.CompositionBindingMatches(binding, v, plan) {
			return compositionScope{}, kernel.ErrConflict
		}
	}
	identity := creation.RequestExecutionIdentity{WorkspaceID: job.WorkspaceID, ProjectID: v.ProjectID, TaskID: v.TaskID, RequestID: v.RequestID, WorkflowType: job.WorkflowType}
	store := creationstore.New(tx, creationstore.References{})
	source, found, err := store.ReadExecutionRequest(ctx, identity)
	if err != nil {
		return compositionScope{}, err
	}
	if !found || source.Identity != identity {
		return compositionScope{}, kernel.ErrConflict
	}
	input, err := create.ExecutionRequestInputTx(ctx, store, identity)
	if err != nil {
		return compositionScope{}, err
	}
	if err := requireRequestReferenceLicenses(ctx, tx, create, job.WorkspaceID, input, clock().UTC()); err != nil {
		return compositionScope{}, err
	}
	if input.LicenseRegion == nil {
		return compositionScope{}, creation.ErrRequestRegionRequired
	}
	if err := compositionGates(ctx, tx, create, m, *input.LicenseRegion, clock); err != nil {
		return compositionScope{}, err
	}
	refs := []filevault.ReadyFileVersion{}
	for _, shot := range m.Shots {
		refs = append(refs, shot.File)
	}
	for _, track := range m.Tracks {
		refs = append(refs, track.File)
	}
	handles := map[string]filevault.ReadHandle{}
	for _, ref := range refs {
		handle, err := filevaultstore.NewReaderStore(tx).LocalReader(ctx, objects, job.WorkspaceID, ref.VersionID)
		if err != nil {
			return compositionScope{}, err
		}
		handles[ref.VersionID] = handle
	}
	if err := workflow.RequireExecutionLeaseTx(ctx, jobs, job); err != nil {
		return compositionScope{}, err
	}
	return compositionScope{version: v, creator: source.ActorID, region: *input.LicenseRegion, handles: handles}, nil
}

// NewCompositionStage supplies an actual local handler for the existing Worker
// port. Registration/enabling of a production marketing graph remains explicit.
func NewCompositionStage(transactions workflowstore.LeaseTransactions, create *creation.Service, objects *filevault.LocalStore, cfg CompositionStageConfig) (WorkflowStageHandler, error) {
	if transactions == nil || create == nil || !create.ExecutionInputConfigured() || objects == nil || cfg.Clock == nil || cfg.Plan == nil || cfg.Render.Source != nil {
		return WorkflowStageHandler{}, kernel.ErrInvalid
	}
	preflight := cfg.Render
	preflight.Source = func(context.Context, filevault.ReadyFileVersion) ([]byte, error) { return nil, media.ErrUnavailable }
	if _, err := media.NewCompositionRenderer(preflight); err != nil {
		return WorkflowStageHandler{}, err
	}
	return WorkflowStageHandler{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: "compose"}, Execute: func(ctx context.Context, input WorkflowStageInput) (WorkflowStageResult, error) {
		plan, err := cfg.Plan(ctx, input)
		if err != nil {
			return WorkflowStageResult{}, fmt.Errorf("%w: %w", ErrStageExecution, err)
		}
		var scope compositionScope
		if err := workflowstore.WithinLeaseTx(ctx, transactions, func(tx *sql.Tx) error {
			if cfg.AuthorizeSource != nil {
				if e := cfg.AuthorizeSource(ctx, tx, input); e != nil {
					return e
				}
			}
			var err error
			scope, err = loadCompositionScope(ctx, tx, create, objects, input.Job, plan, cfg.Clock)
			return err
		}); err != nil {
			return WorkflowStageResult{}, err
		}
		render := cfg.Render
		render.Source = func(ctx context.Context, fact filevault.ReadyFileVersion) ([]byte, error) {
			if ctx.Err() != nil {
				return nil, media.ErrUnavailable
			}
			handle, found := scope.handles[fact.VersionID]
			if !found {
				return nil, kernel.ErrNotFound
			}
			return handle.Read()
		}
		renderer, err := media.NewCompositionRenderer(render)
		if err != nil {
			return WorkflowStageResult{}, err
		}
		output, err := renderer.Render(ctx, scope.version.ID, scope.creator, plan)
		if err != nil {
			return WorkflowStageResult{}, err
		}
		raw, err := output.Read()
		if err != nil {
			return WorkflowStageResult{}, err
		}
		file := output.File()
		artifact, err := filevault.ValidateGenerated(ctx, objects, output, filevault.GeneratedIdentity{WorkspaceID: file.WorkspaceID, CreatorID: scope.creator, FileID: file.FileID, VersionID: file.VersionID}, bytes.NewReader(raw))
		if err != nil {
			return WorkflowStageResult{}, err
		}
		result := WorkflowStageResult{Status: "succeeded", Publish: func(ctx context.Context, tx *sql.Tx, result workflow.JobResult) error {
			pub, err := workflow.PublishingCompositionTx(ctx, workflowstore.New(tx), result)
			if err != nil {
				return err
			}
			if result.JobID != input.Job.JobID || result.RunID != scope.version.RunID || result.WorkspaceID != file.WorkspaceID || pub.Command.GraphID != scope.version.GraphID || pub.Command.Node.Key != scope.version.NodeKey {
				return kernel.ErrConflict
			}
			if cfg.AuthorizeSource != nil {
				if e := cfg.AuthorizeSource(ctx, tx, input); e != nil {
					return e
				}
			}
			m := plan.Manifest()
			if err := compositionGates(ctx, tx, create, m, scope.region, cfg.Clock); err != nil {
				return err
			}
			registered, err := filevault.RegisterGeneratedTx(ctx, filevaultstore.NewGeneratedStore(tx), artifact)
			if err != nil {
				return err
			}
			if registered != file {
				return kernel.ErrConflict
			}
			licenseStore := assetmerchant.New(tx, creationstore.Projects(tx, create))
			for _, ref := range compositionReferences(m) {
				if err := assets.RecordLicenseDerivation(ctx, licenseStore, file.WorkspaceID, file.VersionID, assets.LicenseSubject{SubjectType: "file", SubjectID: ref.ID}, cfg.Clock().UTC()); err != nil {
					return err
				}
			}
			if err := workflow.SaveDAGCheckpointTx(ctx, workflowstore.New(tx), result, file.SHA256); err != nil {
				return err
			}
			if _, err := BindComposedOutputTx(ctx, tx, result, scope.version.ID, media.FileReference{FileID: file.FileID, VersionID: file.VersionID}); err != nil {
				return err
			}
			head, found, err := mediastore.New(tx).FindAssessmentHead(ctx, file.WorkspaceID, scope.version.ID, media.TechnicalStream)
			if err != nil {
				return err
			}
			revision := int64(0)
			if found {
				revision = head.Revision
			}
			assessment := media.AssessmentInput{ActionID: result.ID, WorkVersionID: scope.version.ID, FileID: file.FileID, FileVersionID: file.VersionID, FileSHA256: file.SHA256, Stream: media.TechnicalStream, State: "succeeded", ReasonCode: "SPEC_CONFIRMED", EvidenceID: output.ValidationID(), ExpectedRevision: revision}
			axes := NewWorkAssessments(nil, nil, WorkAssessmentConfig{ProducerRef: "isolated-composition-v1", VerifyTechnical: func(ctx context.Context, tx *sql.Tx, target media.WorkVersionView, in media.AssessmentInput) (media.AssessmentEvidence, error) {
				if target.Output == nil || target.Output.File != file || target.Version.ID != output.WorkVersionID() || target.Version.SpecDigest != output.SpecDigest() {
					return media.AssessmentEvidence{}, kernel.ErrConflict
				}
				at, err := mediastore.New(tx).DBNow(ctx)
				if err != nil {
					return media.AssessmentEvidence{}, err
				}
				sum := sha256.Sum256([]byte(file.SHA256 + ":" + output.SpecDigest()))
				return media.AssessmentEvidence{WorkVersionID: in.WorkVersionID, FileID: in.FileID, FileVersionID: in.FileVersionID, FileSHA256: in.FileSHA256, SpecDigest: output.SpecDigest(), Stream: in.Stream, State: in.State, EvidenceID: in.EvidenceID, EvidenceDigest: fmt.Sprintf("%x", sum), PolicyRef: "isolated-composition-v1", TechnicalResultID: result.ID, ExpectedRevision: in.ExpectedRevision, OccurredAt: at}, nil
			}})
			if _, err := axes.RecordTechnicalTx(ctx, tx, result, assessment); err != nil {
				return err
			}
			// These are read-only current gates, never project/wallet locks in the
			// fenced result transaction. Any wait-induced rejection rolls all back.
			if cfg.AuthorizeSource != nil {
				if e := cfg.AuthorizeSource(ctx, tx, input); e != nil {
					return e
				}
			}
			return compositionGates(ctx, tx, create, m, scope.region, cfg.Clock)
		}}
		if cfg.AuthorizePublish != nil {
			result.AuthorizePublish = func(ctx context.Context, tx *sql.Tx) error { return cfg.AuthorizePublish(ctx, tx, input) }
		}
		return result, nil
	}}, nil
}
