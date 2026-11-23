package application

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/platformconfig"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"encoding/hex"
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type MarketingQuoteSummary struct {
	ProductionProfile      *creation.ProductionProfileSource `json:"productionProfile,omitempty"`
	LicenseRegion          *string                           `json:"licenseRegion,omitempty"`
	VideoTaskID            string                            `json:"videoTaskId"`
	ProjectRevision        string                            `json:"projectRevision"`
	SkillVersionID         string                            `json:"skillVersionId"`
	Plan                   catalog.MarketingPlan             `json:"plan"`
	IncludedProcessing     []string                          `json:"includedProcessing"`
	SampleComposition      *marketingSampleComposition       `json:"sampleComposition,omitempty"`
	RegenerationVersion    string                            `json:"regenerationVersion"`
	IncludedRegenerations  json.RawMessage                   `json:"includedRegenerations"`
	Digest                 string                            `json:"digest"`
	firstQuoteWaitRevision *int64
	firstQuoteExpiry       string
}

type marketingSampleComposition struct {
	MaxDurationMS        int64  `json:"maxDurationMs"`
	IncludedCompositions int    `json:"includedCompositions"`
	Coverage             string `json:"coverage"`
	Reuse                string `json:"reuse"`
}

func sampleCompositionForPlan(plan catalog.MarketingPlan) *marketingSampleComposition {
	duration, _ := strconv.ParseInt(plan.DurationMs, 10, 64)
	if plan.SamplePolicy != catalog.SampleFirstV1 || duration <= catalog.SampleFirstV1WindowMS {
		return nil
	}
	return &marketingSampleComposition{MaxDurationMS: catalog.SampleFirstV1WindowMS, IncludedCompositions: 1,
		Coverage: "complete_shot_prefix", Reuse: "exact_clips_and_narration"}
}

func (s MarketingQuoteSummary) matchesSampleComposition() bool {
	expected := sampleCompositionForPlan(s.Plan)
	if expected == nil || s.SampleComposition == nil {
		return expected == s.SampleComposition
	}
	return *expected == *s.SampleComposition
}

type MarketingTotalQuote struct {
	QuoteID         string                      `json:"quoteId"`
	Summary         MarketingQuoteSummary       `json:"summary"`
	Lines           []billing.QuoteLineSnapshot `json:"lines"`
	EstimateCredits string                      `json:"estimateCredits"`
	MaxCredits      string                      `json:"maxCredits"`
	ExpiresAt       string                      `json:"expiresAt"`
	Status          string                      `json:"status"`
}
type marketingQuoteScope struct {
	Kind                   string                `json:"kind"`
	DocumentDigest         string                `json:"documentDigest"`
	Summary                MarketingQuoteSummary `json:"summary"`
	FirstQuoteWaitRevision int64                 `json:"firstQuoteWaitRevision,omitempty"`
}

func readFrozenMarketingQuoteScope(raw json.RawMessage) (marketingQuoteScope, error) {
	var frozen marketingQuoteScope
	if json.Unmarshal(raw, &frozen) != nil || frozen.Kind != "marketing_total" || catalog.ValidateMarketingPlan(frozen.Summary.Plan) != nil ||
		(frozen.Summary.SampleComposition != nil && !frozen.Summary.matchesSampleComposition()) {
		return marketingQuoteScope{}, identity.ErrConflict
	}
	return frozen, nil
}

const noFirstQuoteWaitRevision = -1

func checkFirstQuoteWaitDeadline(ctx context.Context, store *creationstore.Store, deadline time.Time) error {
	if deadline.IsZero() {
		return nil
	}
	now, err := store.DBNow(ctx)
	if err == nil && !now.Before(deadline) {
		return billing.ErrQuoteExpired
	}
	return err
}

