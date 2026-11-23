package application

import (
	"context"
	"database/sql"
	"errors"
	"reflect"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	identitystore "dianying.local/backend/internal/identity/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

type m1RepairScope struct {
	command   workflow.PlatformRepairCommand
	origin    creation.RepairTaskOrigin
	authority ai.RepairExecutionAuthority
	document  creation.StoryboardDocument
}

// Only metadata is read before the job proof is checked. Private request input
// and the frozen storyboard are checked by Publish after the lease/result gate.
func (g *m1Generator) lockRepairPublicationSource(ctx context.Context, tx *sql.Tx, in WorkflowStageInput) error {
	if in.Job.WorkspaceID != g.cfg.WorkspaceID || in.Job.VideoTaskID != g.cfg.TaskID || in.Command.RepairID != g.cfg.RepairID || g.cfg.RepairID == "" {
		return kernel.ErrForbidden
	}
	creates := creationstore.New(tx, creationstore.References{})
	id := creation.RequestExecutionIdentity{WorkspaceID: in.Job.WorkspaceID, ProjectID: in.Command.ProjectID, TaskID: in.Job.VideoTaskID, RequestID: in.Job.RequestID, WorkflowType: in.Job.WorkflowType}
	origin, found, e := creates.ReadExecutionRequestOrigin(ctx, id)
	if e != nil {
		return e
	}
	if !found || origin.Identity != id || len(origin.Ciphertext) != 0 {
		return kernel.ErrConflict
	}
	allowed, e := identity.LockMerchantExecutionActor(ctx, identitystore.New(tx), origin.ActorID)
	if e != nil {
		return e
	}
	if !allowed {
		return errM1GenerationSuspended
	}
	allowed, e = workspace.LockExecutionMember(ctx, workspacestore.New(tx), origin.ActorID, id.WorkspaceID)
	if e != nil {
		if errors.Is(e, workspace.ErrNotFound) {
			return errors.Join(errM1GenerationSuspended, e)
		}
		return m1Suspension(e)
	}
	if !allowed {
		return errM1GenerationSuspended
	}
	if e = workspace.RequireUnrestricted(ctx, workspacestore.New(tx), id.WorkspaceID); e != nil {
		return m1Suspension(e)
	}
	if _, _, e = g.creation.LoadProject(ctx, creates, id.WorkspaceID, id.ProjectID, true); e != nil {
		return e
	}
	repair, found, e := creates.FindRepairTaskOrigin(ctx, id.WorkspaceID, g.cfg.RepairID)
	if e != nil {
		return e
	}
	if !found || repair.TaskID != id.TaskID || repair.RequestID != id.RequestID || repair.ProjectID != id.ProjectID {
		return kernel.ErrConflict
	}
	// All repair publication takes origin before job/control attempt locks.
	// This is metadata only; the private source is rechecked inside Publish.
	if e = creates.LockRepairMaterialization(ctx, id.WorkspaceID, g.cfg.RepairID); e != nil {
		return e
	}
	return m1Suspension(g.assets.RequireProjectLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, g.creation)), id.WorkspaceID, id.ProjectID, g.cfg.Clock()))
}

// This reads immutable execution authority, not a fabricated merchant quote or
// an admin session. Current actor, project and license gates remain mandatory.
func (g *m1Generator) readRepairScope(ctx context.Context, tx *sql.Tx, in WorkflowStageInput) (m1RepairScope, error) {
	var out m1RepairScope
	if g.cfg.RepairID == "" || in.Command.RepairID != g.cfg.RepairID || in.Job.WorkspaceID != g.cfg.WorkspaceID || in.Job.VideoTaskID != g.cfg.TaskID {
		return out, kernel.ErrForbidden
	}
	command, found, e := workflowstore.New(tx).FindPlatformRepairRun(ctx, in.Job.WorkspaceID, g.cfg.RepairID)
	if e != nil {
		return out, e
	}
	if !found || command.Run.ID != in.Job.RunID || command.Run.VideoTaskID != in.Job.VideoTaskID || command.Run.RequestID != in.Job.RequestID || command.Run.ProjectID != in.Command.ProjectID {
		return out, kernel.ErrConflict
	}
	origin, found, e := creationstore.New(tx, creationstore.References{}).FindRepairTaskOrigin(ctx, in.Job.WorkspaceID, g.cfg.RepairID)
	if e != nil {
		return out, e
	}
	if !found || origin.TaskID != in.Job.VideoTaskID || origin.RequestID != in.Job.RequestID || origin.ProjectID != in.Command.ProjectID {
		return out, kernel.ErrConflict
	}
	store := aistore.New(tx)
	a, found, e := store.FindRepairExecutionAuthority(ctx, in.Job.WorkspaceID, g.cfg.RepairID)
	if e != nil {
		return out, e
	}
	if !found || a.TaskID != origin.TaskID || a.RequestID != origin.RequestID || a.RunID != command.Run.ID || a.UnitID != command.Run.UnitID || a.SourceDigest != origin.ScopeDigest || a.Reference != g.cfg.Budget.Reference || a.CompilerRule != command.CompilerRule || a.ProfileDigest != m1ExecutionProfile(g.cfg.WorkspaceID, g.cfg.TaskID, g.cfg.Models) || len(a.Stages) != 2 {
		return out, kernel.ErrConflict
	}
	p, e := store.ReadExecutionBudgetPolicy(ctx, a.Reference)
	if e != nil {
		return out, e
	}
	if p != g.cfg.Budget {
		return out, kernel.ErrConflict
	}
	doc, e := m1FrozenDocument(command.Snapshot)
	if e != nil {
		return out, e
	}
	if doc.Digest != command.SourceDocumentDigest || len(doc.Content.Shots) != 1 {
		return out, kernel.ErrConflict
	}
	out = m1RepairScope{command: command, origin: origin, authority: a, document: doc}
	return out, nil
}

