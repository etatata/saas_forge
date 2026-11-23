package application

import (
	"context"
	"crypto/sha256"
	"database/sql"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/billing/metering"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/platformconfig"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

var ErrMarketingPlanLimit = fmt.Errorf("%w: marketing plan limit", identity.ErrConflict)

type StoryboardProductionInput struct{ VideoTaskID, ExpectedRevision, ExpectedProjectRevision, Key, QuoteID string }
type StoryboardBudgetQuote struct {
	QuoteID           string                  `json:"quoteId"`
	AdditionalCredits string                  `json:"additionalCredits"`
	Budget            billing.MarketingBudget `json:"budget"`
	ExpiresAt         string                  `json:"expiresAt"`
}

func (s *Service) GetMarketingBudget(ctx context.Context, session identity.Session, wid, project, task string) (billing.MarketingBudget, error) {
	var out billing.MarketingBudget
	e := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		if _, _, e := s.creation.LoadProject(ctx, creationstore.New(tx, creationstore.References{}), wid, project, false); e != nil {
			return e
		}
		b, found, e := billingstore.New(tx).ReadMarketingBudget(ctx, wid, task, false)
		if e != nil {
			return e
		}
		if !found || b.ProjectID != project {
			return identity.ErrNotFound
		}
		out = b
		return nil
	})
	return out, e
}
func (s *Service) projectDocument(ctx context.Context, tx *sql.Tx, wid, project string, in StoryboardProductionInput, continuing bool) (creation.StoryboardDocument, error) {
	doc, _, err := s.projectDocumentState(ctx, tx, wid, project, in, continuing, true)
	return doc, err
}
func (s *Service) projectDocumentState(ctx context.Context, tx *sql.Tx, wid, project string, in StoryboardProductionInput, continuing, confirmed bool) (creation.StoryboardDocument, string, error) {
	return projectDocumentState(ctx, tx, s.creation, s.admissionReferences, s.now, wid, project, in, continuing, confirmed)
}

func projectDocumentState(ctx context.Context, tx *sql.Tx, create *creation.Service, refs creationstore.ReferenceQueries, now kernel.Clock, wid, project string, in StoryboardProductionInput, continuing, confirmed bool) (creation.StoryboardDocument, string, error) {
	store := creationstore.New(tx, refs.Bind(tx))
	_, revision, e := create.LoadProject(ctx, store, wid, project, true)
	if e != nil {
		return creation.StoryboardDocument{}, "", e
	}
	doc, e := store.ReadDocument(ctx, wid, project, true)
	if e != nil {
		return doc, "", e
	}
	if confirmed && !doc.Confirmed || doc.Revision != in.ExpectedRevision || doc.ProjectRevision != in.ExpectedProjectRevision || doc.ProjectRevision != strconv.FormatInt(revision, 10) {
		return doc, "", identity.ErrConflict
	}
	digest, e := creation.ValidateStoryboardContent(doc.Content)
	if e != nil || digest != doc.Digest {
		return doc, "", identity.ErrConflict
	}
	if e = store.CheckDocumentReferenceFacts(ctx, wid, doc.Content); e != nil {
		return doc, "", e
	}
	task, found, e := store.ReadTask(ctx, wid, in.VideoTaskID)
	if e != nil {
		return doc, "", e
	}
	if !found || task.ProjectRef != project {
		return doc, "", identity.ErrNotFound
	}
	source, e := requestPolicySourceTx(ctx, tx, create, now, creation.RequestExecutionIdentity{WorkspaceID: wid, ProjectID: project, TaskID: in.VideoTaskID, RequestID: task.RequestID, WorkflowType: task.WorkflowType}, continuing)
	if e != nil {
		return doc, "", e
	}
	if doc.Content.SchemaVersion == 2 {
		p, err := creation.CompileProductionProfile(creation.NativeVideoRuleV1, source.ProductionProfile)
		ref := doc.Content.ProductionProfile
		if err != nil {
			return doc, "", err
		}
		if ref == nil || p == nil || ref.SkillVersionID != p.SkillVersionID || ref.ProfileKey != p.Key || ref.Digest != p.Digest {
			return doc, "", identity.ErrConflict
		}
	}
	if e = requireFrozenStoryboardLicenses(ctx, tx, create, wid, source, doc, now().UTC()); e != nil {
		return doc, "", e
	}
	return doc, source.SamplePolicy, nil
}

