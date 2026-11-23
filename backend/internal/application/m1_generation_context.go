package application

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/billing"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/facts"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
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

// Actors are locked before the workspace and project. Member authority for a
// paid action must come from the original confirmation of that billing unit.
func lockM1ExecutionActors(ctx context.Context, tx *sql.Tx, wid, requester, confirmer, feeUnit string) error {
	actors := []string{requester}
	if confirmer != "" && confirmer != requester {
		actors = append(actors, confirmer)
		slices.Sort(actors)
	}
	for _, actor := range actors {
		allowed, err := identity.LockMerchantExecutionActor(ctx, identitystore.New(tx), actor)
		if err != nil {
			return err
		}
		if !allowed {
			return errM1GenerationSuspended
		}
	}
	access := workspacestore.New(tx)
	for _, actor := range actors {
		allowed, err := workspace.LockExecutionMember(ctx, access, actor, wid)
		if errors.Is(err, workspace.ErrNotFound) {
			return errors.Join(errM1GenerationSuspended, err)
		}
		if err != nil {
			return m1Suspension(err)
		}
		if !allowed {
			return errM1GenerationSuspended
		}
	}
	if confirmer != "" {
		_, role, err := workspace.NameAndRole(ctx, access, confirmer, wid, false)
		if err != nil {
			return m1Suspension(err)
		}
		switch role {
		case "owner", "admin":
			return nil
		case "member":
			if feeUnit == "" {
				return nil
			}
			authorized, err := billingstore.New(tx).HasMemberFeeAuthorization(ctx, wid, confirmer, feeUnit)
			if err != nil {
				return err
			}
			if authorized {
				return nil
			}
		}
		return errM1GenerationSuspended
	}
	return nil
}

