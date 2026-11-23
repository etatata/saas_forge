package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strconv"

	"dianying.local/backend/internal/ai"
	"dianying.local/backend/internal/assets"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/billing/metering"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func m1Digest(value any) string {
	raw, _ := json.Marshal(value)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func m1SpecDigest(raw json.RawMessage) string {
	var value any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil {
		return ""
	}
	return m1Digest(value)
}
func m1NodeKey(kind string, n int) string         { return kind + "_" + strconv.Itoa(n) }
func m1NodeInput(digest, kind, key string) string { return m1Digest([]string{digest, kind, key}) }
func m1StageLine(lines []billing.QuoteLineSnapshot, capability string) (billing.QuoteLineSnapshot, error) {
	for _, line := range lines {
		if line.CapabilityCode == capability {
			return line, nil
		}
	}
	return billing.QuoteLineSnapshot{}, kernel.ErrConflict
}
func m1PreviewPlan(output creation.StageOutput, lines []billing.QuoteLineSnapshot) (workflow.DAGPlan, error) {
	line, e := m1StageLine(lines, "image.generate")
	if e != nil {
		return workflow.DAGPlan{}, e
	}
	if e = metering.RequireWithin(line.CapabilityCode, line.Unit, line.MaxQuantity, metering.Facts{Outputs: int64(len(output.Content.Shots))}); e != nil {
		return workflow.DAGPlan{}, kernel.ErrConflict
	}
	plan := workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{}}
	for n, shot := range output.Content.Shots {
		plan.Nodes = append(plan.Nodes, workflow.DAGNodeSpec{Key: m1NodeKey("frame", n), Kind: "keyframe", InputDigest: m1NodeInput(output.Digest, "keyframe", shot.ID), SpecDigest: m1Digest(line.TierSpec), Parents: []string{}})
	}
	return plan, nil
}
func (g *m1Generator) keyframe(ctx context.Context, in WorkflowStageInput) (WorkflowStageResult, error) {
	scope, e := g.prepare(ctx, in, "keyframe")
	if e != nil {
		return WorkflowStageResult{}, e
	}
	if scope.cached != nil {
		raw, e := filevault.ReadVerified(g.cfg.Objects, scope.cached.FileVersionID, scope.cached.Digest, scope.cached.ByteSize)
		if e != nil {
			return WorkflowStageResult{}, e
		}
		file, e := filevault.ValidateGeneratedImage(ctx, g.cfg.Objects, g.cfg.Validator, filevault.GeneratedIdentity{WorkspaceID: scope.cached.WorkspaceID, CreatorID: scope.cached.CreatorID, FileID: scope.cached.FileID, VersionID: scope.cached.FileVersionID}, bytes.NewReader(raw))
		if e != nil {
			return WorkflowStageResult{}, e
		}
		if e = g.restoreCachedSuccess(scope); e != nil {
			return WorkflowStageResult{}, e
		}
		if wait, e := g.controlWait(ctx, scope, false); e != nil {
			return WorkflowStageResult{}, e
		} else if wait != nil {
			return *wait, nil
		}
		return g.mediaPublication(scope, *scope.cached, file), nil
	}
	if wait, e := g.controlWait(ctx, scope, false); e != nil {
		return WorkflowStageResult{}, e
	} else if wait != nil {
		return *wait, nil
	}
	if len(scope.history) > 0 || scope.externalID != "" {
		return WorkflowStageResult{}, ai.ErrSubmissionUnknown
	}
	var spec struct{ Width, Height int }
	if json.Unmarshal(scope.line.TierSpec, &spec) != nil || spec.Width < 1 || spec.Height < 1 {
		return WorkflowStageResult{}, kernel.ErrConflict
	}
	capture, e := g.capture(scope)
	if e != nil {
		return WorkflowStageResult{}, e
	}
	adapter, e := ai.NewBailianGenerationAdapter(ai.BailianGenerationConfig{BailianConfig: ai.BailianConfig{BaseURL: g.cfg.BaseURL, APIKey: g.cfg.APIKey, Model: scope.attempt.Selection.Model, HTTPClient: g.cfg.Client, Capture: capture, CaptureTimeout: g.cfg.DatabaseTimeout, Constraints: scope.policy, References: scope.references}, RequestTimeout: g.cfg.ImageTimeout})
	if e != nil {
		return WorkflowStageResult{}, e
	}
	if scope.compiled == nil {
		return WorkflowStageResult{}, creation.ErrShotRuleUnavailable
	}
	prompt := scope.compiled.VisualPrompt
	image, e := adapter.GenerateImage(ctx, ai.ImageGenerationRequest{Prompt: prompt, Width: spec.Width, Height: spec.Height})
	if e != nil {
		_ = g.observe(scope, image.RequestID, "", submissionErrorState(e))
		return g.controlledError(ctx, scope, e)
	}
	// The synchronous response is already a native terminal fact. Local
	// retrieval and decoding must not move its observation past control limits.
	// File validation and the fenced publication below remain independent gates.
	if e = g.observe(scope, image.RequestID, image.RequestID, "succeeded"); e != nil {
		return WorkflowStageResult{}, e
	}
	if e = g.recordUsage(scope, image.Usage); e != nil {
		return WorkflowStageResult{}, e
	}
	if wait, e := g.controlWait(ctx, scope, false); e != nil {
		return WorkflowStageResult{}, e
	} else if wait != nil {
		return *wait, nil
	}
	raw, e := adapter.FetchGeneratedImage(ctx, image)
	if e != nil {
		return g.controlledError(ctx, scope, e)
	}
	id := filevault.GeneratedIdentity{WorkspaceID: in.Job.WorkspaceID, CreatorID: scope.creator, FileID: kernel.NewID(), VersionID: kernel.NewID()}
	file, e := filevault.ValidateGeneratedImage(ctx, g.cfg.Objects, g.cfg.Validator, id, bytes.NewReader(raw))
	if e != nil {
		return WorkflowStageResult{}, e
	}
	actual, e := file.Record()
	if e != nil {
		return WorkflowStageResult{}, e
	}
	if actual.Media.Width != spec.Width || actual.Media.Height != spec.Height {
		return WorkflowStageResult{}, ai.ErrInvalidProviderOutput
	}
	output := creation.StageOutput{ID: kernel.NewID(), WorkspaceID: in.Job.WorkspaceID, ProjectID: scope.input.Command.ProjectID, TaskID: in.Job.VideoTaskID, RequestID: in.Job.RequestID, RunID: in.Job.RunID, JobID: in.Job.JobID, AttemptID: scope.attempt.ID, CreatorID: scope.creator, Kind: "keyframe", ItemKey: scope.shot.ID, InputDigest: scope.attempt.Metadata.InputDigest, Digest: actual.SHA256, FileID: id.FileID, FileVersionID: id.VersionID, ByteSize: actual.ByteSize, ContentType: actual.Media.ContentType, Width: actual.Media.Width, Height: actual.Media.Height, CreatedAt: g.cfg.Clock()}
	e = g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var e error
		output, e = creation.StageOutputTx(ctx, creationstore.New(tx, creationstore.References{}), output)
		return e
	})
	if e != nil {
		return WorkflowStageResult{}, e
	}
	if wait, e := g.controlWait(ctx, scope, false); e != nil {
		return WorkflowStageResult{}, e
	} else if wait != nil {
		return *wait, nil
	}
	return g.mediaPublication(scope, output, file), nil
}
func (g *m1Generator) mediaPublication(scope m1GenerationScope, output creation.StageOutput, file filevault.GeneratedFile) WorkflowStageResult {
	publication := WorkflowStageResult{Status: "succeeded", Publish: func(ctx context.Context, tx *sql.Tx, result workflow.JobResult) error {
		if result.JobID != output.JobID || result.WorkspaceID != output.WorkspaceID || result.RunID != output.RunID {
			return kernel.ErrConflict
		}
		if e := g.requireControlPublication(ctx, tx, scope); e != nil {
			return e
		}
		var repair m1RepairScope
		if scope.repair != nil {
			var e error
			repair, e = g.repairPublicationScope(ctx, tx, scope.input)
			if e != nil {
				return e
			}
			if output.Kind == "video" {
				if _, e = g.repairMaterialization(ctx, tx, repair); e != nil {
					return e
				}
			}
		}
		if e := requireRequestReferenceLicenses(ctx, tx, g.creation, output.WorkspaceID, scope.input.Request, g.cfg.Clock()); e != nil {
			return e
		}
		ref, e := filevault.RegisterGeneratedTx(ctx, filevaultstore.NewGeneratedStore(tx), file)
		if e != nil {
			return e
		}
		if ref.VersionID != output.FileVersionID || ref.SHA256 != output.Digest || ref.ByteSize != output.ByteSize {
			return kernel.ErrConflict
		}
		if output.Kind == "video" {
			doc, e := m1FrozenDocument(scope.input.Command.Storyboard)
			if e != nil {
				return e
			}
			if e = requireFrozenStoryboardLicenses(ctx, tx, g.creation, output.WorkspaceID, scope.input.Request, doc, g.cfg.Clock()); e != nil {
				return e
			}
			if scope.shot.KeyframeVersionID == nil {
				return kernel.ErrConflict
			}
			if e = assets.RecordLicenseDerivation(ctx, assetmerchant.New(tx, creationstore.Projects(tx, g.creation)), output.WorkspaceID, output.FileVersionID, assets.LicenseSubject{SubjectType: "file", SubjectID: *scope.shot.KeyframeVersionID}, g.cfg.Clock()); e != nil {
				return e
			}
		}
		if e = creation.PublishStageOutputTx(ctx, creationstore.New(tx, creationstore.References{}), output, result.ID); e != nil {
			return e
		}
		if scope.repair != nil && output.Kind == "keyframe" {
			if repair.document.Content.Shots[0].KeyframeVersionID == nil {
				return kernel.ErrConflict
			}
			if e = assets.RecordLicenseDerivation(ctx, assetmerchant.New(tx, creationstore.Projects(tx, g.creation)), output.WorkspaceID, output.FileVersionID, assets.LicenseSubject{SubjectType: "file", SubjectID: *repair.document.Content.Shots[0].KeyframeVersionID}, g.cfg.Clock()); e != nil {
				return e
			}
			if _, e = creation.MaterializeRepairFrameTx(ctx, creationstore.New(tx, creationstore.References{}), output.WorkspaceID, g.cfg.RepairID, func(ctx context.Context) (creation.StoryboardDocument, creation.StageOutput, error) {
				current, e := g.repairPublicationScope(ctx, tx, scope.input)
				return current.document, output, e
			}); e != nil {
				return e
			}
		}
		if e = workflow.SaveDAGCheckpointTx(ctx, workflowstore.New(tx), result, output.Digest); e != nil {
			return e
		}
		if scope.repair != nil {
			current, e := g.repairPublicationScope(ctx, tx, scope.input)
			if e != nil {
				return e
			}
			_, e = g.repairMaterialization(ctx, tx, current)
			return e
		}
		return nil
	}}
	if scope.repair != nil {
		publication.AuthorizePublish = func(ctx context.Context, tx *sql.Tx) error {
			return g.lockRepairPublicationSource(ctx, tx, scope.input)
		}
	}
	if scope.recovery != nil || scope.regeneration != nil || scope.input.Command.SampleContinuation != nil {
		publication.AuthorizePublish = func(ctx context.Context, tx *sql.Tx) error {
			return g.authorizeScopedPublication(ctx, tx, scope.input)
		}
	}
	return publication
}

