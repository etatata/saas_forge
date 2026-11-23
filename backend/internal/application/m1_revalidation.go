package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/assets"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/facts"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// M1Revalidation is an explicitly invoked operator verification, not a merchant
// production/retry endpoint. It cannot publish works or execute Credits effects.
// Each original published stage has exactly one verification attempt (#2).
type M1Revalidation struct{ g *m1Generator }
type M1ValidationResult struct {
	AttemptID, SourceOutputID, SHA256 string
	ByteSize                          int64
	Width, Height                     int
	Bytes                             []byte `json:"-"`
}

func NewM1Revalidation(t workflowstore.LeaseTransactions, c *creation.Service, a *assets.Service, cfg M1GenerationConfig) (*M1Revalidation, error) {
	g, e := newM1Generator(t, c, a, cfg)
	if e != nil {
		return nil, e
	}
	return &M1Revalidation{g}, nil
}
func (g *m1Generator) revalidationScope(ctx context.Context, tx *sql.Tx, capability string) (m1GenerationScope, error) {
	var out m1GenerationScope
	if capability != "image.generate" && capability != "video.image_to_video" {
		return out, kernel.ErrInvalid
	}
	policy, e := g.taskPolicy(ctx, tx)
	if e != nil {
		return out, e
	}
	creates := creationstore.New(tx, creationstore.References{})
	task, e := creates.ReadTaskOutcome(ctx, g.cfg.WorkspaceID, g.cfg.TaskID)
	if e != nil {
		return out, e
	}
	if task.Status != "succeeded" {
		return out, kernel.ErrConflict
	}
	execution, found, e := creates.FindExecutionScope(ctx, g.cfg.WorkspaceID, task.ScopeID)
	if e != nil {
		return out, e
	}
	if !found || execution.Phase != "production" {
		return out, kernel.ErrConflict
	}
	// This is a source read of the already completed original command, not a
	// fabricated lease or user session. Actor, membership and licenses are current.
	sourceJob := workflow.LeasedJob{WorkspaceID: task.WorkspaceID, VideoTaskID: task.TaskID, RunID: execution.RunID, JobID: execution.RootJobID, RequestID: task.RequestID, Kind: execution.CommandKind, WorkflowType: "marketing_video"}
	command, e := workflowstore.New(tx).ReadExecutionCommand(ctx, sourceJob)
	if e != nil {
		return out, e
	}
	doc, e := m1FrozenDocument(command.Storyboard)
	if e != nil {
		return out, e
	}
	if len(doc.Content.Shots) != 1 {
		return out, kernel.ErrInvalid
	}
	if e = requireFrozenStoryboardLicenses(ctx, tx, g.creation, task.WorkspaceID, policy.request, doc, g.cfg.Clock()); e != nil {
		return out, e
	}
	budget, found, e := billingstore.New(tx).ReadMarketingBudget(ctx, task.WorkspaceID, task.TaskID, false)
	if e != nil {
		return out, e
	}
	if !found {
		return out, kernel.ErrConflict
	}
	if _, e = billingstore.New(tx).GenerationQuoteID(ctx, task.WorkspaceID, budget.BaseUnitID); e != nil {
		return out, e
	}
	line, e := m1StageLine(budget.Lines, capability)
	if e != nil {
		return out, e
	}
	outputs, e := creates.ListTaskStageOutputs(ctx, task.WorkspaceID, task.TaskID)
	if e != nil {
		return out, e
	}
	kind := map[string]string{"image.generate": "keyframe", "video.image_to_video": "video"}[capability]
	var original creation.StageOutput
	for _, p := range outputs {
		o := p.Output
		if o.Kind != kind || o.ItemKey != doc.Content.Shots[0].ID {
			continue
		}
		if original.ID != "" {
			return out, kernel.ErrConflict
		}
		original = o
	}
	if original.ID == "" {
		return out, kernel.ErrConflict
	}
	if kind == "keyframe" && (doc.Content.Shots[0].KeyframeVersionID == nil || *doc.Content.Shots[0].KeyframeVersionID != original.FileVersionID) {
		return out, kernel.ErrConflict
	}
	history, e := billingstore.New(tx).ReadSettlementHistory(ctx, task.WorkspaceID, budget.BaseUnitID, line.Key)
	if e != nil {
		return out, e
	}
	paid := false
	for _, h := range history {
		if h.Fact.LogicalUnitID == original.ID && h.Fact.OutputID == original.ID && h.Fact.OutputDigest == original.Digest && h.MeteredQuantity != "0" && h.MeteredQuantity != "" {
			paid = true
		}
	}
	if !paid {
		return out, kernel.ErrConflict
	}
	store := aistore.New(tx)
	if e = store.RequireValidationBudget(ctx, g.cfg.Budget); e != nil {
		return out, e
	}
	old, found, e := store.FindAttempt(ctx, task.WorkspaceID, original.JobID, 1)
	if e != nil {
		return out, e
	}
	if !found || old.ID != original.AttemptID {
		return out, kernel.ErrConflict
	}
	if e = catalogreadmodel.New(tx).CheckExecutionStatus(ctx, facts.ExecutionSelection(old.Selection), ""); e != nil {
		return out, e
	}
	bound, ok := g.cfg.Models[capability]
	if !ok || bound.SpecDigest != m1SpecDigest(line.TierSpec) || bound.Model != old.Selection.Model {
		return out, kernel.ErrConflict
	}

	var frozen marketingQuoteScope
	if json.Unmarshal(budget.SourceScope, &frozen) != nil || frozen.Kind != "marketing_total" || catalog.ValidateMarketingPlan(frozen.Summary.Plan) != nil {
		return out, kernel.ErrConflict
	}
	sourceJob.JobID = original.JobID
	out = m1GenerationScope{input: WorkflowStageInput{Job: sourceJob, Request: policy.request, Command: command}, creator: policy.creator, skillVersion: policy.skillVersion, budget: budget, line: line, plan: frozen.Summary.Plan, document: doc.Content, shot: doc.Content.Shots[0], validationSource: original.ID}
	if capability == "video.image_to_video" {
		var imageOriginal creation.StageOutput
		for _, p := range outputs {
			if p.Output.Kind == "keyframe" {
				imageOriginal = p.Output
			}
		}
		imageAttempt, found, e := store.FindAttempt(ctx, task.WorkspaceID, imageOriginal.JobID, 2)
		if e != nil {
			return out, e
		}
		if !found {
			return out, kernel.ErrConflict
		}
		artifact, found, e := store.FindValidationArtifact(ctx, task.WorkspaceID, imageAttempt.ID)
		if e != nil {
			return out, e
		}
		if !found || artifact.SourceOutputID != imageOriginal.ID {
			return out, kernel.ErrConflict
		}
		if e = store.RequireValidationReview(ctx, artifact); e != nil {
			return out, e
		}
		out.validationFrame = &artifact
	}
	return out, nil
}
func (v *M1Revalidation) prepare(ctx context.Context, capability string) (m1GenerationScope, error) {
	var out m1GenerationScope
	g := v.g
	e := g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var e error
		out, e = g.revalidationScope(ctx, tx, capability)
		if e != nil {
			return e
		}
		store := aistore.New(tx)
		old, found, e := store.FindAttempt(ctx, g.cfg.WorkspaceID, out.input.Job.JobID, 1)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrConflict
		}
		in := old.AttemptInput
		in.Number = 2
		in.Metadata = ai.AttemptMetadata{InputDigest: m1Digest(struct {
			Rule, Source string
			Document     creation.StoryboardContent
			Frame        *ai.ValidationArtifact
		}{"product-facts-revalidation-v2", out.validationSource, out.document, out.validationFrame})}

		previous, exists, e := store.FindAttempt(ctx, in.WorkspaceID, in.JobID, 2)
		if e != nil {
			return e
		}
		needsPost := true
		if exists {
			out.attempt = previous
			if external, found, e := store.FindExternal(ctx, previous.WorkspaceID, previous.ID); e != nil {
				return e
			} else if found {
				out.externalID = external.ExternalID
			}
			_, out.history, e = store.LockSubmission(ctx, previous.WorkspaceID, previous.ID)
			if e != nil {
				return e
			}
			_, cached, e := store.FindValidationArtifact(ctx, previous.WorkspaceID, previous.ID)
			if e != nil {
				return e
			}
			needsPost = !cached && out.externalID == "" && len(out.history) == 0
		}
		if exists && !needsPost {
			in.Metadata = previous.Metadata
		} else {
			rule := old.Metadata.CompilationRule
			if exists {
				rule = previous.Metadata.CompilationRule
			}
			if !creation.ShotRuleAvailable(rule) {
				return creation.ErrShotRuleUnavailable
			}
			if e = m1CompileScope(&out, rule); e != nil {
				return e
			}
			if e = g.bindExecutionConstraints(ctx, tx, &out, exists); e != nil {
				return e
			}
			if out.attempt.Selection != in.Selection {
				return kernel.ErrConflict
			}
			in.Metadata.ReferenceRule = out.attempt.Metadata.ReferenceRule
			in.Metadata.ReferenceScopeDigest = out.attempt.Metadata.ReferenceScopeDigest
			in.Metadata.ReferenceDigest = out.attempt.Metadata.ReferenceDigest
			in.Metadata.ReferenceBindings = out.attempt.Metadata.ReferenceBindings
			in.Metadata.ExecutionVerificationID = out.attempt.Metadata.ExecutionVerificationID
			in.Metadata.ExecutionConstraintsDigest = out.attempt.Metadata.ExecutionConstraintsDigest
			in.Metadata.ExecutionSourceDigest = out.attempt.Metadata.ExecutionSourceDigest
			in.Metadata.CompilationRule = rule
			in.Metadata.CompilationDigest = out.compiled.Digest
			in.Metadata.InputDigest = m1Digest([]string{in.Metadata.InputDigest, rule, out.compiled.Digest, in.Metadata.ExecutionConstraintsDigest})
		}

		out.attempt, e = ai.PrepareAttemptTx(ctx, store, in, g.cfg.Clock())
		if e != nil {
			return e
		}
		_, out.history, e = store.LockSubmission(ctx, g.cfg.WorkspaceID, out.attempt.ID)
		if e != nil {
			return e
		}
		if external, found, e := store.FindExternal(ctx, g.cfg.WorkspaceID, out.attempt.ID); e != nil {
			return e
		} else if found {
			out.externalID = external.ExternalID
		}
		return g.prepareControl(ctx, tx, &out, needsPost)
	})
	return out, e
}
func (v *M1Revalidation) save(ctx context.Context, s m1GenerationScope, raw []byte, kind string) (M1ValidationResult, error) {
	g := v.g
	id := filevault.GeneratedIdentity{WorkspaceID: g.cfg.WorkspaceID, CreatorID: s.creator, FileID: s.attempt.ID, VersionID: s.attempt.ID}
	var f filevault.GeneratedFile
	var e error
	if kind == "image" {
		f, e = filevault.ValidateGeneratedImage(ctx, g.cfg.Objects, g.cfg.Validator, id, bytes.NewReader(raw))
	} else {
		f, e = filevault.ValidateGenerated(ctx, g.cfg.Objects, g.cfg.Validator, id, bytes.NewReader(raw))
	}
	if e != nil {
		return M1ValidationResult{}, e
	}
	r, e := f.Record()
	if e != nil {
		return M1ValidationResult{}, e
	}
	if kind == "image" {
		var spec struct{ Width, Height int }
		if json.Unmarshal(s.line.TierSpec, &spec) != nil || r.Media.Width != spec.Width || r.Media.Height != spec.Height {
			return M1ValidationResult{}, ai.ErrInvalidProviderOutput
		}
	}
	if kind == "video" {
		seconds, e := m1RecoveryVideoSeconds(s)
		if e != nil || r.Media.DurationSeconds < float64(seconds) || r.Media.DurationSeconds > float64(seconds+1) {
			return M1ValidationResult{}, ai.ErrInvalidProviderOutput
		}
	}
	e = g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return aistore.New(tx).InsertValidationArtifact(ctx, ai.ValidationArtifact{WorkspaceID: g.cfg.WorkspaceID, AttemptID: s.attempt.ID, SourceOutputID: s.validationSource, SHA256: r.SHA256, ByteSize: r.ByteSize, Kind: kind})
	})
	if e != nil {
		return M1ValidationResult{}, e
	}
	return M1ValidationResult{AttemptID: s.attempt.ID, SourceOutputID: s.validationSource, SHA256: r.SHA256, ByteSize: r.ByteSize, Width: r.Media.Width, Height: r.Media.Height, Bytes: raw}, nil
}
func (v *M1Revalidation) cached(ctx context.Context, s m1GenerationScope) (M1ValidationResult, bool, error) {
	var artifact ai.ValidationArtifact
	var found bool
	e := v.g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var e error
		artifact, found, e = aistore.New(tx).FindValidationArtifact(ctx, s.attempt.WorkspaceID, s.attempt.ID)
		return e
	})
	if e != nil || !found {
		return M1ValidationResult{}, found, e
	}
	if artifact.SourceOutputID != s.validationSource {
		return M1ValidationResult{}, true, kernel.ErrConflict
	}
	raw, e := filevault.ReadVerified(v.g.cfg.Objects, s.attempt.ID, artifact.SHA256, artifact.ByteSize)
	if e != nil {
		return M1ValidationResult{}, true, e
	}
	// Exact-file decode before recovering success; never generate again.
	id := filevault.GeneratedIdentity{WorkspaceID: s.attempt.WorkspaceID, CreatorID: s.creator, FileID: s.attempt.ID, VersionID: s.attempt.ID}
	var file filevault.GeneratedFile
	if artifact.Kind == "image" {
		file, e = filevault.ValidateGeneratedImage(ctx, v.g.cfg.Objects, v.g.cfg.Validator, id, bytes.NewReader(raw))
	} else {
		file, e = filevault.ValidateGenerated(ctx, v.g.cfg.Objects, v.g.cfg.Validator, id, bytes.NewReader(raw))
	}
	if e != nil {
		return M1ValidationResult{}, true, e
	}
	actual, e := file.Record()
	if e != nil {
		return M1ValidationResult{}, true, e
	}
	if e = v.g.restoreCachedSuccess(s); e != nil {
		return M1ValidationResult{}, true, e
	}
	return M1ValidationResult{AttemptID: s.attempt.ID, SourceOutputID: s.validationSource, SHA256: artifact.SHA256, ByteSize: artifact.ByteSize, Width: actual.Media.Width, Height: actual.Media.Height, Bytes: raw}, true, nil
}
func (v *M1Revalidation) Image(ctx context.Context) (M1ValidationResult, error) {
	ctx, cancel := context.WithTimeout(ctx, v.g.cfg.ImageTimeout)
	defer cancel()
	s, e := v.prepare(ctx, "image.generate")
	if e != nil {
		return M1ValidationResult{}, e
	}
	if cached, found, e := v.cached(ctx, s); e != nil || found {
		return cached, e
	}
	if len(s.history) > 0 || s.externalID != "" {
		return M1ValidationResult{}, ai.ErrSubmissionUnknown
	}
	g := v.g
	capture, e := g.capture(s)
	if e != nil {
		return M1ValidationResult{}, e
	}
	a, e := ai.NewBailianGenerationAdapter(ai.BailianGenerationConfig{BailianConfig: ai.BailianConfig{BaseURL: g.cfg.BaseURL, APIKey: g.cfg.APIKey, Model: s.attempt.Selection.Model, HTTPClient: g.cfg.Client, Capture: capture, CaptureTimeout: g.cfg.DatabaseTimeout, Constraints: s.policy, References: s.references}, RequestTimeout: g.cfg.ImageTimeout})
	if e != nil {
		return M1ValidationResult{}, e
	}
	if s.compiled == nil {
		return M1ValidationResult{}, creation.ErrShotRuleUnavailable
	}
	prompt := s.compiled.VisualPrompt
	var spec struct{ Width, Height int }
	if json.Unmarshal(s.line.TierSpec, &spec) != nil {
		return M1ValidationResult{}, kernel.ErrInvalid
	}
	image, e := a.GenerateImage(ctx, ai.ImageGenerationRequest{Prompt: prompt, Width: spec.Width, Height: spec.Height})
	if e != nil {
		_ = g.observe(s, image.RequestID, "", submissionErrorState(e))
		return M1ValidationResult{}, e
	}
	if e = g.observe(s, image.RequestID, image.RequestID, "accepted"); e != nil {
		return M1ValidationResult{}, e
	}
	if e = g.recordUsage(s, image.Usage); e != nil {
		return M1ValidationResult{}, e
	}
	raw, e := a.FetchGeneratedImage(ctx, image)
	if e != nil {
		return M1ValidationResult{}, e
	}
	r, e := v.save(ctx, s, raw, "image")
	if e != nil {
		return r, e
	}
	e = g.observe(s, image.RequestID, image.RequestID, "succeeded")
	return r, e
}
func (v *M1Revalidation) Review(ctx context.Context, sha, evidence string, passed bool) error {
	s, e := v.prepare(ctx, "image.generate")
	if e != nil {
		return e
	}
	result := "rejected"
	if passed {
		result = "passed"
	}
	return v.g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		return aistore.New(tx).RecordValidationReview(ctx, v.g.cfg.WorkspaceID, s.attempt.ID, sha, evidence, result)
	})
}
func (v *M1Revalidation) Video(ctx context.Context) (M1ValidationResult, error) {
	s, e := v.prepare(ctx, "video.image_to_video")
	if e != nil {
		return M1ValidationResult{}, e
	}
	g := v.g
	if cached, found, e := v.cached(ctx, s); e != nil || found {
		return cached, e
	}
	ctx, cancel := context.WithTimeout(ctx, g.cfg.VideoWait)
	defer cancel()
	capture, e := g.capture(s)
	if e != nil {
		return M1ValidationResult{}, e
	}
	a, e := ai.NewBailianAdapter(ai.BailianConfig{BaseURL: g.cfg.BaseURL, APIKey: g.cfg.APIKey, Model: s.attempt.Selection.Model, HTTPClient: g.cfg.Client, Capture: capture, CaptureTimeout: g.cfg.DatabaseTimeout, Constraints: s.policy, References: s.references})
	if e != nil {
		return M1ValidationResult{}, e
	}
	seconds, e := m1RecoveryVideoSeconds(s)
	if e != nil {
		return M1ValidationResult{}, e
	}
	resolution, e := m1NativeResolution(s.line.TierSpec)
	if e != nil {
		return M1ValidationResult{}, e
	}
	external, request := s.externalID, m1SubmitRequestID(s)
	if external == "" {
		if len(s.history) > 0 {
			return M1ValidationResult{}, ai.ErrSubmissionUnknown
		}
		f := s.validationFrame
		raw, e := filevault.ReadVerified(g.cfg.Objects, f.AttemptID, f.SHA256, f.ByteSize)
		if e != nil {
			return M1ValidationResult{}, e
		}
		if s.compiled == nil {
			return M1ValidationResult{}, creation.ErrShotRuleUnavailable
		}
		prompt := s.compiled.MotionPrompt
		refs, e := m1FrameMedia(s, raw)
		if e != nil {
			return M1ValidationResult{}, e
		}
		submitted, e := a.Submit(ctx, ai.SubmitRequest{Prompt: prompt, References: refs, Duration: seconds, Resolution: resolution})
		external, request = submitted.ExternalID, submitted.RequestID
		if e != nil {
			_ = g.observe(s, request, external, submissionErrorState(e))
			return M1ValidationResult{}, e
		}
		if e = g.observe(s, request, external, "accepted"); e != nil {
			return M1ValidationResult{}, e
		}
	} else if len(s.history) > 0 {
		state := s.history[len(s.history)-1].State
		if state == "succeeded" || state == "rejected" || state == "failed" {
			return M1ValidationResult{}, kernel.ErrConflict
		}
	}
	var status ai.ProviderStatus
	for {
		status, e = a.Query(ctx, external)
		if e != nil {
			_ = g.observe(s, request, external, "unknown")
			return M1ValidationResult{}, e
		}
		if status.Status == "SUCCEEDED" {
			break
		}
		if status.Status == "FAILED" || status.Status == "CANCELED" {
			_ = g.observe(s, request, external, "failed")
			return M1ValidationResult{}, ai.ErrInvalidProviderOutput
		}
		if status.Status != "PENDING" && status.Status != "RUNNING" {
			_ = g.observe(s, request, external, "unknown")
			return M1ValidationResult{}, ai.ErrSubmissionUnknown
		}
		timer := time.NewTimer(g.cfg.VideoPollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			_ = g.observe(s, request, external, "unknown")
			return M1ValidationResult{}, ai.ErrSubmissionUnknown
		case <-timer.C:
		}
	}
	usage, e := a.NormalizeUsage(status)
	if e != nil {
		return M1ValidationResult{}, e
	}
	native, e := ai.NativeUsageFrom("video.image_to_video", usage)
	if e != nil || native.VideoSeconds != int64(seconds) || native.ResolutionTier != 720 {
		return M1ValidationResult{}, ai.ErrInvalidProviderOutput
	}
	if e = g.recordUsage(s, usage); e != nil {
		return M1ValidationResult{}, e
	}
	artifacts, e := a.FetchArtifacts(ctx, status)
	if e != nil {
		return M1ValidationResult{}, e
	}
	if len(artifacts) != 1 || artifacts[0].Kind != "video" {
		return M1ValidationResult{}, ai.ErrInvalidProviderOutput
	}
	r, e := v.save(ctx, s, artifacts[0].Bytes, "video")
	if e != nil {
		return r, e
	}
	e = g.observe(s, request, external, "succeeded")
	return r, e
}
func (v *M1Revalidation) AmendBudget(ctx context.Context, id, evidence string, expectedCalls int64) error {
	p := v.g.cfg.Budget
	return v.g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, e := v.g.taskPolicy(ctx, tx); e != nil {
			return e
		}
		return ai.AmendExecutionBudgetTx(ctx, aistore.New(tx), p, ai.ExecutionBudgetAmendment{ID: id, Reference: p.Reference, EvidenceDigest: evidence, Reason: "product-facts-revalidation-v2", ExpectedCalls: expectedCalls, MaxCalls: expectedCalls + 2})
	})
}