func (g *m1Generator) gates(ctx context.Context, tx *sql.Tx, in WorkflowStageInput) (m1GenerationScope, error) {
	var out m1GenerationScope
	if in.Job.WorkspaceID != g.cfg.WorkspaceID || in.Job.VideoTaskID != g.cfg.TaskID || in.Job.WorkflowType != "marketing_video" {
		return out, kernel.ErrForbidden
	}
	if in.Command.RepairID != g.cfg.RepairID {
		return out, kernel.ErrForbidden
	}
	creates := creationstore.New(tx, creationstore.References{})
	requestIdentity := creation.RequestExecutionIdentity{WorkspaceID: in.Job.WorkspaceID, ProjectID: in.Command.ProjectID, TaskID: in.Job.VideoTaskID, RequestID: in.Job.RequestID, WorkflowType: in.Job.WorkflowType}
	source, found, e := creates.ReadExecutionRequest(ctx, requestIdentity)
	if e != nil {
		return out, e
	}
	if !found {
		return out, kernel.ErrNotFound
	}
	jobs := workflowstore.New(tx)
	var confirmer, feeUnit string
	var regeneration *billing.MarketingRegeneration
	if g.cfg.RepairID == "" && (in.Job.Kind == workflow.MarketingRegenerationKind || in.Job.Kind == workflow.RegenerationKeyframeKind) {
		record, found, err := loadMarketingRegeneration(ctx, tx, in.Job, in.Command)
		if err != nil {
			return out, err
		}
		if !found || record.TaskID != in.Job.VideoTaskID {
			return out, kernel.ErrConflict
		}
		regeneration, confirmer = &record, record.ActorID
		feeUnit = record.FundingUnitID
	}
	if in.Job.Stage == workflow.TaskWaitRecoveryKind || in.Command.SampleContinuation != nil {
		if g.cfg.RepairID != "" || g.cfg.Controls == nil {
			return out, kernel.ErrForbidden
		}
		command, e := jobs.ReadExecutionCommand(ctx, in.Job)
		if e != nil {
			return out, e
		}
		if command.ProjectID != in.Command.ProjectID {
			return out, kernel.ErrConflict
		}
		switch {
		case command.WaitRecovery != nil:
			confirmer, feeUnit = command.WaitRecovery.ActorID, command.WaitRecovery.UnitID
		case command.SampleContinuation != nil:
			confirmer = command.SampleContinuation.ActorID
		default:
			return out, kernel.ErrConflict
		}
	}
	if e = lockM1ExecutionActors(ctx, tx, in.Job.WorkspaceID, source.ActorID, confirmer, feeUnit); e != nil {
		return out, e
	}
	if e = workspace.RequireUnrestricted(ctx, workspacestore.New(tx), in.Job.WorkspaceID); e != nil {
		return out, m1Suspension(e)
	}
	_, revision, e := g.creation.LoadProject(ctx, creates, in.Job.WorkspaceID, in.Command.ProjectID, true)
	if e != nil {
		return out, e
	}
	if e = g.assets.RequireProjectLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, g.creation)), in.Job.WorkspaceID, in.Command.ProjectID, g.cfg.Clock()); e != nil {
		return out, m1Suspension(e)
	}
	budgetTask := in.Job.VideoTaskID
	var repair *m1RepairScope
	if g.cfg.RepairID != "" {
		r, e := g.readRepairScope(ctx, tx, in)
		if e != nil {
			return out, e
		}
		if r.command.Run.ProjectRevision != revision {
			return out, kernel.ErrConflict
		}
		repair = &r
		closed, e := creates.CurrentTaskControlClosed(ctx, in.Job.WorkspaceID, g.cfg.TaskID)
		if e != nil {
			return out, e
		}
		if closed {
			return out, errM1GenerationSuspended
		}
		budgetTask = r.origin.SourceTaskID
	}
	payments := billingstore.New(tx)
	budget, found, e := payments.ReadMarketingBudget(ctx, in.Job.WorkspaceID, budgetTask, false)
	if e != nil {
		return out, e
	}
	if !found || budget.ProjectID != in.Command.ProjectID {
		return out, kernel.ErrConflict
	}
	if regeneration != nil {
		current, err := creates.ReadTaskOutcome(ctx, in.Job.WorkspaceID, in.Job.VideoTaskID)
		if err != nil {
			return out, err
		}
		if regeneration.BudgetID != budget.ID || current.ScopeID != regeneration.RootJobID {
			return out, errM1GenerationSuspended
		}
	}
	if repair != nil && budget.BaseUnitID != repair.authority.UnitID {
		return out, kernel.ErrConflict
	}
	frozen, e := readFrozenMarketingQuoteScope(budget.SourceScope)
	if e != nil {
		return out, e
	}
	if repair == nil && (in.Job.Kind == "stage_start" || in.Job.Kind == workflow.MarketingRegenerationKind) && budget.SourceRevision != strconv.FormatInt(revision, 10) {
		return out, kernel.ErrConflict
	}
	command, e := workflow.ExecutionCommandTx(ctx, jobs, in.Job)
	if e != nil {
		return out, e
	}
	if command.ProjectID != in.Command.ProjectID {
		return out, kernel.ErrConflict
	}
	if command.RepairID != g.cfg.RepairID {
		return out, kernel.ErrForbidden
	}
	var recovery *m1WaitRecoveryFunding
	var regenerationCharge *billing.QuoteLineSnapshot
	unit := budget.BaseUnitID
	if regeneration != nil && regeneration.FundingUnitID != "" {
		_, line, err := paidRegenerationFunding(ctx, payments, budget, *regeneration)
		if err != nil {
			return out, err
		}
		regenerationCharge = &line
		unit = regeneration.FundingUnitID
	}
	if command.WaitRecovery != nil {
		if confirmer == "" || command.WaitRecovery.ActorID != confirmer {
			return out, kernel.ErrConflict
		}
		funding, e := g.currentWaitRecoveryFunding(ctx, creates, jobs, payments, budget, command, revision)
		if e != nil {
			return out, e
		}
		recovery, unit = &funding, funding.UnitID
	}
	if workflow.IsCompositionJobKind(in.Job.Kind) || repair != nil ||
		(regeneration != nil && regeneration.FundingUnitID != "" && regeneration.Kind == billing.RegenerateScriptAndStoryboard && in.Job.Kind == workflow.RegenerationKeyframeKind) {
		// Local final delivery remains authorized after all metered lines settle.
		if _, e = payments.GenerationQuoteID(ctx, in.Job.WorkspaceID, unit); e != nil {
			return out, e
		}
	} else if e = payments.RequireGenerationAuthority(ctx, in.Job.WorkspaceID, unit); e != nil {
		return out, e
	}
	if command.Node != nil {
		graph, e := workflowstore.New(tx).ReadDAG(ctx, in.Job.WorkspaceID, command.GraphID)
		if e != nil {
			return out, e
		}
		if graph.Scope.ProjectRevision != revision {
			return out, kernel.ErrConflict
		}
	}
	request, e := g.creation.ExecutionRequestInputTx(ctx, creates, requestIdentity)
	if e != nil {
		return out, e
	}
	profile := request.ProductionProfile
	quotedProfile := frozen.Summary.ProductionProfile
	if (profile == nil) != (quotedProfile == nil) || (profile != nil && *profile != *quotedProfile) {
		return out, kernel.ErrConflict
	}
	if request.SamplePolicy != frozen.Summary.Plan.SamplePolicy {
		return out, kernel.ErrConflict
	}
	if e = requireM1ProductionScope(command, request.SamplePolicy, budget.BaseUnitID); e != nil {
		return out, e
	}
	var samplePrefix sampleCompositionProof
	var sampleSource *workflow.SampleContinuationSource
	if c := command.SampleContinuation; c != nil {
		if confirmer == "" || confirmer != c.ActorID || c.Source.ProjectRevision != revision || c.Source.BudgetRevision != budget.Revision {
			return out, kernel.ErrConflict
		}
		if e = requireActiveSampleContinuation(ctx, tx, in.Job, *c, budget); e != nil {
			return out, e
		}
		doc, e := m1FrozenDocument(command.Storyboard)
		if e != nil {
			return out, e
		}
		samplePrefix, e = readSampleContinuationProof(ctx, tx, *c, doc, budget)
		if e != nil {
			return out, e
		}
		sampleSource = &c.Source
	} else if recovery != nil {
		if plan := recoveredSampleProduction(recovery.lineage); plan != nil {
			doc, e := m1FrozenDocument(command.Storyboard)
			if e != nil {
				return out, e
			}
			samplePrefix, e = readWaitRecoverySampleProof(ctx, tx, plan, doc, budget)
			if e != nil {
				return out, e
			}
			sampleSource = plan.Sample
		}
	}
	if workflow.IsCompositionJobKind(in.Job.Kind) {
		if e = requireCurrentSampleReview(ctx, tx, sampleSource); e != nil {
			return out, e
		}
	}
	if e = requireProductionProfileSource(ctx, tx, request, true); e != nil {
		return out, m1Suspension(e)
	}
	if e = requireRequestReferenceLicenses(ctx, tx, g.creation, in.Job.WorkspaceID, request, g.cfg.Clock()); e != nil {
		return out, m1Suspension(e)
	}
	if request.LicenseRegion == nil {
		return out, creation.ErrRequestRegionRequired
	}
	if repair != nil {
		if e = requireFrozenStoryboardLicenses(ctx, tx, g.creation, in.Job.WorkspaceID, request, repair.document, g.cfg.Clock()); e != nil {
			return out, m1Suspension(e)
		}
	}
	if e = workflow.RequireExecutionLeaseTx(ctx, workflowstore.New(tx), in.Job); e != nil {
		return out, e
	}
	out = m1GenerationScope{repair: repair, recovery: recovery, regeneration: regeneration, regenerationCharge: regenerationCharge, samplePrefix: samplePrefix, sampleSource: sampleSource, input: WorkflowStageInput{Job: in.Job, Request: request, Command: command}, creator: source.ActorID, skillVersion: source.SkillVersionID, budget: budget, plan: frozen.Summary.Plan}
	return out, nil
}

