package application

import (
	"context"
	"database/sql"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/assets"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/billing/metering"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

// Called only after taskPolicy acquired current actor/workspace/project gates.
// This can also run inside the wallet-bound verifier: all source/license reads
// are read-only, without reacquiring actor, project, origin or job locks.
func (g *m1Generator) repairSettlementFact(ctx context.Context, tx *sql.Tx, policy m1TaskPolicy, output creation.StageOutput, budget billing.MarketingBudget, line billing.QuoteLineSnapshot, quantity, proof string) (billing.SettlementFact, error) {
	var zero billing.SettlementFact
	if g.cfg.RepairID == "" || output.WorkspaceID != g.cfg.WorkspaceID || output.TaskID != g.cfg.TaskID || output.ProjectID != policy.identity.ProjectID || output.RequestID != policy.identity.RequestID {
		return zero, kernel.ErrConflict
	}
	input := WorkflowStageInput{Job: workflow.LeasedJob{WorkspaceID: output.WorkspaceID, VideoTaskID: output.TaskID, RequestID: output.RequestID, RunID: output.RunID, WorkflowType: "marketing_video"}, Command: workflow.ExecutionCommand{RepairID: g.cfg.RepairID, ProjectID: output.ProjectID}}
	scope, e := g.readRepairScope(ctx, tx, input)
	if e != nil {
		return zero, e
	}
	if scope.origin.SourceTaskID != budget.VideoTaskID || scope.authority.UnitID != budget.BaseUnitID || policy.revision != scope.command.Run.ProjectRevision {
		return zero, kernel.ErrConflict
	}
	capability := map[string]string{"keyframe": "image.generate", "video": "video.image_to_video"}[output.Kind]
	if capability == "" || line.CapabilityCode != capability {
		return zero, kernel.ErrConflict
	}
	// Validate this output's current measurement independently of the old
	// Credits quantity inherited from its exact original completion below.
	usage, e := m1OutputUsage(ctx, tx, output)
	if e != nil {
		return zero, e
	}
	measured, e := metering.Quantity(line.CapabilityCode, line.Unit, metering.Facts{Outputs: 1, DurationMS: usage.VideoSeconds * 1000})
	if e != nil || measured != quantity {
		return zero, kernel.ErrConflict
	}
	stages := billingstore.New(tx)
	authorization, found, e := stages.ReadPlatformRepairStage(ctx, output.WorkspaceID, g.cfg.RepairID, capability)
	if e != nil {
		return zero, e
	}
	if !found || authorization.SourceTaskID != scope.origin.SourceTaskID || authorization.SourceDigest != scope.origin.ScopeDigest || authorization.UnitID != budget.BaseUnitID || authorization.LineKey != line.Key || authorization.RepairScopeID != budget.ID {
		return zero, kernel.ErrConflict
	}
	original, found, e := stages.ReadSettlementAction(ctx, output.WorkspaceID, authorization.OriginalActionID)
	if e != nil {
		return zero, e
	}
	if !found || original.UnitID != authorization.UnitID || original.LineKey != authorization.LineKey || original.Fact.Kind != "complete" || original.MeteredQuantity == "" || original.MeteredQuantity == "0" || original.Fact.OutputID != authorization.SourceOutputID || original.Fact.LogicalUnitID != authorization.LogicalUnitID || original.Fact.RepairScopeID != authorization.RepairScopeID || original.Fact.Quantity != authorization.Quantity || original.Fact.ProofID != original.ActionID || original.Fact.OutputDigest == "" {
		return zero, kernel.ErrConflict
	}
	auth, found, e := stages.ReadSettlementAction(ctx, output.WorkspaceID, authorization.ID)
	if e != nil {
		return zero, e
	}
	if !found || auth.UnitID != authorization.UnitID || auth.LineKey != authorization.LineKey || auth.Fact.Kind != "repair" || auth.Fact.OriginalActionID != original.ActionID || auth.Fact.RepairScopeID != authorization.RepairScopeID {
		return zero, kernel.ErrConflict
	}
	creates := creationstore.New(tx, creationstore.References{})
	materialized, found, e := creates.FindRepairMaterialization(ctx, output.WorkspaceID, g.cfg.RepairID)
	if e != nil {
		return zero, e
	}
	if !found || materialized.TaskID != output.TaskID || materialized.RequestID != output.RequestID || materialized.ProjectID != output.ProjectID || materialized.RunID != output.RunID || materialized.SourceDocumentID != scope.document.ID || materialized.SourceRevision != scope.document.Revision || materialized.SourceDigest != scope.document.Digest || output.ItemKey != scope.document.Content.Shots[0].ID {
		return zero, kernel.ErrConflict
	}
	actual, found, e := filevaultstore.NewGeneratedStore(tx).FindGenerated(ctx, output.WorkspaceID, output.FileVersionID)
	if e != nil {
		return zero, e
	}
	if !found || actual.FileID != output.FileID || actual.SHA256 != output.Digest || actual.ByteSize != output.ByteSize || actual.Media.Width != output.Width || actual.Media.Height != output.Height || actual.Media.ContentType != output.ContentType || int64(actual.Media.DurationSeconds*1000+0.5) != output.DurationMS {
		return zero, kernel.ErrConflict
	}
	aiStore := aistore.New(tx)
	origin, e := aiStore.ControlOrigin(ctx, output.WorkspaceID, output.AttemptID)
	if e != nil {
		return zero, e
	}
	if origin.Attempt.JobID != output.JobID || origin.Attempt.RunID != output.RunID || origin.Attempt.Selection.CapabilityCode != capability {
		return zero, kernel.ErrConflict
	}
	if _, _, e = g.controlAuthority(ctx, tx, origin); e != nil {
		return zero, e
	}
	used, found, e := aiStore.FindRepairExecutionConsumption(ctx, output.WorkspaceID, output.AttemptID)
	if e != nil {
		return zero, e
	}
	if !found || used.AuthorityID != g.cfg.RepairID || used.CapabilityCode != capability {
		return zero, kernel.ErrConflict
	}
	ticket, found, e := aiStore.LoadExecutionTicket(ctx, output.WorkspaceID, output.AttemptID)
	if e != nil {
		return zero, e
	}
	if !found || ticket.ItemKey != g.cfg.RepairID || ticket.Reference != g.cfg.Budget.Reference || ticket.AdmittedAt.IsZero() || ticket.CancelRequested || ticket.BusinessTimedOut {
		return zero, kernel.ErrConflict
	}
	frameFile, e := filevaultstore.ReadyVersion(ctx, tx, output.WorkspaceID, materialized.FrameVersionID)
	if e != nil {
		return zero, e
	}
	if frameFile.SHA256 != materialized.FrameSHA256 {
		return zero, kernel.ErrConflict
	}
	if output.Kind == "video" {
		usage, found, e := aiStore.FindNativeUsage(ctx, output.WorkspaceID, output.AttemptID)
		if e != nil {
			return zero, e
		}
		if !found || usage.VideoCount != 1 || usage.ResolutionTier != 720 {
			return zero, kernel.ErrConflict
		}
		// This is the proof of an already generated replacement, never a new
		// request plan. Preserve the original native duration and quantity.
		seconds, e := m1FrozenTimelineSeconds(scope.document.Content, scope.document.Content.Shots[0])
		if e != nil || usage.VideoSeconds != int64(seconds) {
			return zero, kernel.ErrConflict
		}
		if _, e = m1NativeResolution(line.TierSpec); e != nil {
			return zero, e
		}
		shot := scope.document.Content.Shots[0]
		start, e := m1ParseMS(shot.StartMs)
		if e != nil {
			return zero, e
		}
		end, e := m1ParseMS(shot.EndMs)
		if e != nil {
			return zero, e
		}
		if output.DurationMS < end-start || output.DurationMS > usage.VideoSeconds*1000+1000 {
			return zero, kernel.ErrConflict
		}
	}
	if e = repairMaterializedOutput(materialized, frameFile.FileID, output, origin.Attempt.Metadata); e != nil {
		return zero, e
	}
	// Refresh licenses using the current time after any wallet/control wait. No
	// source lock is acquired here; taskPolicy already holds the project gate.
	if e = g.assets.RequireProjectLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, g.creation)), output.WorkspaceID, output.ProjectID, g.cfg.Clock()); e != nil {
		return zero, m1Suspension(e)
	}
	if e = requireRequestReferenceLicenses(ctx, tx, g.creation, output.WorkspaceID, policy.request, g.cfg.Clock()); e != nil {
		return zero, m1Suspension(e)
	}
	if e = requireFrozenStoryboardLicenses(ctx, tx, g.creation, output.WorkspaceID, policy.request, scope.document, g.cfg.Clock()); e != nil {
		return zero, m1Suspension(e)
	}
	if e = assets.RequireReferenceLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, g.creation)), output.WorkspaceID, materialized.Content.LicenseRegion, storyboardLicenseReferences(materialized.Content), g.cfg.Clock()); e != nil {
		return zero, m1Suspension(e)
	}
	return billing.SettlementFact{Kind: "complete", Reason: "quality_repair", LogicalUnitID: authorization.LogicalUnitID, OutputID: output.ID, OutputDigest: output.Digest, Quantity: authorization.Quantity, OriginalActionID: authorization.OriginalActionID, AuthorizationID: authorization.ID, PolicyVersion: billing.M1SettlementPolicy, ProofID: proof, RepairScopeID: authorization.RepairScopeID}, nil
}

