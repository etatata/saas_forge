package application

import (
	"context"
	"database/sql"

	"dianying.local/backend/internal/ai"
	"dianying.local/backend/internal/assets"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func repairNativeStage(scope m1RepairScope, capability string) (ai.RepairExecutionStage, error) {
	for _, stage := range scope.authority.Stages {
		if stage.Selection.CapabilityCode == capability {
			return stage, nil
		}
	}
	return ai.RepairExecutionStage{}, kernel.ErrConflict
}
func (g *m1Generator) repairMaterialization(ctx context.Context, tx *sql.Tx, scope m1RepairScope) (creation.RepairFrameMaterialization, error) {
	m, found, e := creationstore.New(tx, creationstore.References{}).FindRepairMaterialization(ctx, g.cfg.WorkspaceID, g.cfg.RepairID)
	if e != nil {
		return m, e
	}
	if !found || m.TaskID != scope.origin.TaskID || m.RequestID != scope.origin.RequestID || m.ProjectID != scope.origin.ProjectID || m.RunID != scope.authority.RunID || m.SourceDocumentID != scope.document.ID || m.SourceRevision != scope.document.Revision || m.SourceDigest != scope.document.Digest {
		return m, kernel.ErrConflict
	}
	f, e := filevaultstore.ReadyVersion(ctx, tx, g.cfg.WorkspaceID, m.FrameVersionID)
	if e != nil {
		return m, e
	}
	if f.SHA256 != m.FrameSHA256 {
		return m, kernel.ErrConflict
	}
	e = assets.RequireReferenceLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, g.creation)), g.cfg.WorkspaceID, m.Content.LicenseRegion, storyboardLicenseReferences(m.Content), g.cfg.Clock())
	return m, m1Suspension(e)
}
func (g *m1Generator) repairContent(ctx context.Context, tx *sql.Tx, s *m1GenerationScope, kind string) error {
	if s.repair == nil || s.input.Command.Node == nil {
		return kernel.ErrConflict
	}
	plan, e := m1FrozenRepairPlan(*s.repair, s.budget.Lines)
	if e != nil {
		return e
	}
	graph, e := workflowstore.New(tx).ReadDAG(ctx, s.input.Job.WorkspaceID, s.input.Command.GraphID)
	if e != nil {
		return e
	}
	if graph.RootJobID != s.repair.command.Run.JobID || graph.Scope.CommandKind != "stage_start" || graph.Scope.CommandDigest != s.repair.command.Digest || graph.Scope.TaskID != g.cfg.TaskID {
		return kernel.ErrConflict
	}
	index := 0
	if kind == "video" {
		index = 1
	} else if kind != "keyframe" {
		return kernel.ErrConflict
	}
	expected := plan.Nodes[index]
	node := s.input.Command.Node
	if node.Kind != kind || node.Key != expected.Key || node.InputDigest != expected.InputDigest || node.SpecDigest != expected.SpecDigest {
		return kernel.ErrConflict
	}
	s.document = s.repair.document.Content
	if kind == "video" {
		m, e := g.repairMaterialization(ctx, tx, *s.repair)
		if e != nil {
			return e
		}
		s.document = m.Content
	}
	if len(s.document.Shots) != 1 {
		return kernel.ErrConflict
	}
	s.shot = s.document.Shots[0]
	return nil
}

// Publication already owns actor/workspace/project/origin before job/attempt.
// Private input and all exact licenses are refreshed only after the result gate
// and any control wait. No new source lock is acquired by these reentrant gates.
func (g *m1Generator) repairPublicationScope(ctx context.Context, tx *sql.Tx, in WorkflowStageInput) (m1RepairScope, error) {
	policy, e := g.taskPolicy(ctx, tx)
	if e != nil {
		return m1RepairScope{}, e
	}
	scope, e := g.readRepairScope(ctx, tx, in)
	if e != nil {
		return scope, e
	}
	if policy.revision != scope.command.Run.ProjectRevision {
		return scope, kernel.ErrConflict
	}
	closed, e := creationstore.New(tx, creationstore.References{}).CurrentTaskControlClosed(ctx, g.cfg.WorkspaceID, g.cfg.TaskID)
	if e != nil {
		return scope, e
	}
	if closed {
		return scope, errM1GenerationSuspended
	}
	if e = g.assets.RequireProjectLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, g.creation)), g.cfg.WorkspaceID, scope.origin.ProjectID, g.cfg.Clock()); e != nil {
		return scope, m1Suspension(e)
	}
	e = requireFrozenStoryboardLicenses(ctx, tx, g.creation, g.cfg.WorkspaceID, policy.request, scope.document, g.cfg.Clock())
	return scope, m1Suspension(e)
}