func requireActiveSampleContinuation(ctx context.Context, tx *sql.Tx, job workflow.LeasedJob, c workflow.SampleContinuation, budget billing.MarketingBudget) error {
	creates := creationstore.New(tx, creationstore.References{})
	task, err := creates.ReadTaskOutcome(ctx, job.WorkspaceID, job.VideoTaskID)
	if err != nil {
		return err
	}
	original, err := workflowstore.New(tx).ReadDAG(ctx, job.WorkspaceID, c.Source.SampleGraphID)
	if err != nil {
		return err
	}
	if task.ScopeID != original.RootJobID || original.Scope.RunID != job.RunID || (task.Status != "running" && task.Status != "queued") {
		return errM1GenerationSuspended
	}
	closed, err := creates.CurrentTaskControlClosed(ctx, job.WorkspaceID, job.VideoTaskID)
	if err != nil {
		return err
	}
	if closed {
		return errM1GenerationSuspended
	}
	if job.Kind == "video" {
		line, err := m1StageLine(budget.Lines, "video.image_to_video")
		if err != nil {
			return err
		}
		closed, err := billingstore.New(tx).GenerationLineClosed(ctx, job.WorkspaceID, budget.BaseUnitID, line.Key)
		if err != nil {
			return err
		}
		if closed {
			return kernel.ErrConflict
		}
	}
	return nil
}
func (g *m1Generator) prepare(ctx context.Context, in WorkflowStageInput, kind string) (m1GenerationScope, error) {
	var out m1GenerationScope
	if g.cfg.RepairID != "" && kind != "keyframe" && kind != "video" {
		return out, kernel.ErrConflict
	}
	e := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var e error
		out, e = g.gates(ctx, tx, in)
		if e != nil {
			return e
		}
		if out.repair != nil {
			if e = g.repairContent(ctx, tx, &out, kind); e != nil {
				return e
			}
		} else if kind == "keyframe" {
			if e = g.previewContent(ctx, tx, &out); e != nil {
				return e
			}
		}
		if out.repair == nil && kind == "video" {
			if e = g.productionContent(ctx, tx, &out); e != nil {
				return fmt.Errorf("production source: %w", e)
			}
		}
		capability := map[string]string{"script": "script.generate", "keyframe": "image.generate", "video": "video.image_to_video"}[kind]
		if out.recovery != nil {
			node := out.input.Command.Node
			if node == nil || out.recovery.Line.CapabilityCode != capability ||
				!slices.Contains(out.recovery.Terms.Demand.Nodes, workflow.TaskWaitDemandNode{NodeKey: node.Key, ItemKey: out.shot.ID}) {
				return kernel.ErrConflict
			}
			out.line = out.recovery.Line
		} else if out.regenerationCharge != nil && out.regenerationCharge.CapabilityCode == capability {
			out.line = *out.regenerationCharge
		} else {
			out.line, e = m1StageLine(out.budget.Lines, capability)
			if e != nil {
				return e
			}
		}
		creates := creationstore.New(tx, creationstore.References{})
		if cached, found, e := creates.FindStageOutput(ctx, in.Job.WorkspaceID, in.Job.JobID); e != nil {
			return e
		} else if found {
			if cached.Kind != kind || cached.TaskID != in.Job.VideoTaskID || cached.RequestID != in.Job.RequestID {
				return kernel.ErrConflict
			}
			out.cached = &cached
		}
		store := aistore.New(tx)
		a, exists, e := store.FindAttempt(ctx, in.Job.WorkspaceID, in.Job.JobID, 1)
		if e != nil {
			return e
		}

		out.attempt = a
		if exists {
			if external, found, e := store.FindExternal(ctx, a.WorkspaceID, a.ID); e != nil {
				return e
			} else if found {
				out.externalID = external.ExternalID
			}
			_, out.history, e = store.LockSubmission(ctx, a.WorkspaceID, a.ID)
			if e != nil {
				return e
			}
		}
		needsPost := out.cached == nil && out.externalID == "" && len(out.history) == 0
		rule := a.Metadata.CompilationRule
		if !exists {
			if out.repair != nil {
				rule = out.repair.authority.CompilerRule
			} else if out.document.SchemaVersion == 2 && out.document.NativeVideoPlan != nil {
				rule = out.document.NativeVideoPlan.RuleVersion
			} else if kind == "script" {
				rule = creation.ShotCompilerV1
				if profile := out.input.Request.ProductionProfile; profile != nil {
					rule = profile.CompilerRule
				}
			} else if out.previewScriptJob != "" {
				rule, e = g.scriptCompilationRule(ctx, tx, in.Job.WorkspaceID, out.compilerRunID(), out.previewScriptJob)
				if e != nil {
					return e
				}
			} else {
				rule, e = g.runCompilationRule(ctx, tx, in.Job.WorkspaceID, out.compilerRunID())
				if e != nil {
					return e
				}
			}
		}
		if profile := out.input.Request.ProductionProfile; profile != nil && rule != profile.CompilerRule && !(out.document.SchemaVersion == 2 && rule == creation.NativeVideoRuleV1) {
			return kernel.ErrConflict
		}
		if needsPost {
			if e = requireOpenTaskForNativeRequest(ctx, tx, out); e != nil {
				return e
			}
			if out.repair != nil || kind == "video" {
				if e = requireStoryboardNativeVideo(out.budget, out.document); e != nil {
					return fmt.Errorf("native admission: %w", e)
				}
			}
			if !creation.ShotRuleAvailable(rule) {
				return creation.ErrShotRuleUnavailable
			}
			if e = m1CompileScope(&out, rule); e != nil {
				return fmt.Errorf("shot compilation: %w", e)
			}
			if exists && a.Metadata.CompilationDigest != out.compilationDigest {
				return kernel.ErrConflict
			}
			if e = g.bindExecutionConstraints(ctx, tx, &out, exists); e != nil {
				return fmt.Errorf("execution constraints: %w", e)
			}
		}
		if !exists {
			if out.cached != nil {
				return kernel.ErrConflict
			}
			metadata := out.attempt.Metadata
			metadata.CompilationRule = rule
			metadata.CompilationDigest = out.compilationDigest
			metadata.InputDigest = m1Digest(struct {
				Request                              creation.InputContent
				Command                              workflow.ExecutionCommand
				Line, Rule, Compilation, Constraints string
			}{out.input.Request, out.input.Command, out.line.Key, rule, out.compilationDigest, metadata.ExecutionConstraintsDigest})
			a, e = ai.PrepareAttemptTx(ctx, store, ai.AttemptInput{WorkspaceID: in.Job.WorkspaceID, RunID: in.Job.RunID, JobID: in.Job.JobID, UnitID: out.fundingUnit(), Number: 1, Selection: out.attempt.Selection, Metadata: metadata}, g.cfg.Clock())
			if e != nil {
				return e
			}
		}
		if a.Selection.CapabilityCode != capability || a.UnitID != out.fundingUnit() || a.RunID != in.Job.RunID {
			return kernel.ErrConflict
		}
		if bound, ok := g.cfg.Models[capability]; !ok || a.Selection.Model != bound.Model || bound.SpecDigest != m1SpecDigest(out.line.TierSpec) {
			return kernel.ErrForbidden
		}
		out.attempt = a

		return g.prepareControl(ctx, tx, &out, needsPost)
	})
	return out, e
}
func (g *m1Generator) capture(scope m1GenerationScope) (ai.EvidenceCapture, error) {
	cfg := g.cfg.Capture
	cfg.Persist = func(ctx context.Context, in ai.EvidenceInput, r ai.CaptureRecord) error {
		return g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
			store := aistore.New(tx)
			prepared := in.Metadata.TransportState == "prepared"
			if prepared {
				if e := g.checkExecutionConstraints(ctx, tx, scope, in.Direction == ai.EvidenceRequest); e != nil {
					return e
				}
				if in.Direction == ai.EvidenceRequest {
					if !creation.ShotRuleAvailable(scope.attempt.Metadata.CompilationRule) {
						return creation.ErrShotRuleUnavailable
					}
					if scope.compilationDigest == "" || scope.attempt.Metadata.CompilationDigest != scope.compilationDigest || (scope.attempt.Selection.CapabilityCode != "script.generate" && scope.compiled == nil) {
						return kernel.ErrConflict
					}
				}
				if scope.validationSource != "" {
					current, e := g.revalidationScope(ctx, tx, scope.attempt.Selection.CapabilityCode)
					if e != nil {
						return e
					}
					if current.validationSource != scope.validationSource || current.document.Script != scope.document.Script {
						return kernel.ErrConflict
					}
					if scope.validationFrame != nil {
						if current.validationFrame == nil || *current.validationFrame != *scope.validationFrame {
							return kernel.ErrConflict
						}
					}
				} else if _, e := g.gates(ctx, tx, scope.input); e != nil {
					return e
				}
			}
			if prepared && in.Direction == ai.EvidenceRequest && scope.validationSource == "" {
				if e := requireOpenTaskForNativeRequest(ctx, tx, scope); e != nil {
					return e
				}
			}
			if prepared && scope.controlled && in.Direction == ai.EvidenceRetrieval {
				d, e := g.stepControlTx(ctx, tx, g.cfg.Budget, ai.ExecutionControlOperation{ID: in.EventID, WorkspaceID: in.WorkspaceID, AttemptID: in.AttemptID, Kind: "advance"})
				if e != nil {
					return e
				}
				switch d.Action {
				case "wait", "reconcile", "ready_query", "completed":
				default:
					return ai.ErrEvidenceUnavailable
				}
				if d.Action == "completed" && !d.AllowPublish {
					return ai.ErrEvidenceUnavailable
				}
			}
			if prepared && scope.controlled && in.Direction == ai.EvidencePoll {
				d, e := g.stepControlTx(ctx, tx, g.cfg.Budget, ai.ExecutionControlOperation{ID: in.EventID, WorkspaceID: in.WorkspaceID, AttemptID: in.AttemptID, Kind: "query"})
				if e != nil {
					return e
				}
				if d.Action != "query" || d.ExternalID != in.Metadata.ExternalID {
					return ai.ErrEvidenceUnavailable
				}
			}
			if e := ai.RecordCaptureTx(ctx, store, in, r); e != nil {
				return e
			}
			if in.Direction == ai.EvidenceRequest && r.State == "complete" {
				holdMicros, e := g.requestHold(scope, in.Metadata)
				if e != nil {
					return e
				}
				if scope.controlled {
					d, e := g.stepControlTx(ctx, tx, g.cfg.Budget, ai.ExecutionControlOperation{ID: in.EventID, WorkspaceID: in.WorkspaceID, AttemptID: in.AttemptID, Kind: "submit", Micros: holdMicros})
					if e != nil {
						return e
					}
					if d.Action != "submit" {
						return ai.ErrAccountOccupied
					}
				} else {
					if e = ai.ReserveExecutionTx(ctx, store, g.cfg.Budget, ai.ExecutionReservation{WorkspaceID: in.WorkspaceID, AttemptID: in.AttemptID, Reference: g.cfg.Budget.Reference, Micros: holdMicros}); e != nil {
						return e
					}
					permit, e := ai.BeginSubmissionTx(ctx, store, in.WorkspaceID, in.AttemptID, g.cfg.Clock())
					if e != nil {
						return e
					}
					if !permit {
						return ai.ErrSubmissionUnknown
					}
				}
				if e := g.requireControlLineOpen(ctx, tx, scope); e != nil {
					return e
				}
				if e = g.recordM1Cost(ctx, tx, scope, holdMicros, nil); e != nil {
					return e
				}
			}
			return nil
		})
	}
	collector, e := ai.NewEvidenceCollector(cfg)
	if e != nil {
		return nil, e
	}
	return func(ctx context.Context, d ai.EvidenceDirection, m ai.EvidenceMetadata) error {
		return collector.Capture(ctx, ai.EvidenceInput{WorkspaceID: scope.attempt.WorkspaceID, AttemptID: scope.attempt.ID, EventID: kernel.NewID(), Direction: d, ObservedAt: g.cfg.Clock(), Metadata: m})
	}, nil
}

