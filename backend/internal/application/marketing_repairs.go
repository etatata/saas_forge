package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"strconv"

	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	identitystore "dianying.local/backend/internal/identity/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediaperms "dianying.local/backend/internal/media/permissions"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/ops"
	opsstore "dianying.local/backend/internal/ops/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

type RepairTransactions interface {
	WithFreshAdminTx(context.Context, identity.Session, string, func(*sql.Tx, string) error) error
}

// MarketingRepairs prepares responsibility and new task lineage. It does not
// enqueue generation, grant native calls or expose private request plaintext.
type MarketingRepairs struct {
	txs           RepairTransactions
	projects      *Service
	qualityPolicy string
}

func NewMarketingRepairs(t RepairTransactions, p *Service, qualityPolicy string) *MarketingRepairs {
	return &MarketingRepairs{t, p, qualityPolicy}
}
func (s *MarketingRepairs) Prepare(ctx context.Context, session identity.Session, in ops.PlatformRepairInput) (ops.PlatformRepairReceipt, error) {
	return s.prepare(ctx, session, in, nil)
}

func (s *MarketingRepairs) prepare(ctx context.Context, session identity.Session, in ops.PlatformRepairInput, after func(context.Context, *sql.Tx, ops.PlatformRepairReceipt) error) (ops.PlatformRepairReceipt, error) {
	var out ops.PlatformRepairReceipt
	if !s.configured() {
		return out, creation.ErrUnavailable
	}
	e := s.txs.WithFreshAdminTx(ctx, session, mediaperms.ContentReview, func(tx *sql.Tx, actor string) error {
		return s.prepareTx(ctx, tx, actor, in, &out, nil, after)
	})
	if e != nil {
		return ops.PlatformRepairReceipt{}, e
	}
	return out, nil
}

func (s *MarketingRepairs) configured() bool {
	return s != nil && s.txs != nil && s.projects != nil && s.projects.creation != nil && s.projects.billing != nil && s.projects.assets != nil && s.qualityPolicy != ""
}