// storyboardCoverage derives current quantities from the confirmed content. The
// browser cannot supply prices, Credits, or a smaller metered quantity.
func storyboardCoverage(b billing.MarketingBudget, c creation.StoryboardContent) (billing.MarketingCoverage, error) {
	usage, err := creation.StoryboardUsage(c)
	if err != nil {
		return billing.MarketingCoverage{}, err
	}
	if len(b.SourceScope) > 0 {
		var scope marketingQuoteScope
		if json.Unmarshal(b.SourceScope, &scope) != nil {
			return billing.MarketingCoverage{}, identity.ErrConflict
		}
		if scope.Summary.Digest != "" {
			p := scope.Summary.Plan
			limit, err := strconv.ParseInt(p.DurationMs, 10, 64)
			actual, actualErr := strconv.ParseInt(c.DurationMs, 10, 64)
			if catalog.ValidateMarketingPlan(p) != nil || err != nil || actualErr != nil || c.AspectRatio != p.AspectRatio || c.Resolution != p.Resolution || (actual > limit || c.SchemaVersion == 2 && actual != limit) || len(c.Shots) > p.MaxShots || len(c.Shots) > p.MaxKeyframes {
				return billing.MarketingCoverage{}, ErrMarketingPlanLimit
			}
			if p.VoiceTierID != nil {
				if usage.Characters > int64(p.MaxVoiceCharacters) {
					return billing.MarketingCoverage{}, ErrMarketingPlanLimit
				}
			}
		}
	}
	var nativeMS int64
	if c.SchemaVersion == 2 {
		native, err := nativeTimelinePlan(c, b.Lines)
		if err != nil {
			return billing.MarketingCoverage{}, err
		}
		nativeSeconds, err := strconv.ParseInt(native.TotalNativeSeconds, 10, 64)
		if err != nil {
			return billing.MarketingCoverage{}, err
		}
		nativeMS = nativeSeconds * 1000
	}
	specs := []billing.QuoteLineSpec{}
	for _, line := range b.Lines {
		spec := line.QuoteLineSpec
		spec.CoveredCredits = ""
		var unitSpec map[string]json.RawMessage
		if json.Unmarshal(spec.TierSpec, &unitSpec) != nil {
			return billing.MarketingCoverage{}, identity.ErrConflict
		}
		if raw := unitSpec["resolution"]; len(raw) > 0 {
			var resolution string
			if json.Unmarshal(raw, &resolution) != nil || !strings.EqualFold(resolution, c.Resolution) {
				return billing.MarketingCoverage{}, identity.ErrConflict
			}
		}
		facts := metering.Facts{Outputs: usage.Shots, DurationMS: usage.DurationMS, Characters: usage.Characters}
		if c.SchemaVersion == 2 && spec.CapabilityCode == "video.image_to_video" {
			facts.DurationMS = nativeMS
		}
		if spec.CapabilityCode == "script.generate" {
			facts.Outputs = 1
		}
		if spec.CapabilityCode == "speech.synthesize" {
			// An absent narration retains old coverage without inventing a request,
			// character or duration. Speech facts exclude silent video segments.
			if usage.NarratedShots == 0 {
				if err := metering.ValidateUnit(spec.CapabilityCode, spec.Unit); err != nil {
					return billing.MarketingCoverage{}, err
				}
				continue
			}
			facts.Outputs = usage.NarratedShots
			facts.DurationMS = usage.NarrationDurationMS
		}
		quantity, err := metering.Quantity(spec.CapabilityCode, spec.Unit, facts)
		if err != nil {
			return billing.MarketingCoverage{}, err
		}
		spec.Quantity = quantity
		spec.MaxQuantity = spec.Quantity
		specs = append(specs, spec)
	}
	return billing.PlanMarketingCoverage(b.Lines, specs)
}