func (s *Service) marketingSummaryTx(ctx context.Context, tx *sql.Tx, session identity.Session, wid, project, task string) (MarketingQuoteSummary, []billing.QuoteLineSpec, json.RawMessage, error) {
	var out MarketingQuoteSummary
	store := creationstore.New(tx, s.admissionReferences.Bind(tx))
	_, revision, err := s.creation.LoadProject(ctx, store, wid, project, true)
	if err != nil {
		return out, nil, nil, err
	}
	taskIdentity, found, err := store.ReadTask(ctx, wid, task)
	if err != nil {
		return out, nil, nil, err
	}
	if !found {
		return out, nil, nil, identity.ErrNotFound
	}
	outcome, err := store.ReadTaskOutcome(ctx, wid, task)
	if err != nil {
		return out, nil, nil, err
	}
	var waitRevision int64
	var firstQuoteWaitRevision *int64
	var expiry string
	if outcome.ScopeID == "" && outcome.Cycle == 0 {
		waitRevision = outcome.Revision
		firstQuoteWaitRevision = &waitRevision
		if outcome.Status == "user_not_continued" {
			expiry, err = store.FindFirstQuoteWaitExpiry(ctx, outcome)
			if err != nil {
				return out, nil, nil, err
			}
			taskIdentity.Status = "awaiting_confirmation"
		}
	}
	if err := taskIdentity.RequireMarketingQuote(project); err != nil {
		return out, nil, nil, err
	}
	source, err := s.requestPolicySourceTx(ctx, tx, creation.RequestExecutionIdentity{WorkspaceID: wid, ProjectID: project, TaskID: task, RequestID: taskIdentity.RequestID, WorkflowType: taskIdentity.WorkflowType}, false)
	if err != nil {
		return out, nil, nil, err
	}
	reader := catalogreadmodel.New(tx)
	configured, err := reader.ReadMarketingPlanVersion(ctx, taskIdentity.SkillVersionID)
	if err != nil {
		return out, nil, nil, err
	}
	if configured.Plan == nil {
		return out, nil, nil, creation.ErrUnavailable
	}
	if err := s.requireSampleQuoteReady(source.SamplePolicy, *configured.Plan); err != nil {
		return out, nil, nil, err
	}
	refs := catalog.MarketingPlanTiers(*configured.Plan)
	ids := []string{}
	for _, ref := range refs {
		if !slices.Contains(ids, ref.TierID) {
			ids = append(ids, ref.TierID)
		}
	}
	sort.Strings(ids)
	prices := map[string]catalog.TierPriceSnapshot{}
	for _, id := range ids {
		price, e := catalog.ReadTierPriceSnapshot(ctx, reader, id)
		if e != nil {
			return out, nil, nil, e
		}
		if !slices.Contains(configured.Capabilities, price.CapabilityCode) {
			return out, nil, nil, creation.ErrUnavailable
		}
		prices[id] = price
	}
	planned, err := catalog.MarketingPlanLines(*configured.Plan, prices)
	if err != nil {
		return out, nil, nil, err
	}
	if err := creation.ValidatePreferenceSelection(source, catalog.BuildPreferenceSupport(taskIdentity.SkillVersionID, configured.Plan, prices)); err != nil {
		return out, nil, nil, err
	}
	parameters, err := platformconfig.ReadSnapshot(ctx, platformconfigstore.New(tx))
	if err != nil {
		return out, nil, nil, err
	}
	regeneration, ok := parameters["marketing_regeneration"]
	if !ok {
		return out, nil, nil, creation.ErrUnavailable
	}
	out = MarketingQuoteSummary{LicenseRegion: source.LicenseRegion, VideoTaskID: task, ProjectRevision: strconv.FormatInt(revision, 10), SkillVersionID: taskIdentity.SkillVersionID, Plan: *configured.Plan, IncludedProcessing: []string{"local_composition", "uploaded_audio_processing"}, RegenerationVersion: regeneration.Version, IncludedRegenerations: regeneration.Value}
	out.Plan.SamplePolicy = source.SamplePolicy
	out.SampleComposition = sampleCompositionForPlan(out.Plan)
	out.ProductionProfile = source.ProductionProfile
	out.firstQuoteWaitRevision = firstQuoteWaitRevision
	out.firstQuoteExpiry = expiry
	specs := []billing.QuoteLineSpec{}
	for _, line := range planned {
		p := line.Price
		scope, _ := json.Marshal(map[string]string{"stage": line.Stage})
		specs = append(specs, billing.QuoteLineSpec{Key: line.Stage, CapabilityCode: p.CapabilityCode, CapabilityVersionID: p.CapabilityVersionID, CapabilitySpec: p.CapabilitySpec, TierID: p.TierID, TierVersionID: p.TierVersionID, TierSpec: p.Spec, PriceVersionID: p.PriceVersionID, Unit: p.Unit, CreditsPerUnit: p.CreditsPerUnit, Quantity: line.MaxQuantity, MaxQuantity: line.MaxQuantity, Scope: scope})
	}
	raw, _ := json.Marshal(struct {
		Summary      MarketingQuoteSummary
		Lines        []billing.QuoteLineSpec
		WaitRevision int64 `json:"waitRevision,omitempty"`
	}{out, specs, waitRevision})
	digest := sha256.Sum256(raw)
	out.Digest = hex.EncodeToString(digest[:])
	frozen, err := json.Marshal(parameters)
	return out, specs, frozen, err
}