func (g *m1Generator) requireRepairOutputCompletion(ctx context.Context, tx *sql.Tx, out creation.StageOutput) error {
	capability := map[string]string{"keyframe": "image.generate", "video": "video.image_to_video"}[out.Kind]
	auth, found, e := billingstore.New(tx).ReadPlatformRepairStage(ctx, out.WorkspaceID, g.cfg.RepairID, capability)
	if e != nil {
		return e
	}
	if !found {
		return kernel.ErrConflict
	}
	proof, found, e := creationstore.New(tx, creationstore.References{}).FindStagePublication(ctx, out.WorkspaceID, out.JobID)
	if e != nil {
		return e
	}
	if !found {
		return kernel.ErrConflict
	}
	r, found, e := billingstore.New(tx).ReadSettlementAction(ctx, out.WorkspaceID, proof)
	if e != nil {
		return e
	}
	if !found || !zeroRepairSettlement(r) || r.Fact.Reason != "quality_repair" || r.Fact.AuthorizationID != auth.ID || r.Fact.LogicalUnitID != auth.LogicalUnitID || r.Fact.RepairScopeID != auth.RepairScopeID || r.Fact.Quantity != auth.Quantity || r.Fact.OutputID != out.ID || r.Fact.OutputDigest != out.Digest {
		return kernel.ErrConflict
	}
	consumed, e := creationstore.New(tx, creationstore.References{}).StageConsumed(ctx, out.WorkspaceID, out.ID)
	if e != nil {
		return e
	}
	if !consumed {
		return kernel.ErrConflict
	}
	return nil
}
func (g *m1Generator) repairCompositionSource(ctx context.Context, tx *sql.Tx, in WorkflowStageInput) error {
	scope, e := g.gates(ctx, tx, in)
	if e != nil {
		return e
	}
	if scope.repair == nil {
		return kernel.ErrConflict
	}
	m, e := g.repairMaterialization(ctx, tx, *scope.repair)
	if e != nil {
		return e
	}
	// The frame job is fixed in this command's frozen repair graph.
	graph, e := workflowstore.New(tx).ReadDAG(ctx, in.Job.WorkspaceID, in.Command.GraphID)
	if e != nil {
		return e
	}
	nodes, e := workflowstore.New(tx).ReadDAGNodes(ctx, graph, graph.CurrentCycle)
	if e != nil {
		return e
	}
	frameJob := ""
	for _, node := range nodes {
		if node.Key == "frame_0" && node.State == "succeeded" {
			frameJob = node.JobID
		}
	}
	if frameJob == "" {
		return kernel.ErrConflict
	}
	frame, found, e := creationstore.New(tx, creationstore.References{}).FindStageOutput(ctx, m.WorkspaceID, frameJob)
	if e != nil {
		return e
	}
	if !found || frame.ID != m.FrameOutputID {
		return kernel.ErrConflict
	}
	if e = g.requireRepairOutputCompletion(ctx, tx, frame); e != nil {
		return e
	}
	plan, e := g.compositionRecipe(ctx, tx, in, scope)
	if e != nil {
		return e
	}
	version, found, e := mediastore.New(tx).FindVersionByOrigin(ctx, in.Job.WorkspaceID, in.Command.GraphID, in.Command.Node.Key)
	if e != nil {
		return e
	}
	if !found {
		return kernel.ErrConflict
	}
	binding, found, e := mediastore.New(tx).FindCompositionBinding(ctx, in.Job.WorkspaceID, version.ID)
	if e != nil {
		return e
	}
	if !found || !media.CompositionBindingMatches(binding, version, plan) {
		return kernel.ErrConflict
	}
	return nil
}