func m1OutputUsage(ctx context.Context, tx *sql.Tx, output creation.StageOutput) (ai.NativeUsage, error) {
	usage, found, e := aistore.New(tx).FindNativeUsage(ctx, output.WorkspaceID, output.AttemptID)
	if e != nil {
		return ai.NativeUsage{}, e
	}
	if !found {
		return ai.NativeUsage{}, kernel.ErrConflict
	}
	return usage.NativeUsage, nil
}
func (g *m1Generator) sourcePolicy(ctx context.Context, tx *sql.Tx, id creation.RequestExecutionIdentity, confirmer, feeUnit string) (m1TaskPolicy, error) {
	var out m1TaskPolicy
	creates := creationstore.New(tx, creationstore.References{})
	source, found, e := creates.ReadExecutionRequest(ctx, id)
	if e != nil {
		return out, e
	}
	if !found {
		return out, kernel.ErrNotFound
	}
	if e = lockM1ExecutionActors(ctx, tx, id.WorkspaceID, source.ActorID, confirmer, feeUnit); e != nil {
		return out, e
	}
	if e = workspace.RequireUnrestricted(ctx, workspacestore.New(tx), id.WorkspaceID); e != nil {
		return out, m1Suspension(e)
	}
	_, revision, e := g.creation.LoadProject(ctx, creates, id.WorkspaceID, id.ProjectID, true)
	if e != nil {
		return out, e
	}
	request, e := g.creation.ExecutionRequestInputTx(ctx, creates, id)
	if e != nil {
		return out, e
	}
	if request.LicenseRegion == nil {
		return out, creation.ErrRequestRegionRequired
	}
	if e = requireRequestReferenceLicenses(ctx, tx, g.creation, id.WorkspaceID, request, g.cfg.Clock()); e != nil {
		return out, m1Suspension(e)
	}
	return m1TaskPolicy{identity: id, creator: source.ActorID, skillVersion: source.SkillVersionID, revision: revision, request: request}, nil
}