func repairMaterializedOutput(m creation.RepairFrameMaterialization, frameFileID string, output creation.StageOutput, metadata ai.AttemptMetadata) error {
	switch output.Kind {
	case "keyframe":
		if m.FrameOutputID != output.ID || m.FrameVersionID != output.FileVersionID || m.FrameSHA256 != output.Digest {
			return kernel.ErrConflict
		}
	case "video":
		references, found, e := ai.ReferencePolicyFromMetadata(metadata)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrConflict
		}
		count := 0
		for _, binding := range references.Bindings {
			if binding.Role == "first_frame" {
				if binding.Kind != "file" || binding.EntityID != frameFileID || binding.MediaKind != "image" || binding.VersionID != m.FrameVersionID || binding.FileVersionID != m.FrameVersionID || binding.Digest != m.FrameSHA256 {
					return kernel.ErrConflict
				}
				count++
			}
		}
		if count != 1 {
			return kernel.ErrConflict
		}
	default:
		return kernel.ErrConflict
	}
	return nil
}

func zeroRepairSettlement(r billing.SettlementReceipt) bool {
	return r.Charged == 0 && r.Released == 0 && r.Returned == 0 && r.WaivedCredits == 0 && r.MeteredQuantity == "0" && r.ChargeLedgerID == "" && r.ReleaseLedgerID == "" && r.ReturnLedgerID == ""
}