func (s *MarketingRepairs) prepareTx(ctx context.Context, tx *sql.Tx, actor string, in ops.PlatformRepairInput, out *ops.PlatformRepairReceipt, before func(context.Context, *sql.Tx) error, after func(context.Context, *sql.Tx, ops.PlatformRepairReceipt) error) error {
	// Immutable identity reads precede locks; original merchant authorization is
	// rechecked even though the initiating operational actor is an administrator.
	version, found, e := mediastore.New(tx).FindWorkVersion(ctx, in.WorkspaceID, in.SourceWorkVersionID)
	if e != nil {
		return e
	}
	if !found {
		return kernel.ErrNotFound
	}
	creates := creationstore.New(tx, creationstore.References{})
	task, e := creates.ReadTaskOutcome(ctx, in.WorkspaceID, version.TaskID)
	if e != nil {
		return e
	}
	id := creation.RequestExecutionIdentity{WorkspaceID: in.WorkspaceID, ProjectID: version.ProjectID, TaskID: version.TaskID, RequestID: version.RequestID, WorkflowType: "marketing_video"}
	origin, found, e := creates.ReadExecutionRequestOrigin(ctx, id)
	if e != nil {
		return e
	}
	if !found {
		return kernel.ErrNotFound
	}
	allowed, e := identity.LockMerchantExecutionActor(ctx, identitystore.New(tx), origin.ActorID)
	if e != nil {
		return e
	}
	if !allowed {
		return kernel.ErrForbidden
	}
	allowed, e = workspace.LockExecutionMember(ctx, workspacestore.New(tx), origin.ActorID, in.WorkspaceID)
	if e != nil {
		return e
	}
	if !allowed {
		return kernel.ErrForbidden
	}
	if e = workspace.RequireUnrestricted(ctx, workspacestore.New(tx), in.WorkspaceID); e != nil {
		return e
	}
	_, revision, e := s.projects.creation.LoadProject(ctx, creates, in.WorkspaceID, version.ProjectID, true)
	if e != nil {
		return e
	}
	if e = s.projects.assets.RequireProjectLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, s.projects.creation)), in.WorkspaceID, version.ProjectID, s.projects.now()); e != nil {
		return e
	}
	budget, found, e := billingstore.New(tx).ReadMarketingBudget(ctx, in.WorkspaceID, version.TaskID, false)
	if e != nil {
		return e
	}
	if !found || budget.ProjectID != version.ProjectID {
		return kernel.ErrConflict
	}
	// Source media/task locks are taken only after the wallet, so later normal
	// settlement calls merely reacquire this transaction's already held lock.
	if e = billingstore.New(tx).LockWallet(ctx, in.WorkspaceID); e != nil {
		return e
	}
	if before != nil {
		if e := before(ctx, tx); e != nil {
			return e
		}
	}
	request, e := s.projects.requestPolicySourceTx(ctx, tx, id, true)
	if e != nil {
		return e
	}
	opstore := opsstore.New(tx)
	verify := func(ctx context.Context) (ops.PlatformRepairSource, error) {
		return s.source(ctx, tx, in, version, task, budget, request)
	}
	*out, e = ops.PreparePlatformRepairTx(ctx, opstore, actor, in, verify, func(ctx context.Context, r ops.PlatformRepairRequest) (ops.PlatformRepairEffect, error) {
		effect := ops.PlatformRepairEffect{Stages: []ops.PlatformRepairStageEffect{}}
		for _, stage := range r.Source.Stages {
			action := m1InternalID(r.ID, "quality-repair", stage.CapabilityCode)
			quote, e := billingstore.New(tx).GenerationQuoteID(ctx, in.WorkspaceID, stage.UnitID)
			if e != nil {
				return effect, e
			}
			receipt, e := s.projects.billing.ApplySettlementTx(ctx, billingstore.New(tx), in.WorkspaceID, quote, stage.LineKey, action, action, func(ctx context.Context, wid, unit, key, proof string) (billing.SettlementFact, error) {
				persisted, e := opstore.FindPlatformRepairRequest(ctx, wid, r.ID)
				if e != nil {
					return billing.SettlementFact{}, e
				}
				if !reflect.DeepEqual(persisted, r) || unit != stage.UnitID || key != stage.LineKey || proof != action {
					return billing.SettlementFact{}, kernel.ErrConflict
				}
				return billing.SettlementFact{Kind: "repair", Reason: "objective_defect", OriginalActionID: stage.OriginalActionID, RepairScopeID: stage.RepairScopeID, PolicyVersion: billing.M1SettlementPolicy, ProofID: proof}, nil
			})
			if e != nil {
				return effect, e
			}
			if receipt.Charged != 0 || receipt.Released != 0 || receipt.Returned != 0 || receipt.WaivedCredits != 0 {
				return effect, kernel.ErrConflict
			}
			if e = billingstore.New(tx).InsertPlatformRepairStage(ctx, billing.PlatformRepairStageAuthorization{ID: action, WorkspaceID: in.WorkspaceID, RequestID: r.ID, SourceTaskID: r.Source.TaskID, SourceOutputID: stage.SourceOutputID, OriginalActionID: stage.OriginalActionID, CapabilityCode: stage.CapabilityCode, UnitID: stage.UnitID, LineKey: stage.LineKey, LogicalUnitID: stage.LogicalUnitID, RepairScopeID: stage.RepairScopeID, Quantity: stage.Quantity, SourceDigest: r.Source.ScopeDigest}); e != nil {
				return effect, e
			}
			effect.Stages = append(effect.Stages, ops.PlatformRepairStageEffect{PlatformRepairStage: stage, ActionID: action})
		}
		child, e := s.projects.creation.CloneRepairTaskTx(ctx, creates, creation.RepairTaskAuthority{ID: r.ID, WorkspaceID: in.WorkspaceID, ProjectID: r.Source.ProjectID, SourceTaskID: r.Source.TaskID, SourceRequestID: r.Source.RequestID, SourceWorkVersionID: in.SourceWorkVersionID, QualityEventID: in.QualityEventID, ScopeDigest: r.Source.ScopeDigest, ProjectRevision: strconv.FormatInt(revision, 10)})
		if e != nil {
			return effect, e
		}
		effect.TaskID = child.TaskID
		effect.RequestID = child.RequestID
		effect.InputDigest = child.InputDigest
		return effect, nil
	})
	if e == nil && after != nil {
		if e = after(ctx, tx, *out); e != nil {
			return e
		}
		// Execution setup can wait for the original unit or a task scope.
		// Recheck source gates with a fresh clock after those waits, before
		// committing either the responsibility authorization or the new run.
		if e = s.projects.assets.RequireProjectLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, s.projects.creation)), in.WorkspaceID, version.ProjectID, s.projects.now()); e != nil {
			return e
		}
		request, e = s.projects.requestPolicySourceTx(ctx, tx, id, true)
		if e != nil {
			return e
		}
		current, e := verify(ctx)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(current, out.Request.Source) {
			return kernel.ErrConflict
		}
	}
	return e
}