func (g *m1Generator) requestHold(scope m1GenerationScope, m ai.EvidenceMetadata) (int64, error) {
	bound, ok := g.cfg.Models[scope.attempt.Selection.CapabilityCode]
	if !ok || bound.Model != scope.attempt.Selection.Model || m.Model != bound.Model || bound.SpecDigest != m1SpecDigest(scope.line.TierSpec) {
		return 0, kernel.ErrForbidden
	}
	if scope.attempt.Selection.CapabilityCode == "video.image_to_video" {
		resolution, e := m1NativeResolution(scope.line.TierSpec)
		if e != nil || m.Resolution != resolution {
			return 0, kernel.ErrForbidden
		}
		seconds, err := m1RequestVideoSeconds(scope.document, scope.shot)
		if err != nil || m.Duration != seconds || bound.PerSecondMicros < 1 || int64(m.Duration) > g.cfg.Budget.LimitMicros/bound.PerSecondMicros {
			return 0, kernel.ErrInvalid
		}
		return int64(m.Duration) * bound.PerSecondMicros, nil
	}
	if scope.attempt.Selection.CapabilityCode == "script.generate" && m.MaxOutputTokens > 4096 {
		return 0, kernel.ErrInvalid
	}
	if scope.attempt.Selection.CapabilityCode == "image.generate" {
		var spec struct{ Width, Height int }
		if json.Unmarshal(scope.line.TierSpec, &spec) != nil || m.ImageWidth != spec.Width || m.ImageHeight != spec.Height {
			return 0, kernel.ErrConflict
		}
	}
	return bound.MaxRequestMicros, nil
}

