package application

import (
	"context"
	"database/sql"
	"encoding/json"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/billing/metering"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/facts"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// M1RepairNativePlan is explicit operational authorization against the original
// cumulative native budget. It grants neither a new budget nor provider I/O.
type M1RepairNativePlan struct {
	Budget                        ai.ExecutionBudgetPolicy
	Models                        map[string]M1ModelLimit
	ExpectedCalls, ExpectedMicros int64
}

// Keep the normal and covered-run profile encoding identical. A repair's new
// child profile never replaces the immutable profile on its parent budget.
func m1ExecutionProfile(workspace, task string, models map[string]M1ModelLimit) string {
	return m1Digest(struct {
		Workspace, Task string
		Models          map[string]M1ModelLimit
	}{workspace, task, models})
}

func validateM1ModelLimits(models map[string]M1ModelLimit, limit int64) error {
	if len(models) != 3 {
		return kernel.ErrInvalid
	}
	for _, capability := range []string{"script.generate", "image.generate", "video.image_to_video"} {
		bound, ok := models[capability]
		if !ok || bound.Model != map[string]string{"script.generate": "qwen-plus-2025-12-01", "image.generate": "qwen-image-2.0-2026-03-03", "video.image_to_video": "wan2.7-i2v-2026-04-25"}[capability] || len(bound.SpecDigest) != 64 {
			return kernel.ErrInvalid
		}
		if capability == "video.image_to_video" {
			if bound.PerSecondMicros < 600000 || bound.PerSecondMicros > limit/15 || bound.MaxRequestMicros != 0 {
				return kernel.ErrInvalid
			}
		} else if bound.MaxRequestMicros < 200000 || bound.MaxRequestMicros > limit || bound.PerSecondMicros != 0 {
			return kernel.ErrInvalid
		}
	}
	return nil
}

// The fresh-admin wrapper has already locked the original actor, workspace,
// project, wallet and exact completed source. Its final source recheck runs
// again after this callback and the parent native budget lock.
func (s *MarketingRepairs) authorizeNative(ctx context.Context, tx *sql.Tx, execution MarketingRepairExecution, plan M1RepairNativePlan) error {
	p := plan.Budget
	if p.Provider != "bailian" || p.AccountRef != "bailian-m1-cn-beijing" || p.Region != "cn-beijing" || p.ProfileDigest == "" {
		return kernel.ErrInvalid
	}
	if e := validateM1ModelLimits(plan.Models, p.LimitMicros); e != nil {
		return e
	}
	r := execution.Receipt.Request
	command, found, e := workflowstore.New(tx).FindPlatformRepairRun(ctx, r.Input.WorkspaceID, r.ID)
	if e != nil {
		return e
	}
	if !found || command.Run.ID != execution.Run.ID || command.SourceDocumentDigest != r.Source.DocumentDigest {
		return kernel.ErrConflict
	}
	doc, e := m1FrozenDocument(command.Snapshot)
	if e != nil {
		return e
	}
	if len(doc.Content.Shots) != 1 {
		return kernel.ErrConflict
	}
	b, found, e := billingstore.New(tx).ReadMarketingBudget(ctx, r.Input.WorkspaceID, r.Source.TaskID, false)
	if e != nil {
		return e
	}
	if !found || b.BaseUnitID != execution.Run.UnitID || b.ProjectID != r.Source.ProjectID {
		return kernel.ErrConflict
	}
	var frozen marketingQuoteScope
	if json.Unmarshal(b.SourceScope, &frozen) != nil || frozen.Kind != "marketing_total" || catalog.ValidateMarketingPlan(frozen.Summary.Plan) != nil {
		return kernel.ErrConflict
	}
	a := ai.RepairExecutionAuthority{ID: r.ID, WorkspaceID: r.Input.WorkspaceID, TaskID: execution.Run.VideoTaskID, RequestID: execution.Run.RequestID, RunID: execution.Run.ID, UnitID: b.BaseUnitID, Reference: p.Reference, ProfileDigest: m1ExecutionProfile(r.Input.WorkspaceID, execution.Run.VideoTaskID, plan.Models), SourceDigest: r.Source.ScopeDigest, CompilerRule: command.CompilerRule, ExpectedCalls: plan.ExpectedCalls, ExpectedMicros: plan.ExpectedMicros}
	store := aistore.New(tx)
	saved, replay, e := store.FindRepairExecutionAuthority(ctx, a.WorkspaceID, a.ID)
	if e != nil {
		return e
	}
	if replay && len(saved.Stages) != 2 {
		return kernel.ErrConflict
	}
	reader := catalogreadmodel.New(tx)
	for n, capability := range []string{"image.generate", "video.image_to_video"} {
		line, e := m1StageLine(b.Lines, capability)
		if e != nil {
			return e
		}
		if e = metering.ValidateUnit(line.CapabilityCode, line.Unit); e != nil {
			return e
		}
		var source facts.ExecutionConstraintSource
		if replay {
			if saved.Stages[n].Selection.CapabilityCode != capability {
				return kernel.ErrConflict
			}
			source, e = reader.ReadFrozenExecutionSource(ctx, facts.ExecutionSelection(saved.Stages[n].Selection), saved.Stages[n].VerificationID)
		} else {
			source, e = reader.ReadNewExecutionSource(ctx, line.CapabilityVersionID, line.TierVersionID, p.Provider, p.AccountRef, p.Region)
		}
		if e != nil {
			return e
		}
		snap, e := catalog.ResolveExecutionSnapshot(source)
		if e != nil {
			return e
		}
		if e = reader.CheckExecutionStatus(ctx, snap.Selection, frozen.Summary.SkillVersionID); e != nil {
			return e
		}
		if e = reader.CheckExecutionPriceStatus(ctx, line.PriceVersionID, snap.Selection.TierID); e != nil {
			return e
		}
		stage := map[string]string{"image.generate": "keyframe", "video.image_to_video": "video"}[capability]
		if e = catalog.ValidateExecutionPlan(frozen.Summary.Plan, stage, snap.Constraints, line.TierSpec); e != nil {
			return e
		}
		bound := plan.Models[capability]
		if bound.Model != snap.Selection.Model || bound.SpecDigest != m1SpecDigest(line.TierSpec) {
			return kernel.ErrConflict
		}
		cost := bound.MaxRequestMicros
		if capability == "video.image_to_video" {
			seconds, e := m1RequestVideoSeconds(doc.Content, doc.Content.Shots[0])
			if replay {
				seconds, e = m1FrozenTimelineSeconds(doc.Content, doc.Content.Shots[0])
			}
			if e != nil {
				return e
			}
			if !replay {
				if e = catalog.ValidateVideoSeconds(snap.Constraints, seconds); e != nil {
					return e
				}
			}
			cost = int64(seconds) * bound.PerSecondMicros
		}
		grant := ai.RepairExecutionStage{Selection: ai.AttemptSelection(snap.Selection), VerificationID: snap.VerificationID, ConstraintSourceDigest: snap.Digest, MaxMicros: cost}
		if replay {
			if saved.Stages[n].ConstraintSourceDigest != "" && saved.Stages[n].ConstraintSourceDigest != snap.Digest {
				return kernel.ErrConflict
			}
			// Resuming an old exact-request grant never changes its proof mode.
			grant.ConstraintSourceDigest = saved.Stages[n].ConstraintSourceDigest
			grant.ConstraintsDigest = saved.Stages[n].ConstraintsDigest
		}
		a.Stages = append(a.Stages, grant)
	}
	return ai.AuthorizeRepairExecutionTx(ctx, store, p, a, func(ctx context.Context, authority ai.RepairExecutionAuthority) error {
		// Verify exact original metered outputs own this budget. Do not acquire
		// attempt locks after the budget: these source identities are immutable.
		outputs, e := creationstore.New(tx, creationstore.References{}).ListTaskStageOutputs(ctx, r.Input.WorkspaceID, r.Source.TaskID)
		if e != nil {
			return e
		}
		if authority.SourceDigest != r.Source.ScopeDigest || len(r.Source.Stages) != 2 {
			return kernel.ErrConflict
		}
		for _, stage := range r.Source.Stages {
			matched := false
			for _, pub := range outputs {
				o := pub.Output
				if o.ID != stage.SourceOutputID {
					continue
				}
				original, exists, e := store.FindAttempt(ctx, r.Input.WorkspaceID, o.JobID, 1)
				if e != nil {
					return e
				}
				if !exists || original.ID != o.AttemptID || original.UnitID != stage.UnitID || original.Selection.CapabilityCode != stage.CapabilityCode {
					return kernel.ErrConflict
				}
				hold, exists, e := store.FindExecutionReservation(ctx, r.Input.WorkspaceID, original.ID)
				if e != nil {
					return e
				}
				if !exists || hold.Reference != authority.Reference || hold.WorkspaceID != authority.WorkspaceID || hold.Micros < 1 || stage.UnitID != authority.UnitID || o.TaskID != r.Source.TaskID || o.Digest != stage.OutputDigest {
					return kernel.ErrConflict
				}
				line, e := m1StageLine(b.Lines, stage.CapabilityCode)
				if e != nil {
					return e
				}
				completed, found, e := billingstore.New(tx).ReadSettlementAction(ctx, r.Input.WorkspaceID, stage.OriginalActionID)
				if e != nil {
					return e
				}
				// A replacement inherits the exact original completion. Current
				// unit policy must never reinterpret an immutable old quantity.
				if !found || completed.ActionID != pub.ResultID || completed.UnitID != b.BaseUnitID || completed.UnitID != stage.UnitID || completed.LineKey != line.Key || completed.LineKey != stage.LineKey || completed.MeteredQuantity == "" || completed.MeteredQuantity == "0" || completed.Fact.Kind != "complete" || completed.Fact.ProofID != pub.ResultID || completed.Fact.OutputID != o.ID || completed.Fact.OutputDigest != o.Digest || completed.Fact.LogicalUnitID != stage.LogicalUnitID || completed.Fact.RepairScopeID != b.ID || completed.Fact.RepairScopeID != stage.RepairScopeID || completed.Fact.Quantity != stage.Quantity {
					return kernel.ErrConflict
				}
				if stage.CapabilityCode == "video.image_to_video" {
					seconds, e := m1RequestVideoSeconds(doc.Content, doc.Content.Shots[0])
					if replay {
						seconds, e = m1FrozenTimelineSeconds(doc.Content, doc.Content.Shots[0])
					}
					if e != nil {
						return e
					}
					usage, found, e := store.FindNativeUsage(ctx, r.Input.WorkspaceID, original.ID)
					if e != nil {
						return e
					}
					if !found || usage.VideoCount != 1 || usage.VideoSeconds != int64(seconds) {
						return kernel.ErrConflict
					}
				}
				matched = true
			}
			if !matched {
				return kernel.ErrConflict
			}
		}
		return nil
	})
}