func m1RepairPlan(scope m1RepairScope, lines []billing.QuoteLineSnapshot) (workflow.DAGPlan, error) {
	if err := requireStoryboardNativeVideo(billing.MarketingBudget{Lines: lines}, scope.document.Content); err != nil {
		return workflow.DAGPlan{}, err
	}
	return m1FrozenRepairPlan(scope, lines)
}

// Rebuild only the identity of an already installed repair graph. New roots
// must pass m1RepairPlan before any child can be installed.
func m1FrozenRepairPlan(scope m1RepairScope, lines []billing.QuoteLineSnapshot) (workflow.DAGPlan, error) {
	production, e := m1FrozenProductionPlan(scope.document, lines)
	if e != nil {
		return workflow.DAGPlan{}, e
	}
	if len(production.Nodes) != 2 || len(scope.document.Content.Shots) != 1 || len(scope.authority.Stages) != 2 {
		return workflow.DAGPlan{}, kernel.ErrConflict
	}
	for n, capability := range []string{"image.generate", "video.image_to_video"} {
		line, e := m1StageLine(lines, capability)
		if e != nil {
			return workflow.DAGPlan{}, e
		}
		selected := scope.authority.Stages[n].Selection
		if selected.CapabilityCode != capability || selected.CapabilityVersionID != line.CapabilityVersionID || selected.TierVersionID != line.TierVersionID {
			return workflow.DAGPlan{}, kernel.ErrConflict
		}
	}
	image, e := m1StageLine(lines, "image.generate")
	if e != nil {
		return workflow.DAGPlan{}, e
	}
	shot := scope.document.Content.Shots[0]
	frame := workflow.DAGNodeSpec{Key: "frame_0", Kind: "keyframe", InputDigest: m1NodeInput(scope.command.Digest, "keyframe", shot.ID), SpecDigest: m1Digest(image.TierSpec), Parents: []string{}}
	production.Nodes[0].InputDigest = m1NodeInput(scope.command.Digest, "video", shot.ID)
	production.Nodes[0].Parents = []string{frame.Key}
	production.Nodes[1].InputDigest = m1NodeInput(scope.command.Digest, "compose", "confirmed")
	return workflow.DAGPlan{Nodes: append([]workflow.DAGNodeSpec{frame}, production.Nodes...)}, nil
}

func (g *m1Generator) repairRoot(ctx context.Context, in WorkflowStageInput) (WorkflowStageResult, error) {
	if in.Job.Kind != "stage_start" || in.Command.Node != nil {
		return WorkflowStageResult{}, kernel.ErrConflict
	}
	var plan workflow.DAGPlan
	e := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		scope, e := g.gates(ctx, tx, in)
		if e != nil {
			return e
		}
		if scope.repair == nil || scope.repair.command.Run.JobID != in.Job.JobID {
			return kernel.ErrConflict
		}
		plan, e = m1RepairPlan(*scope.repair, scope.budget.Lines)
		return e
	})
	if e != nil {
		return WorkflowStageResult{}, e
	}
	return WorkflowStageResult{Status: "succeeded", AuthorizePublish: func(ctx context.Context, tx *sql.Tx) error {
		return g.lockRepairPublicationSource(ctx, tx, in)
	}, Publish: func(ctx context.Context, tx *sql.Tx, result workflow.JobResult) error {
		if result.WorkspaceID != in.Job.WorkspaceID || result.RunID != in.Job.RunID || result.JobID != in.Job.JobID {
			return kernel.ErrConflict
		}
		policy, e := g.taskPolicy(ctx, tx)
		if e != nil {
			return e
		}
		scope, e := g.readRepairScope(ctx, tx, in)
		if e != nil {
			return e
		}
		if policy.revision != scope.command.Run.ProjectRevision {
			return kernel.ErrConflict
		}
		if e = g.assets.RequireProjectLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, g.creation)), in.Job.WorkspaceID, in.Command.ProjectID, g.cfg.Clock()); e != nil {
			return m1Suspension(e)
		}
		if e = requireFrozenStoryboardLicenses(ctx, tx, g.creation, in.Job.WorkspaceID, policy.request, scope.document, g.cfg.Clock()); e != nil {
			return m1Suspension(e)
		}
		// The immutable source and configured profile must still produce exactly
		// the plan prepared under the lease, without reading the editor head.
		budget, found, e := billingstore.New(tx).ReadMarketingBudget(ctx, in.Job.WorkspaceID, scope.origin.SourceTaskID, false)
		if e != nil {
			return e
		}
		if !found || budget.BaseUnitID != scope.authority.UnitID {
			return kernel.ErrConflict
		}
		current, e := m1RepairPlan(scope, budget.Lines)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(current, plan) {
			return kernel.ErrConflict
		}
		_, e = workflow.InstallDAGTx(ctx, workflowstore.New(tx), result, plan)
		return e
	}}, nil
}