// Internal financial evidence IDs are deterministic source receipts. They are
// never provider request/task identities or reconciled supplier bills.
func m1InternalID(source, kind, key string) string {
	h := m1Digest([]string{"m1-internal-source-v1", source, kind, key})
	return fmt.Sprintf("%s-%s-%s-%s-%s", h[:8], h[8:12], h[12:16], h[16:20], h[20:32])
}
func (g *m1Generator) recordM1Cost(ctx context.Context, tx *sql.Tx, scope m1GenerationScope, hold int64, usage *ai.NativeUsage) error {
	a := scope.attempt
	evidence := a.ID
	revision := int64(0)
	var facts *billing.NativeCostUsage
	if usage != nil {
		evidence = m1InternalID(a.ID, "native-usage", "estimate")
		revision = 1
		facts = &billing.NativeCostUsage{InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens, ImageCount: usage.ImageCount, VideoSeconds: usage.VideoSeconds, VideoCount: usage.VideoCount}
	}
	estimate, err := billing.EstimateM1NativeCost(a.Selection.CapabilityCode, hold, facts)
	if err != nil {
		return err
	}
	var quantity *string
	if estimate.Quantity != "" {
		quantity = &estimate.Quantity
	}
	command := billing.CostCommand{WorkspaceID: a.WorkspaceID, SourceKind: "ai", SourceID: a.ID, Component: "generation", ActionID: m1InternalID(evidence, "cost", "action"), EvidenceID: evidence, ExpectedRevision: revision, Kind: "observation"}
	_, err = billing.RecordCostTx(ctx, billingstore.New(tx), command, func(ctx context.Context, c billing.CostCommand) (billing.VerifiedCost, error) {
		actual, found, e := aistore.New(tx).FindAttempt(ctx, a.WorkspaceID, a.JobID, a.Number)
		if e != nil {
			return billing.VerifiedCost{}, e
		}
		if !found || actual.ID != a.ID || c != command {
			return billing.VerifiedCost{}, kernel.ErrConflict
		}
		external := ""
		if id, found, e := aistore.New(tx).FindExternal(ctx, a.WorkspaceID, a.ID); e != nil {
			return billing.VerifiedCost{}, e
		} else if found {
			external = id.ExternalID
		}
		return billing.VerifiedCost{Origin: billing.CostOrigin{WorkspaceID: a.WorkspaceID, SourceKind: "ai", SourceID: a.ID, UnitID: a.UnitID, Provider: a.Selection.Provider, AccountRef: a.Selection.AccountRef, Region: a.Selection.Region, RequestKey: a.ProviderRequestKey, Component: "generation", OccurredAt: a.PreparedAt}, CostObservation: billing.CostObservation{Currency: estimate.Currency, State: "unknown", Unit: estimate.Unit, PriceRef: estimate.PriceRef, EvidenceID: evidence, SourceRef: estimate.SourceRef, Estimate: &estimate.Estimate, Quantity: quantity, OccurredAt: a.PreparedAt}, ExternalID: external, PolicyRef: estimate.PolicyRef}, nil
	})
	return err
}