func (s *Service) MarketingQuoteSummary(ctx context.Context, session identity.Session, wid, project, task string) (MarketingQuoteSummary, error) {
	var out MarketingQuoteSummary
	if s == nil || s.transactions == nil || s.creation == nil {
		return out, creation.ErrUnavailable
	}
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		var err error
		out, _, _, err = s.marketingSummaryTx(ctx, tx, session, wid, project, task)
		return err
	})
	return out, err
}
func marketingQuoteView(row billing.QuoteRecord) (MarketingTotalQuote, error) {
	var out MarketingTotalQuote
	var snapshot struct {
		Lines           []billing.QuoteLineSnapshot `json:"lines"`
		EstimateCredits int64                       `json:"estimateCredits"`
		MaxCredits      int64                       `json:"maxCredits"`
	}
	var scope marketingQuoteScope
	if json.Unmarshal(row.Scope, &scope) != nil || scope.Kind != "marketing_total" || scope.Summary.Digest == "" || json.Unmarshal(row.Snapshot, &snapshot) != nil || row.ExpiresAt == nil ||
		(scope.Summary.SampleComposition != nil && !scope.Summary.matchesSampleComposition()) {
		return out, identity.ErrConflict
	}
	out = MarketingTotalQuote{QuoteID: strings.TrimPrefix(row.Key, "quote:"), Summary: scope.Summary, Lines: snapshot.Lines, EstimateCredits: strconv.FormatInt(snapshot.EstimateCredits, 10), MaxCredits: strconv.FormatInt(snapshot.MaxCredits, 10), ExpiresAt: row.ExpiresAt.UTC().Format(time.RFC3339), Status: row.Status}
	return out, nil
}
func (s *Service) CreateMarketingTotalQuote(ctx context.Context, session identity.Session, wid, project, task, reviewedDigest, key string) (MarketingTotalQuote, error) {
	var out MarketingTotalQuote
	if s == nil || s.transactions == nil || s.billing == nil || s.creation == nil {
		return out, creation.ErrUnavailable
	}
	if !productionKey(key) {
		return out, identity.ErrInvalid
	}
	action, _ := json.Marshal([]string{wid, session.UserID, key})
	actionHash := sha256.Sum256(action)
	id := "marketing-" + hex.EncodeToString(actionHash[:])
	body, _ := json.Marshal([]string{wid, project, task, reviewedDigest})
	bodyHash := sha256.Sum256(body)
	requestHash := hex.EncodeToString(bodyHash[:])
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		if _, _, err := s.creation.LoadProject(ctx, creationstore.New(tx, creationstore.References{}), wid, project, true); err != nil {
			return err
		}
		store := billingstore.New(tx)
		if _, found, err := s.billing.ReplayQuoteTx(ctx, store, wid, id, requestHash); err != nil {
			return err
		} else if found {
			row, err := store.ReadQuote(ctx, wid, id, false)
			if err != nil {
				return err
			}
			quote, err := marketingQuoteView(row)
			if err != nil {
				return err
			}
			if row.Status == "open" {
				if err := requireCurrentSupplementQuoteReplay(ctx, creationstore.New(tx, creationstore.References{}), wid, task, row.Scope); err != nil {
					return err
				}
			}
			out = quote
			return nil
		}
		summary, lines, parameters, err := s.marketingSummaryTx(ctx, tx, session, wid, project, task)
		if err != nil {
			return err
		}
		if summary.Digest != reviewedDigest {
			return identity.ErrConflict
		}
		createStore := creationstore.New(tx, s.admissionReferences.Bind(tx))
		input := creation.IntentInput{ProjectRef: project, VideoTaskID: task, Stage: "script"}
		var intent creation.StageIntent
		quotedWaitRevision := int64(noFirstQuoteWaitRevision)
		if summary.firstQuoteWaitRevision != nil {
			quotedWaitRevision = *summary.firstQuoteWaitRevision
		}
		if summary.firstQuoteExpiry == "" {
			if quotedWaitRevision >= 0 {
				deadline, err := createStore.FirstQuoteWaitDeadline(ctx, wid, task, quotedWaitRevision)
				if err != nil {
					return err
				}
				if err := checkFirstQuoteWaitDeadline(ctx, createStore, deadline); err != nil {
					return err
				}
			}
			intent, err = s.creation.PrepareConfirmationTx(ctx, createStore, session, wid, input)
		} else {
			if s.assets == nil {
				return creation.ErrUnavailable
			}
			if _, err := s.confirmationGatesTx(ctx, tx, session, wid, project, creation.StageIntent{}); err != nil {
				return err
			}
			if _, err := createStore.LockStage(ctx, wid, task, input.Stage); err != nil {
				return err
			}
			if err := creation.ReturnToFirstQuoteWaitTx(ctx, createStore, wid, task, summary.firstQuoteExpiry, quotedWaitRevision); err != nil {
				return err
			}
			input.Key = "wait-return-" + summary.firstQuoteExpiry
			intent, err = s.creation.BeginNextConfirmationTx(ctx, createStore, session, wid, input)
			if err == nil {
				err = recordTaskWaitTx(ctx, tx, createStore, wid, task, creation.WaitForQuote)
			}
			quotedWaitRevision++
		}
		if err != nil {
			return err
		}
		scope, _ := json.Marshal(marketingQuoteScope{Kind: "marketing_total", DocumentDigest: summary.Digest, Summary: summary, FirstQuoteWaitRevision: quotedWaitRevision})
		err = s.billing.CreateQuoteTx(ctx, store, wid, billing.QuoteSpec{ID: id, RequestHash: requestHash, ConfirmationID: intent.ConfirmationID, ProjectRef: project, ProjectRevision: mustRevision(summary.ProjectRevision), Scope: scope, Lines: lines, ParameterSnapshot: parameters}, billing.QuoteExpiresAt(s.now()))
		if err != nil {
			return err
		}
		row, err := store.ReadQuote(ctx, wid, id, false)
		if err != nil {
			return err
		}
		out, err = marketingQuoteView(row)
		return err
	})
	if err != nil {
		return MarketingTotalQuote{}, err
	}
	return out, nil
}

// A lost creation response can restore its open quote only while the
// supplement lifecycle has not retired that quote's review revision.
func requireCurrentSupplementQuoteReplay(ctx context.Context, store *creationstore.Store, wid, task string, scopeJSON json.RawMessage) error {
	revision, _, err := store.LatestFirstQuoteInputWait(ctx, wid, task)
	if err != nil || revision == 0 {
		return err
	}
	var scope marketingQuoteScope
	if err := json.Unmarshal(scopeJSON, &scope); err != nil {
		return err
	}
	if scope.FirstQuoteWaitRevision >= 0 && revision > scope.FirstQuoteWaitRevision {
		return billing.ErrQuoteExpired
	}
	return nil
}

func (s *Service) ConfirmMarketingTotalQuote(ctx context.Context, session identity.Session, wid, project, task, quote, key string) error {
	if !productionKey(key) {
		return identity.ErrInvalid
	}
	if task == "" {
		return identity.ErrInvalid
	}
	return s.confirmQuoteAndSubmit(ctx, session, wid, project, quote, key, task)
}