func (s *MarketingRepairs) source(ctx context.Context, tx *sql.Tx, in ops.PlatformRepairInput, v media.WorkVersion, t creation.TaskOutcome, b billing.MarketingBudget, request creation.InputContent) (ops.PlatformRepairSource, error) {
	var empty ops.PlatformRepairSource
	creates := creationstore.New(tx, creationstore.References{})
	files := mediastore.New(tx)
	axes, e := media.ReadVersionAxesTx(ctx, files, in.WorkspaceID, v.ID)
	if e != nil {
		return empty, e
	}
	if !eligibleProductRepairQuality(axes, in.QualityEventID, s.qualityPolicy) || t.Status != "succeeded" || t.Kind != "single" || t.ProjectID != v.ProjectID || t.RequestID != v.RequestID {
		return empty, kernel.ErrConflict
	}
	scope, found, e := creates.FindExecutionScope(ctx, in.WorkspaceID, t.ScopeID)
	if e != nil {
		return empty, e
	}
	if !found || scope.Phase != "production" || scope.RunID != v.RunID {
		return empty, kernel.ErrConflict
	}
	final, found, e := creates.FindFinalTaskOutput(ctx, in.WorkspaceID, t.ScopeID, t.Cycle)
	if e != nil {
		return empty, e
	}
	if !found || final.WorkVersionID != v.ID {
		return empty, kernel.ErrConflict
	}
	jobs := workflowstore.New(tx)
	graph, e := jobs.ReadDAG(ctx, in.WorkspaceID, v.GraphID)
	if e != nil {
		return empty, e
	}
	if graph.RootJobID != scope.RootJobID {
		return empty, kernel.ErrConflict
	}
	// This reads an original completed command association, never a lease proof.
	command, e := jobs.ReadExecutionCommand(ctx, workflow.LeasedJob{WorkspaceID: in.WorkspaceID, VideoTaskID: t.TaskID, RunID: scope.RunID, JobID: scope.RootJobID, RequestID: t.RequestID, WorkflowType: "marketing_video", Kind: scope.CommandKind})
	if e != nil {
		return empty, e
	}
	doc, e := m1FrozenDocument(command.Storyboard)
	if e != nil {
		return empty, e
	}
	if len(doc.Content.Shots) != 1 || doc.Content.Shots[0].KeyframeVersionID == nil {
		return empty, kernel.ErrConflict
	}
	if e = requireFrozenStoryboardLicenses(ctx, tx, s.projects.creation, in.WorkspaceID, request, doc, s.projects.now()); e != nil {
		return empty, e
	}
	binding, found, e := files.FindCompositionBinding(ctx, in.WorkspaceID, v.ID)
	if e != nil {
		return empty, e
	}
	if !found {
		return empty, kernel.ErrConflict
	}
	var manifest media.CompositionManifest
	if json.Unmarshal(binding.Manifest, &manifest) != nil || len(manifest.Shots) != 1 {
		return empty, kernel.ErrConflict
	}
	published, e := creates.ListTaskStageOutputs(ctx, in.WorkspaceID, t.TaskID)
	if e != nil {
		return empty, e
	}
	selected := map[string]creationstore.PublishedStageOutput{}
	for _, p := range published {
		o := p.Output
		if o.ItemKey != doc.Content.Shots[0].ID {
			continue
		}
		capability := ""
		if o.Kind == "keyframe" && o.FileVersionID == *doc.Content.Shots[0].KeyframeVersionID {
			capability = "image.generate"
		}
		if o.Kind == "video" && o.RunID == v.RunID && o.FileVersionID == manifest.Shots[0].File.VersionID && o.Digest == manifest.Shots[0].File.SHA256 {
			capability = "video.image_to_video"
		}
		if capability != "" {
			if _, exists := selected[capability]; exists {
				return empty, kernel.ErrConflict
			}
			selected[capability] = p
		}
	}
	out := ops.PlatformRepairSource{ProjectID: v.ProjectID, TaskID: t.TaskID, RequestID: t.RequestID, FileID: axes.Output.File.FileID, FileVersionID: axes.Output.File.VersionID, FileSHA256: axes.Output.File.SHA256, DocumentDigest: doc.Digest, QualityPolicy: s.qualityPolicy, Stages: []ops.PlatformRepairStage{}}
	for _, capability := range []string{"image.generate", "video.image_to_video"} {
		p, found := selected[capability]
		if !found {
			return empty, kernel.ErrConflict
		}
		line, e := m1StageLine(b.Lines, capability)
		if e != nil {
			return empty, e
		}
		original, found, e := billingstore.New(tx).ReadSettlementAction(ctx, in.WorkspaceID, p.ResultID)
		if e != nil {
			return empty, e
		}
		if !found || original.UnitID != b.BaseUnitID || original.LineKey != line.Key || original.Fact.Kind != "complete" || original.Fact.OutputID != p.Output.ID || original.Fact.OutputDigest != p.Output.Digest || original.Fact.RepairScopeID != b.ID || original.Fact.LogicalUnitID == "" {
			return empty, kernel.ErrConflict
		}
		if out.CreatorID == "" {
			out.CreatorID = p.Output.CreatorID
		}
		if out.CreatorID != p.Output.CreatorID {
			return empty, kernel.ErrConflict
		}
		out.Stages = append(out.Stages, ops.PlatformRepairStage{CapabilityCode: capability, SourceOutputID: p.Output.ID, OriginalActionID: original.ActionID, UnitID: original.UnitID, LineKey: original.LineKey, LogicalUnitID: original.Fact.LogicalUnitID, RepairScopeID: original.Fact.RepairScopeID, Quantity: original.Fact.Quantity, OutputDigest: original.Fact.OutputDigest})
	}
	// Wallet, business and media waits are over. Recheck the original request's
	// exact product/profile/file rights too; storyboard references are a subset.
	if e = requireRequestReferenceLicenses(ctx, tx, s.projects.creation, in.WorkspaceID, request, s.projects.now()); e != nil {
		return empty, e
	}
	if e = s.projects.assets.RequireProjectLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, s.projects.creation)), in.WorkspaceID, v.ProjectID, s.projects.now()); e != nil {
		return empty, e
	}
	out.ScopeDigest = m1Digest(out)
	return out, nil
}