func (g *m1Generator) runCompilationRule(ctx context.Context, tx *sql.Tx, wid, run string) (string, error) {
	root, e := workflowstore.New(tx).StartJob(ctx, wid, run)
	if e != nil {
		return "", e
	}
	return g.scriptCompilationRule(ctx, tx, wid, run, root)
}

func (g *m1Generator) scriptCompilationRule(ctx context.Context, tx *sql.Tx, wid, run, job string) (string, error) {
	script, found, e := aistore.New(tx).FindAttempt(ctx, wid, job, 1)
	if e != nil {
		return "", e
	}
	if !found || script.Selection.CapabilityCode != "script.generate" || script.RunID != run {
		return "", kernel.ErrConflict
	}
	if !creation.ShotRuleAvailable(script.Metadata.CompilationRule) {
		return "", creation.ErrShotRuleUnavailable
	}
	return script.Metadata.CompilationRule, nil
}

func (g *m1Generator) bindExecutionConstraints(ctx context.Context, tx *sql.Tx, s *m1GenerationScope, existing bool) error {
	store := catalogreadmodel.New(tx)
	var source facts.ExecutionConstraintSource
	var e error
	if existing {
		if s.attempt.Metadata.ExecutionVerificationID == "" {
			return catalog.ErrExecutionUnknown
		}
		source, e = store.ReadFrozenExecutionSource(ctx, facts.ExecutionSelection(s.attempt.Selection), s.attempt.Metadata.ExecutionVerificationID)
	} else if s.repair != nil {
		stage, e := repairNativeStage(*s.repair, s.line.CapabilityCode)
		if e != nil {
			return e
		}
		source, e = store.ReadFrozenExecutionSource(ctx, facts.ExecutionSelection(stage.Selection), stage.VerificationID)
	} else {
		source, e = store.ReadExecutionSource(ctx, s.line.CapabilityVersionID, s.line.TierVersionID, g.cfg.Budget.Provider, g.cfg.Budget.AccountRef, g.cfg.Budget.Region)
	}
	if e != nil {
		return e
	}
	snap, e := catalog.ResolveExecutionSnapshot(source)
	if e != nil {
		return e
	}
	if existing && s.attempt.Metadata.ExecutionSourceDigest != "" && s.attempt.Metadata.ExecutionSourceDigest != snap.Digest {
		return kernel.ErrConflict
	}
	bound, ok := g.cfg.Models[s.line.CapabilityCode]
	if !ok || snap.Selection.Model != bound.Model || bound.SpecDigest != m1SpecDigest(s.line.TierSpec) {
		return kernel.ErrForbidden
	}
	stage := map[string]string{"script.generate": "script", "image.generate": "keyframe", "video.image_to_video": "video"}[s.line.CapabilityCode]
	if e = catalog.ValidateExecutionPlan(s.plan, stage, snap.Constraints, s.line.TierSpec); e != nil {
		return e
	}
	p := ai.RequestConstraints{Version: 1, VerificationID: snap.VerificationID, SourceDigest: snap.Digest, Model: snap.Selection.Model}
	if e = g.bindGenerationReferences(ctx, tx, s, snap, existing); e != nil {
		return e
	}
	p.ReferenceDigest = s.attempt.Metadata.ReferenceDigest
	switch stage {
	case "script":
		p.Mode = "text_json"
		p.MaxOutputTokens = 4096
		p.PromptDigest = ai.RequestPromptDigest(s.scriptPrompt)
	case "keyframe":
		if s.compiled == nil {
			return kernel.ErrConflict
		}
		var spec struct{ Width, Height int }
		if json.Unmarshal(s.line.TierSpec, &spec) != nil {
			return kernel.ErrConflict
		}
		p.Mode = "text_image"
		p.Width = spec.Width
		p.Height = spec.Height
		p.PromptDigest = ai.RequestPromptDigest(s.compiled.VisualPrompt)
	case "video":
		if s.compiled == nil {
			return kernel.ErrConflict
		}
		p.Mode = "first_frame_video"
		p.Duration, e = m1RequestVideoSeconds(s.document, s.shot)
		if e != nil {
			return e
		}
		p.Resolution, e = m1NativeResolution(s.line.TierSpec)
		if e != nil {
			return e
		}
		p.PromptDigest = ai.RequestPromptDigest(s.compiled.MotionPrompt)
	default:
		return catalog.ErrExecutionUnsupported
	}
	prompt := s.scriptPrompt
	if stage == "keyframe" {
		prompt = s.compiled.VisualPrompt
	}
	if stage == "video" {
		prompt = s.compiled.MotionPrompt
	}
	if e = catalog.ValidateExecutionInput(snap.Constraints, catalog.ExecutionInput{Mode: p.Mode, PromptBytes: len(prompt), Width: p.Width, Height: p.Height, Seconds: p.Duration, Resolution: p.Resolution, OutputTokens: p.MaxOutputTokens}); e != nil {
		return e
	}
	digest := ai.RequestConstraintsDigest(p)
	if s.repair != nil {
		stage, e := repairNativeStage(*s.repair, s.line.CapabilityCode)
		if e != nil {
			return e
		}
		if stage.Selection != ai.AttemptSelection(snap.Selection) || stage.VerificationID != snap.VerificationID || (stage.ConstraintSourceDigest != "" && stage.ConstraintSourceDigest != snap.Digest) || (stage.ConstraintsDigest != "" && stage.ConstraintsDigest != digest) {
			return kernel.ErrConflict
		}
	}
	if existing && s.attempt.Metadata.ExecutionConstraintsDigest != digest {
		return kernel.ErrConflict
	}
	s.policy = &p
	if !existing {
		s.attempt.Selection = ai.AttemptSelection(snap.Selection)
		s.attempt.Metadata.ExecutionVerificationID = snap.VerificationID
		s.attempt.Metadata.ExecutionConstraintsDigest = digest
		s.attempt.Metadata.ExecutionSourceDigest = snap.Digest
	}
	return nil
}

