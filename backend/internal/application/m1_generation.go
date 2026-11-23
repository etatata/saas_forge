package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"strconv"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

type M1ModelLimit struct {
	SpecDigest                        string
	Model                             string
	MaxRequestMicros, PerSecondMicros int64
}

type M1GenerationConfig struct {
	Controls                                                                   *ai.ExecutionControlPolicy
	Composition                                                                *media.CompositionRenderConfig
	Models                                                                     map[string]M1ModelLimit
	WorkspaceID                                                                string
	TaskID                                                                     string
	RepairID                                                                   string
	TrackTaskWaits                                                             bool
	Objects                                                                    *filevault.LocalStore
	Validator                                                                  filevault.Validator
	Clock                                                                      kernel.Clock
	BaseURL, APIKey                                                            string
	Client                                                                     *http.Client
	DatabaseTimeout, ScriptTimeout, ImageTimeout, VideoWait, VideoPollInterval time.Duration
	Budget                                                                     ai.ExecutionBudgetPolicy
	Capture                                                                    ai.CaptureConfig
}
type m1Generator struct {
	transactions workflowstore.LeaseTransactions
	creation     *creation.Service
	assets       *assets.Service
	compose      WorkflowStageHandler
	cfg          M1GenerationConfig
}
type m1GenerationScope struct {
	samplePrefix                    sampleCompositionProof
	sampleSource                    *workflow.SampleContinuationSource
	repair                          *m1RepairScope
	recovery                        *m1WaitRecoveryFunding
	regeneration                    *billing.MarketingRegeneration
	regenerationCharge              *billing.QuoteLineSnapshot
	previewScriptJob                string
	previewScriptRun                string
	controlled                      bool
	references                      *ai.ReferencePolicy
	compilationRule                 string
	skillVersion                    string
	policy                          *ai.RequestConstraints
	validationSource                string
	compiled                        *creation.CompiledShot
	scriptPrompt, compilationDigest string
	validationFrame                 *ai.ValidationArtifact
	document                        creation.StoryboardContent
	shot                            creation.StoryboardShot
	externalID                      string
	input                           WorkflowStageInput
	creator                         string
	budget                          billing.MarketingBudget
	plan                            catalog.MarketingPlan
	line                            billing.QuoteLineSnapshot
	attempt                         ai.Attempt
	cached                          *creation.StageOutput
	history                         []ai.SubmissionObservation
}

func (s m1GenerationScope) fundingUnit() string {
	if s.regeneration != nil && s.regeneration.FundingUnitID != "" {
		return s.regeneration.FundingUnitID
	}
	if s.recovery != nil {
		return s.recovery.UnitID
	}
	return s.budget.BaseUnitID
}

func (s m1GenerationScope) compilerRunID() string {
	if s.previewScriptRun != "" {
		return s.previewScriptRun
	}
	if s.recovery != nil {
		origin := s.recovery.lineage[len(s.recovery.lineage)-1].Terms
		if plan := origin.Storyboard; plan != nil && plan.CompilerRunID != "" {
			return plan.CompilerRunID
		}
		return origin.Source.RunID
	}
	return s.input.Job.RunID
}