// Admission uses the quote's immutable capability/tier declaration. Actual
// account verification and emergency gates remain at the provider boundary.
func requireStoryboardNativeVideo(b billing.MarketingBudget, c creation.StoryboardContent) error {
	if c.SchemaVersion == 2 {
		return requireNativeTimelineCoverage(b, c)
	}
	if c.SchemaVersion != 1 {
		return creation.ErrUnavailable
	}
	line, err := m1StageLine(b.Lines, "video.image_to_video")
	if err != nil {
		return err
	}
	snapshot, err := catalog.InterpretExecutionConstraints(line.CapabilitySpec, line.TierSpec)
	if err != nil {
		return err
	}
	for _, shot := range c.Shots {
		seconds, err := m1VideoSeconds(shot)
		if err != nil {
			return err
		}
		if err := catalog.ValidateVideoSeconds(snapshot.Constraints, seconds); err != nil {
			return err
		}
	}
	return nil
}
func (s *Service) PrepareStoryboardBudgetQuote(ctx context.Context, session identity.Session, wid, project string, in StoryboardProductionInput) (StoryboardBudgetQuote, error) {
	var out StoryboardBudgetQuote
	if !productionKey(in.Key) {
		return out, identity.ErrInvalid
	}
	e := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		doc, e := s.projectDocument(ctx, tx, wid, project, in, true)
		if e != nil {
			return e
		}
		store := billingstore.New(tx)
		budget, found, e := store.ReadMarketingBudget(ctx, wid, in.VideoTaskID, false)
		if e != nil {
			return e
		}
		if !found || budget.ProjectID != project {
			return identity.ErrNotFound
		}
		if _, e = s.marketingPreviewBasisTx(ctx, tx, creationstore.New(tx, creationstore.References{}), budget); e != nil {
			return e
		}
		if _, e = s.projectDocument(ctx, tx, wid, project, in, true); e != nil {
			return e
		}
		if e = s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid); e != nil {
			return e
		}
		for _, line := range budget.Lines {
			if line.CapabilityCode != "video.image_to_video" {
				continue
			}
			closed, e := store.GenerationLineClosed(ctx, wid, budget.BaseUnitID, line.Key)
			if e != nil {
				return e
			}
			if closed {
				return identity.ErrConflict
			}
		}
		plan, e := storyboardCoverage(budget, doc.Content)
		if e != nil {
			return e
		}
		out.Budget = budget
		out.AdditionalCredits = strconv.FormatInt(plan.AdditionalCredits, 10)
		if len(plan.Additional) == 0 {
			return requireStoryboardNativeVideo(budget, doc.Content)
		}
		raw, _ := json.Marshal(map[string]string{"kind": "marketing_increment", "budgetId": budget.ID, "budgetRevision": budget.Revision, "documentRevision": doc.Revision, "digest": doc.Digest})
		hash := sha256.Sum256(append(append([]byte(nil), raw...), []byte(in.Key)...))
		id := "increment-" + fmtDigest(hash[:])
		requestHash := fmtDigest(hash[:])
		if quote, found, e := s.billing.ReplayQuoteTx(ctx, store, wid, id, requestHash); e != nil {
			return e
		} else if found {
			out.QuoteID = quote.ID
			out.ExpiresAt = quote.ExpiresAt.Format("2006-01-02T15:04:05Z07:00")
			return nil
		}
		proposed := budget
		proposed.Lines = plan.Combined
		if e = requireStoryboardNativeVideo(proposed, doc.Content); e != nil {
			return e
		}
		if _, e = s.projectDocument(ctx, tx, wid, project, in, false); e != nil {
			return e
		}
		parameters, e := platformconfig.ReadSnapshot(ctx, platformconfigstore.New(tx))
		if e != nil {
			return e
		}
		if len(parameters) == 0 {
			return creation.ErrUnavailable
		}
		parameterSnapshot, e := json.Marshal(parameters)
		if e != nil {
			return e
		}
		if e = s.billing.CreateQuoteTx(ctx, store, wid, billing.QuoteSpec{ID: id, RequestHash: requestHash, ProjectRef: project, ProjectRevision: mustRevision(doc.ProjectRevision), Scope: raw, Lines: plan.Additional, ParameterSnapshot: parameterSnapshot}, billing.QuoteExpiresAt(s.now())); e != nil {
			return e
		}
		quote, e := s.billing.QuoteTx(ctx, store, wid, id)
		if e != nil {
			return e
		}
		out.QuoteID = id
		out.ExpiresAt = quote.ExpiresAt.Format("2006-01-02T15:04:05Z07:00")
		return nil
	})
	return out, e
}
func mustRevision(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }
func productionKey(key string) bool {
	return len(key) > 0 && len(key) <= 128 && strings.TrimSpace(key) == key && !strings.ContainsAny(key, "\r\n\x00")
}
func fmtDigest(raw []byte) string { return hex.EncodeToString(raw) }
func (s *Service) ReleaseStoryboardProduction(ctx context.Context, session identity.Session, wid, project string, in StoryboardProductionInput) (workflow.StoryboardProduction, error) {
	var out workflow.StoryboardProduction
	if !productionKey(in.Key) {
		return out, identity.ErrInvalid
	}
	keyHash := sha256.Sum256([]byte(in.Key))
	requestRaw, _ := json.Marshal([]string{project, in.VideoTaskID, in.ExpectedRevision, in.ExpectedProjectRevision, in.QuoteID})
	requestHash := sha256.Sum256(requestRaw)
	action := workflow.StoryboardAction{ActorID: session.UserID, KeyDigest: fmtDigest(keyHash[:]), RequestDigest: fmtDigest(requestHash[:])}
	e := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		creates := creationstore.New(tx, creationstore.References{})
		if _, _, e := s.creation.LoadProject(ctx, creates, wid, project, true); e != nil {
			return e
		}
		if prior, found, e := workflowstore.New(tx).FindStoryboardAction(ctx, wid, action); e != nil {
			return e
		} else if found {
			if prior.ProjectID != project {
				return identity.ErrConflict
			}
			if e := s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid); e != nil {
				return e
			}
			out = prior
			return nil
		}
		doc, samplePolicy, e := s.projectDocumentState(ctx, tx, wid, project, in, true, true)
		if e != nil {
			return e
		}
		deadline, e := creates.CurrentTaskWaitDeadline(ctx, wid, in.VideoTaskID, creation.WaitForStoryboard)
		if e != nil {
			return e
		}
		if e = requireTaskWaitUnexpired(ctx, creates, deadline); e != nil {
			return e
		}
		if e = workspace.RequireUnrestricted(ctx, workspacestore.New(tx), wid); e != nil {
			return e
		}
		if s.assets == nil {
			return creation.ErrUnavailable
		}
		if e = s.assets.RequireProjectLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, s.creation)), wid, project, s.now()); e != nil {
			return e
		}
		if e := requireWorkspaceConfirmationRole(ctx, tx, session.UserID, wid); e != nil {
			return e
		}
		store := billingstore.New(tx)
		budget, found, e := store.ReadMarketingBudget(ctx, wid, in.VideoTaskID, false)
		if e != nil {
			return e
		}
		if !found || budget.ProjectID != project {
			return identity.ErrNotFound
		}
		jobs := workflowstore.New(tx)
		_, alreadyReleased, e := jobs.FindStoryboardProduction(ctx, wid, in.VideoTaskID, doc.Revision)
		if e != nil {
			return e
		}
		var basis *workflow.StoryboardPreviewBasis
		if !alreadyReleased {
			basis, e = s.marketingPreviewBasisTx(ctx, tx, creates, budget)
			if e != nil {
				return e
			}
			// A recovered preview can use a different run from the original
			// budget. Lock both execution sources before any funding changes.
			run, err := jobs.FindBudgetRun(ctx, wid, in.VideoTaskID, budget.BaseUnitID)
			if err != nil {
				return err
			}
			if run.ProjectID != project || run.WorkflowType != "marketing_video" {
				return identity.ErrConflict
			}
		}
		budget, found, e = store.ReadMarketingBudget(ctx, wid, in.VideoTaskID, true)
		if e != nil {
			return e
		}
		if !found || budget.ProjectID != project {
			return identity.ErrConflict
		}
		production, e := freezeM1ProductionScope(doc, samplePolicy, budget.BaseUnitID)
		if e != nil {
			return e
		}
		if production.IsSample() && !s.sampleProductionReady {
			return creation.ErrUnavailable
		}
		if samplePolicy != "" {
			var frozen marketingQuoteScope
			if json.Unmarshal(budget.SourceScope, &frozen) != nil || frozen.Summary.Plan.SamplePolicy != samplePolicy {
				return identity.ErrConflict
			}
			if production.IsSample() && !alreadyReleased && (frozen.Summary.SampleComposition == nil || !frozen.Summary.matchesSampleComposition()) {
				return identity.ErrConflict
			}
		}
		for _, line := range budget.Lines {
			if line.CapabilityCode != "video.image_to_video" {
				continue
			}
			closed, e := store.GenerationLineClosed(ctx, wid, budget.BaseUnitID, line.Key)
			if e != nil {
				return e
			}
			if closed {
				return identity.ErrConflict
			}
		}
		plan, e := storyboardCoverage(budget, doc.Content)
		if e != nil {
			return e
		}
		if !alreadyReleased {
			proposed := budget
			proposed.Lines = plan.Combined
			if e = requireStoryboardNativeVideo(proposed, doc.Content); e != nil {
				return e
			}
		}
		if len(plan.Additional) > 0 {
			if _, e = s.projectDocument(ctx, tx, wid, project, in, false); e != nil {
				return e
			}
			if in.QuoteID == "" {
				return billing.ErrAdditionalQuoteRequired
			}
			row, e := store.ReadQuote(ctx, wid, in.QuoteID, true)
			if e != nil {
				return e
			}
			var scope struct{ Kind, BudgetID, BudgetRevision, DocumentRevision, Digest string }
			var values map[string]string
			if json.Unmarshal(row.Scope, &values) != nil {
				return identity.ErrConflict
			}
			scope.Kind = values["kind"]
			scope.BudgetID = values["budgetId"]
			scope.BudgetRevision = values["budgetRevision"]
			scope.DocumentRevision = values["documentRevision"]
			scope.Digest = values["digest"]
			if scope.Kind != "marketing_increment" || scope.BudgetID != budget.ID || scope.BudgetRevision != budget.Revision || scope.DocumentRevision != doc.Revision || scope.Digest != doc.Digest {
				return identity.ErrConflict
			}
			if _, e = s.billing.ConfirmQuoteTx(ctx, store, wid, in.QuoteID, s.now, memberFeeConfirmation(tx, session.UserID, wid)); e != nil {
				return e
			}
			budget, e = s.billing.AddMarketingGrantTx(ctx, store, budget, in.QuoteID, plan)
			if e != nil {
				return e
			}
		}
		if doc.Content.SchemaVersion == 2 {
			if e = requireStoryboardNativeVideo(budget, doc.Content); e != nil {
				return e
			}
		}
		snapshot, e := json.Marshal(doc)
		if e != nil {
			return e
		}
		out, e = workflow.ReleaseStoryboardTx(ctx, jobs, workflow.StoryboardProduction{WorkspaceID: wid, ProjectID: project, VideoTaskID: in.VideoTaskID, BudgetID: budget.ID, Revision: doc.Revision, Digest: doc.Digest, Snapshot: snapshot, PreviewBasis: basis, Production: production}, budget.BaseUnitID, s.now(), action)
		if e != nil {
			return e
		}
		if e = registerTaskExecutionTx(ctx, tx, wid, out.JobID, "production"); e != nil {
			return e
		}
		if _, e = s.confirmationGatesTx(ctx, tx, session, wid, project, creation.StageIntent{}); e != nil {
			return e
		}
		if _, e = s.projectDocument(ctx, tx, wid, project, in, len(plan.Additional) == 0); e != nil {
			return e
		}
		return requireTaskWaitUnexpired(ctx, creates, deadline)
	})
	if e != nil {
		return workflow.StoryboardProduction{}, e
	}
	return out, nil
}

func (s *Service) ListStoryboardBudgets(ctx context.Context, session identity.Session, wid, project string) ([]billing.MarketingBudget, error) {
	out := []billing.MarketingBudget{}
	if s == nil || s.transactions == nil {
		return out, creation.ErrUnavailable
	}
	e := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		if _, _, e := s.creation.LoadProject(ctx, creationstore.New(tx, creationstore.References{}), wid, project, false); e != nil {
			return e
		}
		var e error
		out, e = billingstore.New(tx).ListMarketingBudgets(ctx, wid, project)
		return e
	})
	return out, e
}