func (g *m1Generator) checkExecutionConstraints(ctx context.Context, tx *sql.Tx, s m1GenerationScope, submission bool) error {
	store := catalogreadmodel.New(tx)

	if e := store.CheckExecutionStatus(ctx, facts.ExecutionSelection(s.attempt.Selection), s.skillVersion); e != nil {
		return e
	}
	if e := store.CheckExecutionPriceStatus(ctx, s.line.PriceVersionID, s.attempt.Selection.TierID); e != nil {
		return e
	}
	if !submission {
		return nil
	}
	if s.policy == nil || ai.RequestConstraintsDigest(*s.policy) != s.attempt.Metadata.ExecutionConstraintsDigest {
		return catalog.ErrExecutionUnknown
	}
	source, e := store.ReadFrozenExecutionSource(ctx, facts.ExecutionSelection(s.attempt.Selection), s.attempt.Metadata.ExecutionVerificationID)
	if e != nil {
		return e
	}
	snap, e := catalog.ResolveExecutionSnapshot(source)
	if e != nil {
		return e
	}
	if snap.Digest != s.policy.SourceDigest {
		return kernel.ErrConflict
	}
	if s.references == nil || s.policy.ReferenceDigest != s.attempt.Metadata.ReferenceDigest || ai.ReferencePolicyDigest(*s.references) != s.policy.ReferenceDigest {
		return ai.ErrRequestConstraints
	}
	plan, e := g.referencePlan(ctx, tx, s, snap, s.attempt.Metadata.ReferenceRule)
	if e != nil {
		return e
	}
	if plan.Digest != s.attempt.Metadata.ReferenceScopeDigest {
		return kernel.ErrConflict
	}
	return nil
}