// SHA is a raw-byte digest, unlike m1Digest's canonical JSON digest.
func M1ValidationSHA(raw []byte) string { s := sha256.Sum256(raw); return hex.EncodeToString(s[:]) }

// Compose renders a verification artifact using the new video and original
// confirmed uploaded tracks. No work-version/acceptance/billing rows are written.
func (v *M1Revalidation) Compose(ctx context.Context, cfg media.CompositionRenderConfig) (M1ValidationResult, error) {
	var scope m1GenerationScope
	var artifact ai.ValidationArtifact
	var manifest media.CompositionManifest
	handles := map[string]filevault.ReadHandle{}
	e := v.g.within(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var e error
		scope, e = v.g.revalidationScope(ctx, tx, "video.image_to_video")
		if e != nil {
			return e
		}
		store := aistore.New(tx)
		attempt, found, e := store.FindAttempt(ctx, v.g.cfg.WorkspaceID, scope.input.Job.JobID, 2)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrConflict
		}
		artifact, found, e = store.FindValidationArtifact(ctx, attempt.WorkspaceID, attempt.ID)
		if e != nil {
			return e
		}
		if !found || artifact.Kind != "video" || artifact.SourceOutputID != scope.validationSource {
			return kernel.ErrConflict
		}
		spec, e := m1OutputSpec(scope.document)
		if e != nil {
			return e
		}
		shot := scope.shot
		source := filevault.ReadyFileVersion{WorkspaceID: artifact.WorkspaceID, FileID: artifact.AttemptID, VersionID: artifact.AttemptID, SHA256: artifact.SHA256, ByteSize: artifact.ByteSize, Kind: "video"}
		item, err := m1CompositionShot(scope.document, shot, source)
		if err != nil {
			return err
		}
		manifest = media.CompositionManifest{Schema: 1, WorkspaceID: artifact.WorkspaceID, Output: spec, Shots: []media.CompositionShot{item}, Tracks: []media.CompositionTrack{}, Captions: m1CompositionCaptions(scope.document)}
		for _, track := range scope.document.AudioTracks {
			file, e := filevaultstore.ReadyVersion(ctx, tx, artifact.WorkspaceID, track.FileVersionID)
			if e != nil {
				return e
			}
			handle, e := filevaultstore.NewReaderStore(tx).LocalReader(ctx, v.g.cfg.Objects, artifact.WorkspaceID, track.FileVersionID)
			if e != nil {
				return e
			}
			handles[track.FileVersionID] = handle

			item, err := m1CompositionTrack(scope.document, track, file)
			if err != nil {
				return err
			}
			manifest.Tracks = append(manifest.Tracks, item)
		}
		return nil
	})
	if e != nil {
		return M1ValidationResult{}, e
	}
	plan, e := compileM1Composition(manifest)
	if e != nil {
		return M1ValidationResult{}, e
	}
	cfg.Source = func(ctx context.Context, f filevault.ReadyFileVersion) ([]byte, error) {
		if f.WorkspaceID != v.g.cfg.WorkspaceID {
			return nil, kernel.ErrForbidden
		}
		if f.VersionID == artifact.AttemptID {
			return filevault.ReadVerified(v.g.cfg.Objects, f.VersionID, f.SHA256, f.ByteSize)
		}
		handle, ok := handles[f.VersionID]
		if !ok {
			return nil, kernel.ErrConflict
		}
		return handle.Read()
	}
	renderer, e := media.NewCompositionRenderer(cfg)
	if e != nil {
		return M1ValidationResult{}, e
	}
	localValidationID := m1InternalID(artifact.AttemptID, "verification-composition", "product-facts-v2")
	rendered, e := renderer.Render(ctx, localValidationID, scope.creator, plan)
	if e != nil {
		return M1ValidationResult{}, e
	}
	raw, e := rendered.Read()
	if e != nil {
		return M1ValidationResult{}, e
	}
	file := rendered.File()
	metadata := rendered.Metadata()
	return M1ValidationResult{AttemptID: artifact.AttemptID, SourceOutputID: artifact.SourceOutputID, SHA256: file.SHA256, ByteSize: file.ByteSize, Width: metadata.Width, Height: metadata.Height, Bytes: raw}, nil
}