func newM1Generator(transactions workflowstore.LeaseTransactions, create *creation.Service, asset *assets.Service, cfg M1GenerationConfig) (*m1Generator, error) {
	if transactions == nil || create == nil || !create.ExecutionInputConfigured() || asset == nil || !resourceIDForOutcome(cfg.WorkspaceID, cfg.TaskID) || cfg.Objects == nil || cfg.Validator == nil || cfg.Clock == nil || cfg.Client == nil || cfg.APIKey == "" || cfg.Budget.LimitMicros > 50000000 || cfg.Budget.AccountSlots != 1 || cfg.Budget.Provider != "bailian" || cfg.Budget.AccountRef != "bailian-m1-cn-beijing" || cfg.Budget.Region != "cn-beijing" ||
		cfg.DatabaseTimeout <= 0 || cfg.DatabaseTimeout > time.Minute || cfg.ScriptTimeout <= 0 || cfg.ScriptTimeout > 2*time.Minute || cfg.ImageTimeout <= 0 || cfg.ImageTimeout > 5*time.Minute || cfg.VideoWait <= 0 || cfg.VideoWait > 15*time.Minute || cfg.VideoPollInterval <= 0 || cfg.VideoPollInterval > time.Minute || len(cfg.Capture.Key) != 32 {
		return nil, kernel.ErrInvalid
	}
	if cfg.Controls != nil {
		p := *cfg.Controls
		if ai.ValidateExecutionControlPolicy(p) != nil || p.WorkspaceSlots > cfg.Budget.AccountSlots || p.ExternalWait < max(cfg.ScriptTimeout, cfg.ImageTimeout, cfg.VideoWait) {
			return nil, kernel.ErrInvalid
		}
		cfg.Controls = &p
	}
	if e := validateM1ModelLimits(cfg.Models, cfg.Budget.LimitMicros); e != nil {
		return nil, e
	}
	profileDigest := m1ExecutionProfile(cfg.WorkspaceID, cfg.TaskID, cfg.Models)
	if cfg.RepairID != "" {
		if !resourceIDForOutcome(cfg.RepairID) || cfg.Budget.ProfileDigest == "" || cfg.Controls == nil {
			return nil, kernel.ErrInvalid
		}
	} else {
		if cfg.Budget.ProfileDigest != "" && cfg.Budget.ProfileDigest != profileDigest {
			return nil, kernel.ErrInvalid
		}
		cfg.Budget.ProfileDigest = profileDigest
	}
	cfg.Models = maps.Clone(cfg.Models)
	cfg.Capture.Key = append([]byte(nil), cfg.Capture.Key...)
	// Validate transport and encryption before any attempt is prepared. Actual
	// model selection below always comes from the frozen published catalog.
	if _, e := ai.NewBailianGenerationAdapter(ai.BailianGenerationConfig{BailianConfig: ai.BailianConfig{BaseURL: cfg.BaseURL, APIKey: cfg.APIKey, Model: "qwen-validation", HTTPClient: cfg.Client}, RequestTimeout: cfg.ScriptTimeout}); e != nil {
		return nil, e
	}
	preflight := cfg.Capture
	preflight.Persist = func(context.Context, ai.EvidenceInput, ai.CaptureRecord) error { return nil }
	if _, e := ai.NewEvidenceCollector(preflight); e != nil {
		return nil, e
	}
	g := &m1Generator{transactions: transactions, creation: create, assets: asset, cfg: cfg}
	if cfg.Composition != nil {
		render := *cfg.Composition
		compositionConfig := CompositionStageConfig{Render: render, Clock: cfg.Clock, Plan: g.compositionPlan}
		if cfg.RepairID != "" {
			compositionConfig.AuthorizeSource = g.repairCompositionSource
			compositionConfig.AuthorizePublish = g.lockRepairPublicationSource
		}
		stage, e := NewCompositionStage(transactions, create, cfg.Objects, compositionConfig)
		if e != nil {
			return nil, e
		}
		original := stage.Execute
		stage.Execute = func(ctx context.Context, in WorkflowStageInput) (WorkflowStageResult, error) {
			result, e := original(ctx, in)
			if e != nil {
				return result, e
			}
			if in.Job.Stage == workflow.TaskWaitRecoveryKind || in.Command.SampleContinuation != nil {
				result.AuthorizePublish = func(ctx context.Context, tx *sql.Tx) error {
					return g.authorizeScopedPublication(ctx, tx, in)
				}
			}
			publish := result.Publish
			result.Publish = func(ctx context.Context, tx *sql.Tx, r workflow.JobResult) error {
				if e := publish(ctx, tx, r); e != nil {
					return e
				}
				version, found, e := mediastore.New(tx).FindVersionByOrigin(ctx, r.WorkspaceID, in.Command.GraphID, in.Command.Node.Key)
				if e != nil {
					return e
				}
				if !found {
					return kernel.ErrConflict
				}
				if version.ProductionRange.Purpose == media.SampleProduction {
					if version.NodeKey != workflow.SampleComposeNode || !in.Command.Production.IsSample() ||
						version.ProductionRange != workProductionRange(in.Command.Production) {
						return kernel.ErrConflict
					}
					return nil
				}
				if e = DeclareFinalTaskOutputTx(ctx, tx, r, version.ID); e != nil {
					return e
				}
				if g.cfg.RepairID != "" {
					return g.repairCompositionSource(ctx, tx, in)
				}
				return nil
			}
			return result, nil
		}
		g.compose = stage
	}
	return g, nil
}
func (g *m1Generator) within(ctx context.Context, fn func(context.Context, *sql.Tx) error) error {
	ctx, cancel := context.WithTimeout(ctx, g.cfg.DatabaseTimeout)
	defer cancel()
	return workflowstore.WithinLeaseTx(ctx, g.transactions, func(tx *sql.Tx) error { return fn(ctx, tx) })
}
func (g *m1Generator) script(ctx context.Context, in WorkflowStageInput) (WorkflowStageResult, error) {
	scope, e := g.prepare(ctx, in, "script")
	if e != nil {
		return WorkflowStageResult{}, e
	}
	if scope.cached != nil {
		if e = g.restoreCachedSuccess(scope); e != nil {
			return WorkflowStageResult{}, e
		}
		if wait, e := g.controlWait(ctx, scope, false); e != nil {
			return WorkflowStageResult{}, e
		} else if wait != nil {
			return *wait, nil
		}
		return g.scriptPublication(scope, *scope.cached), nil
	}
	if wait, e := g.controlWait(ctx, scope, false); e != nil {
		return WorkflowStageResult{}, e
	} else if wait != nil {
		return *wait, nil
	}
	if len(scope.history) > 0 {
		return WorkflowStageResult{}, ai.ErrSubmissionUnknown
	}
	capture, e := g.capture(scope)
	if e != nil {
		return WorkflowStageResult{}, e
	}
	adapter, e := ai.NewBailianGenerationAdapter(ai.BailianGenerationConfig{BailianConfig: ai.BailianConfig{BaseURL: g.cfg.BaseURL, APIKey: g.cfg.APIKey, Model: scope.attempt.Selection.Model, HTTPClient: g.cfg.Client, Capture: capture, CaptureTimeout: g.cfg.DatabaseTimeout, Constraints: scope.policy, References: scope.references}, RequestTimeout: g.cfg.ScriptTimeout})
	if e != nil {
		return WorkflowStageResult{}, e
	}
	template := m1ScriptTemplate(scope.plan, *scope.input.Request.LicenseRegion)
	if scope.scriptPrompt == "" {
		return WorkflowStageResult{}, creation.ErrShotRuleUnavailable
	}
	prompt := scope.scriptPrompt
	generated, e := adapter.GenerateScript(ctx, ai.ScriptGenerationRequest{Prompt: prompt, MaxOutputTokens: 4096})
	if e != nil {
		_ = g.observe(scope, generated.RequestID, "", submissionErrorState(e))
		return g.controlledError(ctx, scope, e)
	}
	if e = g.observe(scope, generated.RequestID, generated.RequestID, "accepted"); e != nil {
		return WorkflowStageResult{}, e
	}
	if e = g.recordUsage(scope, generated.Usage); e != nil {
		return WorkflowStageResult{}, e
	}
	var document creation.StoryboardContent
	if json.Unmarshal(generated.Document, &document) != nil {
		return WorkflowStageResult{}, ai.ErrInvalidProviderOutput
	}
	digest, e := creation.ValidateStoryboardContent(document)
	if e != nil || !m1ValidScriptWithProfile(document, template, scope.plan, scope.attempt.Metadata.CompilationRule, scope.input.Request.ProductionProfile) {
		return WorkflowStageResult{}, ai.ErrInvalidProviderOutput
	}
	output := creation.StageOutput{ID: kernel.NewID(), WorkspaceID: in.Job.WorkspaceID, ProjectID: scope.input.Command.ProjectID, TaskID: in.Job.VideoTaskID, RequestID: in.Job.RequestID, RunID: in.Job.RunID, JobID: in.Job.JobID, AttemptID: scope.attempt.ID, CreatorID: scope.creator, Kind: "script", ItemKey: "script", InputDigest: scope.attempt.Metadata.InputDigest, Digest: digest, Content: &document, CreatedAt: g.cfg.Clock()}
	e = g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		output, err = creation.StageOutputTx(ctx, creationstore.New(tx, creationstore.References{}), output)
		return err
	})
	if e != nil {
		return WorkflowStageResult{}, e
	}
	if e = g.observe(scope, generated.RequestID, generated.RequestID, "succeeded"); e != nil {
		return WorkflowStageResult{}, e
	}
	if wait, e := g.controlWait(ctx, scope, false); e != nil {
		return WorkflowStageResult{}, e
	} else if wait != nil {
		return *wait, nil
	}
	return g.scriptPublication(scope, output), nil
}
func (g *m1Generator) scriptPublication(scope m1GenerationScope, output creation.StageOutput) WorkflowStageResult {
	result := WorkflowStageResult{Status: "succeeded", Publish: func(ctx context.Context, tx *sql.Tx, result workflow.JobResult) error {
		if result.WorkspaceID != output.WorkspaceID || result.JobID != output.JobID || result.RunID != output.RunID {
			return kernel.ErrConflict
		}
		if e := g.requireControlPublication(ctx, tx, scope); e != nil {
			return e
		}
		if e := creation.PublishStageOutputTx(ctx, creationstore.New(tx, creationstore.References{}), output, result.ID); e != nil {
			return e
		}
		plan, e := m1PreviewPlan(output, scope.budget.Lines)
		if e != nil {
			return e
		}
		if scope.regeneration != nil {
			for i := range plan.Nodes {
				plan.Nodes[i].Kind = workflow.RegenerationKeyframeKind
			}
		}
		_, e = workflow.InstallDAGTx(ctx, workflowstore.New(tx), result, plan)
		return e
	}}
	if scope.regeneration != nil {
		result.AuthorizePublish = func(ctx context.Context, tx *sql.Tx) error {
			return g.authorizeScopedPublication(ctx, tx, scope.input)
		}
	}
	return result
}
func m1ScriptTemplate(plan catalog.MarketingPlan, region string) creation.StoryboardContent {
	total, _ := strconv.ParseInt(plan.DurationMs, 10, 64)
	out := creation.StoryboardContent{LicenseRegion: region, SchemaVersion: 1, Script: "合成商品展示", DurationMs: plan.DurationMs, AspectRatio: plan.AspectRatio, Resolution: plan.Resolution, Characters: []creation.StoryboardCharacter{}, AudioTracks: []creation.StoryboardAudio{}, Shots: []creation.StoryboardShot{}}
	shots := min(plan.MaxShots, plan.MaxKeyframes)
	for n := 0; n < shots; n++ {
		out.Shots = append(out.Shots, creation.StoryboardShot{ID: "shot-" + strconv.Itoa(n+1), Title: "商品展示", StartMs: strconv.FormatInt(total*int64(n)/int64(shots), 10), EndMs: strconv.FormatInt(total*int64(n+1)/int64(shots), 10), Dialogue: "商品展示", CharacterIDs: []string{}})
	}
	return out
}
func m1ValidScript(actual, template creation.StoryboardContent, plan catalog.MarketingPlan) bool {
	return m1ValidScriptWithRule(actual, template, plan, creation.ShotCompilerV1)
}
func m1ValidScriptWithRule(actual, template creation.StoryboardContent, plan catalog.MarketingPlan, rule string) bool {
	return m1ValidScriptWithProfile(actual, template, plan, rule, nil)
}
func m1ValidScriptWithProfile(actual, template creation.StoryboardContent, plan catalog.MarketingPlan, rule string, profile *creation.ProductionProfileSource) bool {
	if actual.LicenseRegion != template.LicenseRegion || actual.DurationMs != plan.DurationMs || actual.AspectRatio != plan.AspectRatio || actual.Resolution != plan.Resolution || len(actual.Characters) != 0 || len(actual.AudioTracks) != 0 || len(actual.Shots) > plan.MaxShots || len(actual.Shots) > plan.MaxKeyframes || len(actual.Shots) != len(template.Shots) {
		return false
	}
	for n, shot := range actual.Shots {
		if shot.ID != template.Shots[n].ID || shot.StartMs != template.Shots[n].StartMs || shot.EndMs != template.Shots[n].EndMs {
			return false
		}
		if len(shot.CharacterIDs) != 0 || shot.KeyframeVersionID != nil || shot.VoiceCharacterID != nil {
			return false
		}
	}

	if _, e := m1CompileContent(actual, plan, nil, rule, profile); e != nil {
		return false
	}
	return true
}
func submissionErrorState(e error) string {
	if errors.Is(e, ai.ErrSubmissionUnknown) || errors.Is(e, ai.ErrEvidenceUnavailable) {
		return "unknown"
	}
	return "rejected"
}
func (g *m1Generator) observe(scope m1GenerationScope, request, external, state string) error {
	return g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
		store := aistore.New(tx)
		observed, e := g.observationTime(ctx, tx, scope)
		if e != nil {
			return e
		}
		if scope.sampleSource != nil && (state == "failed" || state == "rejected") {
			if _, found, e := store.LockAttempt(ctx, scope.attempt.WorkspaceID, scope.attempt.ID); e != nil {
				return e
			} else if !found {
				return kernel.ErrConflict
			}
			if _, found, e := store.FindNativeUsage(ctx, scope.attempt.WorkspaceID, scope.attempt.ID); e != nil {
				return e
			} else if found {
				return kernel.ErrConflict
			}
		}
		if external != "" {
			if _, e := ai.RecordExternalIdentityTx(ctx, store, scope.attempt.WorkspaceID, scope.attempt.ID, external, observed); e != nil {
				return e
			}
		}
		return ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: scope.attempt.WorkspaceID, AttemptID: scope.attempt.ID, State: state, ExternalID: external, RequestID: request, ObservedAt: observed})
	})
}