// previewContent reads the actual immutable script from this graph's root
// result, never the mutable editor document or a later draft.
func (g *m1Generator) previewContent(ctx context.Context, tx *sql.Tx, scope *m1GenerationScope) error {
	command := scope.input.Command
	graphID, kind := command.GraphID, "keyframe"
	if scope.regeneration != nil {
		kind = workflow.RegenerationKeyframeKind
	}
	if scope.recovery != nil {
		origin := scope.recovery.lineage[len(scope.recovery.lineage)-1].Terms.Source
		graphID, kind = origin.GraphID, workflow.TaskWaitRecoveryKeyframe
	}
	if command.Node == nil || command.Node.Kind != kind || graphID == "" {
		return kernel.ErrConflict
	}
	graph, e := workflowstore.New(tx).ReadDAG(ctx, scope.input.Job.WorkspaceID, graphID)
	if e != nil {
		return e
	}
	if (graph.Scope.CommandKind != "stage_start" && graph.Scope.CommandKind != workflow.MarketingRegenerationKind) || graph.Scope.TaskID != scope.input.Job.VideoTaskID {
		return kernel.ErrConflict
	}
	creates := creationstore.New(tx, creationstore.References{})
	var source creationstore.PublishedStageOutput
	if scope.regeneration != nil && scope.regeneration.Kind == billing.RegenerateKeyframe {
		source, _, e = regenerationSourcePreview(ctx, tx, *scope.regeneration)
	} else {
		source, e = previewStagePublication(ctx, creates, graph.Scope, graph.RootJobID, graph.RootResultID, "script")
	}
	if e != nil {
		return e
	}
	output := source.Output
	if output.Content == nil {
		return kernel.ErrConflict
	}
	scope.previewScriptJob = output.JobID
	scope.previewScriptRun = output.RunID
	line, e := m1StageLine(scope.budget.Lines, "image.generate")
	if e != nil {
		return e
	}
	if e = metering.RequireWithin(line.CapabilityCode, line.Unit, line.MaxQuantity, metering.Facts{Outputs: int64(len(output.Content.Shots))}); e != nil || len(output.Content.Shots) > scope.plan.MaxKeyframes {
		return kernel.ErrConflict
	}
	for n, shot := range output.Content.Shots {
		if command.Node.Key != m1NodeKey("frame", n) {
			continue
		}
		if command.Node.InputDigest != m1NodeInput(output.Digest, "keyframe", shot.ID) || command.Node.SpecDigest != m1Digest(line.TierSpec) {
			return kernel.ErrConflict
		}
		scope.document = *output.Content
		scope.shot = shot
		return nil
	}
	return kernel.ErrConflict
}