func (g *m1Generator) restoreCachedSuccess(scope m1GenerationScope) error {
	if scope.externalID == "" {
		return kernel.ErrConflict
	}
	if len(scope.history) > 0 && scope.history[len(scope.history)-1].State == "succeeded" {
		return nil
	}
	request := m1SubmitRequestID(scope)
	if request == "" && scope.attempt.Selection.CapabilityCode != "video.image_to_video" {
		request = scope.externalID
	}
	return g.observe(scope, request, scope.externalID, "succeeded")
}

func (g *m1Generator) recordUsage(scope m1GenerationScope, raw ai.NormalizedUsage) error {
	usage, e := ai.NativeUsageFrom(scope.attempt.Selection.CapabilityCode, raw)
	if e != nil {
		return e
	}
	return g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
		_, e := ai.RecordNativeUsageTx(ctx, aistore.New(tx), ai.UsageObservation{WorkspaceID: scope.attempt.WorkspaceID, AttemptID: scope.attempt.ID, Capability: scope.attempt.Selection.CapabilityCode, NativeUsage: usage, ObservedAt: g.cfg.Clock()})
		if e != nil {
			return e
		}
		return g.recordM1Cost(ctx, tx, scope, 0, &usage)
	})
}

func (g *m1Generator) handlers() []WorkflowStageHandler {
	start := g.script
	if g.cfg.RepairID != "" {
		start = g.repairRoot
	}
	handlers := []WorkflowStageHandler{{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: "stage_start"}, Execute: start}, {Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: "keyframe"}, Execute: g.keyframe}}
	if g.cfg.RepairID == "" {
		handlers = append(handlers, WorkflowStageHandler{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: workflow.MarketingRegenerationKind}, Execute: g.regenerationAwareScript}, WorkflowStageHandler{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: workflow.RegenerationKeyframeKind}, Execute: g.keyframe})
	}
	if g.compose.Execute != nil {
		handlers = append(handlers, WorkflowStageHandler{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: "storyboard_production"}, Execute: g.production}, WorkflowStageHandler{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: "video"}, Execute: g.video}, g.compose)
	}
	if g.cfg.RepairID == "" && g.cfg.Controls != nil {
		handlers = append(handlers, WorkflowStageHandler{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: workflow.TaskWaitRecoveryKind}, Execute: g.waitRecoveryRoot},
			WorkflowStageHandler{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: workflow.TaskWaitRecoveryKeyframe}, Execute: g.keyframe})
		if g.compose.Execute != nil {
			handlers = append(handlers, WorkflowStageHandler{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: workflow.TaskWaitRecoveryVideo}, Execute: g.video},
				WorkflowStageHandler{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: workflow.TaskWaitRecoveryCompose}, Execute: g.compose.Execute})
		}
	}
	for i := range handlers {
		execute := handlers[i].Execute
		handlers[i].Execute = func(ctx context.Context, in WorkflowStageInput) (WorkflowStageResult, error) {
			result, e := execute(ctx, in)
			if !errors.Is(e, errM1GenerationSuspended) {
				return result, e
			}
			wait, e := g.suspendedWait(ctx, in.Job)
			if e != nil {
				return WorkflowStageResult{}, e
			}
			return WorkflowStageResult{Deferral: &wait}, nil
		}
	}
	return handlers
}
func NewM1GenerationStages(transactions workflowstore.LeaseTransactions, create *creation.Service, asset *assets.Service, cfg M1GenerationConfig) ([]WorkflowStageHandler, error) {
	g, e := newM1Generator(transactions, create, asset, cfg)
	if e != nil {
		return nil, e
	}
	return g.handlers(), nil
}
