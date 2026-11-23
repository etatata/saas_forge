// Package application contains cross-domain use cases. It owns transaction
// assembly while billing, creation, assets and workflow retain their facts.
package application

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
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
)

type WorkspaceTransactions interface {
	RevalidateWorkspaceTx(context.Context, *sql.Tx, identity.Session, string) error
	WithWorkspaceTx(context.Context, identity.Session, string, func(*sql.Tx) error) error
}

type Service struct {
	admissionReferences   creationstore.ReferenceQueries
	transactions          WorkspaceTransactions
	billing               *billing.Service
	creation              *creation.Service
	assets                *assets.Service
	parameters            *platformconfig.Service
	now                   kernel.Clock
	sampleProductionReady bool
}

func New(transactions WorkspaceTransactions, bill *billing.Service, create *creation.Service, asset *assets.Service, parameters *platformconfig.Service, now kernel.Clock) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{transactions: transactions, billing: bill, creation: create, assets: asset, parameters: parameters, now: now}
}

type QuoteLineRequest = billing.QuoteLineSelection

type QuoteRequest struct {
	ConfirmationID  string
	Lines           []QuoteLineRequest
	ID              string
	WorkspaceID     string
	ProjectRef      string
	TierID          string
	Quantity        string
	Scope           json.RawMessage
	EstimateCredits int64
	MaxCredits      int64
}

func (s *Service) CreateQuote(ctx context.Context, session identity.Session, req QuoteRequest) (billing.Quote, error) {
	if s == nil || s.transactions == nil || s.billing == nil || s.creation == nil || req.WorkspaceID == "" || req.ProjectRef == "" {
		return billing.Quote{}, identity.ErrInvalid
	}
	var out billing.Quote
	err := s.transactions.WithWorkspaceTx(ctx, session, req.WorkspaceID, func(tx *sql.Tx) error {
		_, revision, err := s.creation.LoadProject(ctx, creationstore.New(tx, creationstore.References{}), req.WorkspaceID, req.ProjectRef, true)
		if err != nil {
			return err
		}

		if req.EstimateCredits != 0 || req.MaxCredits != 0 {
			return identity.ErrInvalid
		}
		requested := req.Lines
		if len(requested) == 0 {
			if req.TierID == "" || req.Quantity == "" {
				return identity.ErrInvalid
			}
			requested = []QuoteLineRequest{{Key: "unit:0", TierID: req.TierID, Quantity: req.Quantity}}
		} else if req.TierID != "" || req.Quantity != "" {
			return identity.ErrInvalid
		}
		if len(requested) > 10000 {
			return identity.ErrInvalid
		}
		requestHash, err := billing.QuoteRequestHash(req.ProjectRef, req.Scope, requested, req.ConfirmationID)
		if err != nil {
			return err
		}
		replay, found, err := s.billing.ReplayQuoteTx(ctx, billingstore.New(tx), req.WorkspaceID, req.ID, requestHash)
		if err != nil {
			return err
		}
		if found {
			out = replay
			return nil
		}
		if req.ConfirmationID != "" {
			if _, err := s.creation.RequireCurrentConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), req.WorkspaceID, req.ProjectRef, req.ConfirmationID); err != nil {
				return err
			}
		}

		tierIDs := []string{}
		seen := map[string]bool{}
		for _, line := range requested {
			if !seen[line.TierID] {
				tierIDs = append(tierIDs, line.TierID)
				seen[line.TierID] = true
			}
		}
		sort.Strings(tierIDs)
		prices := map[string]catalog.TierPriceSnapshot{}
		for _, id := range tierIDs {
			price, err := catalog.ReadTierPriceSnapshot(ctx, catalogreadmodel.New(tx), id)
			if err != nil {
				return err
			}
			prices[id] = price
		}
		specs := make([]billing.QuoteLineSpec, 0, len(requested))
		for _, line := range requested {
			price := prices[line.TierID]
			specs = append(specs, billing.QuoteLineSpec{Key: line.Key, CapabilityCode: price.CapabilityCode, CapabilityVersionID: price.CapabilityVersionID, CapabilitySpec: price.CapabilitySpec, TierID: price.TierID, TierVersionID: price.TierVersionID, TierSpec: price.Spec, PriceVersionID: price.PriceVersionID, Unit: price.Unit, CreditsPerUnit: price.CreditsPerUnit, Quantity: line.Quantity, MaxQuantity: line.MaxQuantity, Scope: line.Scope})
		}
		parameterSnapshot, err := platformconfig.ReadSnapshot(ctx, platformconfigstore.New(tx))
		if err != nil {
			return err
		}
		if len(parameterSnapshot) == 0 {
			return billing.ErrUnavailable
		}
		raw, err := json.Marshal(parameterSnapshot)
		if err != nil {
			return err
		}
		spec := billing.QuoteSpec{ID: req.ID, ConfirmationID: req.ConfirmationID, RequestHash: requestHash, ProjectRef: req.ProjectRef, ProjectRevision: revision, Scope: req.Scope, Lines: specs, ParameterSnapshot: raw}
		if err := s.billing.CreateQuoteTx(ctx, billingstore.New(tx), req.WorkspaceID, spec, billing.QuoteExpiresAt(s.now())); err != nil {
			return err
		}
		out, err = s.billing.QuoteTx(ctx, billingstore.New(tx), req.WorkspaceID, req.ID)
		if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return billing.Quote{}, err
	}
	return out, nil
}

func (s *Service) ConfirmQuoteAndSubmit(ctx context.Context, session identity.Session, workspaceID, projectRef, quoteID, idempotencyKey string) error {
	return s.confirmQuoteAndSubmit(ctx, session, workspaceID, projectRef, quoteID, idempotencyKey, "")
}

func (s *Service) confirmQuoteAndSubmit(ctx context.Context, session identity.Session, workspaceID, projectRef, quoteID, idempotencyKey, expectedMarketingTask string) error {
	if s == nil || s.transactions == nil || s.billing == nil || s.creation == nil || s.assets == nil {
		return identity.ErrInvalid
	}
	var rejected creation.RejectedConfirmation
	var rejectionReason string
	reject := func(reason string) {
		rejectionReason = reason
		rejected.OccurredAt = s.now().UTC().Truncate(time.Microsecond)
	}
	err := s.transactions.WithWorkspaceTx(ctx, session, workspaceID, func(tx *sql.Tx) error {
		_, revision, err := s.creation.LoadProject(ctx, creationstore.New(tx, creationstore.References{}), workspaceID, projectRef, true)
		if err != nil {
			return err
		}
		binding, err := s.billing.QuoteContextTx(ctx, billingstore.New(tx), workspaceID, quoteID)
		if err != nil {
			return err
		}
		if binding.ProjectRef != projectRef {
			return identity.ErrConflict
		}
		if expectedMarketingTask != "" {
			var scope marketingQuoteScope
			if json.Unmarshal(binding.Scope, &scope) != nil || scope.Kind != "marketing_total" || scope.Summary.VideoTaskID != expectedMarketingTask {
				return identity.ErrConflict
			}
		}
		replay, err := workflow.ReplayTx(ctx, workflowstore.New(tx), workspaceID, projectRef, binding.UnitID, idempotencyKey)
		if err != nil {
			return err
		}
		if replay {
			if err := s.transactions.RevalidateWorkspaceTx(ctx, tx, session, workspaceID); err != nil {
				return err
			}
			if binding.ConfirmationID != "" {
				if err := workflow.RequireRunReceiptTx(ctx, workflowstore.New(tx), workspaceID, binding.ConfirmationID, projectRef, binding.UnitID); err != nil {
					return err
				}
				return s.creation.RequireQueuedConfirmationReceiptTx(ctx, creationstore.New(tx, creationstore.References{}), workspaceID, binding.ConfirmationID, projectRef, binding.UnitID)
			}
			return nil
		}
		if binding.Status == "confirmed" {
			_, role, err := workspace.NameAndRole(ctx, workspacestore.New(tx), session.UserID, workspaceID, false)
			if err != nil {
				return err
			}
			if role == "member" {
				return identity.ErrConflict
			}
		}
		var quoteScope struct {
			Kind string `json:"kind"`
		}
		if len(binding.Scope) > 0 && json.Unmarshal(binding.Scope, &quoteScope) != nil {
			return identity.ErrConflict
		}
		var marketingScope marketingQuoteScope
		if quoteScope.Kind == "marketing_total" {
			if json.Unmarshal(binding.Scope, &marketingScope) != nil {
				return identity.ErrConflict
			}
			if !marketingScope.Summary.matchesSampleComposition() {
				return billing.ErrQuoteExpired
			}
		}
		var intent creation.StageIntent
		var waitDeadline time.Time
		createStore := creationstore.New(tx, creationstore.References{})
		if binding.ConfirmationID != "" {
			intent, err = s.creation.RequireCurrentConfirmationTx(ctx, createStore, workspaceID, projectRef, binding.ConfirmationID)
			if intent.ConfirmationID != "" {
				rejected = creation.RejectedConfirmation{ProjectID: projectRef, TaskID: intent.VideoTaskID, ConfirmationID: intent.ConfirmationID, UnitID: binding.UnitID, ActorID: session.UserID, ActionDigest: fmt.Sprintf("%x", sha256.Sum256([]byte(idempotencyKey)))}
			}
			if intent.VideoTaskID != "" && (err == nil || errors.Is(err, identity.ErrConflict)) {
				inputRevision, inputOpenedAt, waitErr := createStore.LatestFirstQuoteInputWait(ctx, workspaceID, intent.VideoTaskID)
				if waitErr != nil {
					return waitErr
				}
				legacyBeforeInput := marketingScope.Summary.Digest == "" && !intent.CreatedAt.After(inputOpenedAt)
				staleFirstQuote := quoteScope.Kind == "marketing_total" && marketingScope.FirstQuoteWaitRevision >= 0 && inputRevision > marketingScope.FirstQuoteWaitRevision
				if inputRevision > 0 && (legacyBeforeInput || staleFirstQuote) {
					reject("QUOTE_EXPIRED")
					return billing.ErrQuoteExpired
				}
			}
			if quoteScope.Kind == "marketing_total" && intent.VideoTaskID != "" && (err == nil || errors.Is(err, identity.ErrConflict)) {
				if marketingScope.FirstQuoteWaitRevision >= 0 {
					var waitErr error
					waitDeadline, waitErr = createStore.FirstQuoteWaitDeadline(ctx, workspaceID, intent.VideoTaskID, marketingScope.FirstQuoteWaitRevision)
					if waitErr != nil {
						return waitErr
					}
					if waitErr = checkFirstQuoteWaitDeadline(ctx, createStore, waitDeadline); waitErr != nil {
						if errors.Is(waitErr, billing.ErrQuoteExpired) {
							reject("QUOTE_EXPIRED")
						}
						return waitErr
					}
					if err == nil && marketingScope.Summary.Digest != "" {
						current, outcomeErr := createStore.ReadTaskOutcome(ctx, workspaceID, intent.VideoTaskID)
						if outcomeErr != nil {
							return outcomeErr
						}
						if current.ScopeID == "" && current.Cycle == 0 && current.Revision != marketingScope.FirstQuoteWaitRevision {
							reject("QUOTE_EXPIRED")
							return billing.ErrQuoteExpired
						}
					}
				}
			}
			if err != nil {
				if errors.Is(err, identity.ErrConflict) {
					reject("CONFIRMATION_STALE")
				}
				return err
			}
		}
		if binding.ProjectRef != projectRef || binding.ProjectRevision != revision {
			reject("CONFIRMATION_STALE")
			return identity.ErrConflict
		}
		if reason, err := s.confirmationGatesTx(ctx, tx, session, workspaceID, projectRef, intent); err != nil {
			if reason != "" {
				reject(reason)
			}
			return err
		}
		unitID, err := s.billing.ConfirmQuoteTx(ctx, billingstore.New(tx), workspaceID, quoteID, s.now, memberFeeConfirmation(tx, session.UserID, workspaceID))
		if err != nil {
			switch {
			case errors.Is(err, billing.ErrMemberFeeLimit):
				reject("CONFIRMATION_FORBIDDEN")
			case errors.Is(err, billing.ErrInsufficientCredits):
				reject("INSUFFICIENT_CREDITS")
			case errors.Is(err, billing.ErrQuoteExpired):
				reject("QUOTE_EXPIRED")
			case errors.Is(err, identity.ErrConflict):
				reject("QUOTE_CONFLICT")
			}
			return err
		}
		if quoteScope.Kind == "marketing_total" {
			if binding.ConfirmationID == "" || intent.WorkflowType != "marketing_video" {
				return identity.ErrConflict
			}
			if _, err := s.billing.AttachMarketingBudgetTx(ctx, billingstore.New(tx), workspaceID, projectRef, intent.VideoTaskID, intent.ProjectRevision, mustDigestFromQuote(binding), quoteID); err != nil {
				return err
			}
		}
		if binding.ConfirmationID != "" {
			run, err := workflow.StartRunTx(ctx, workflowstore.New(tx), workflow.RunInput{RequestID: intent.RequestID, WorkspaceID: workspaceID, ProjectID: projectRef, VideoTaskID: intent.VideoTaskID, ConfirmationID: intent.ConfirmationID, UnitID: unitID, WorkflowType: intent.WorkflowType, Stage: intent.Stage, ProjectRevision: revision}, s.now().UTC())
			if err != nil {
				return err
			}
			phase := "preview"
			if intent.Stage == "production" && quoteScope.Kind != "marketing_total" {
				phase = "production"
			}
			if err := registerTaskExecutionTx(ctx, tx, workspaceID, run.JobID, phase); err != nil {
				return err
			}
			if err := s.creation.RecordQueuedConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), workspaceID, creation.QueuedConfirmation{ProjectID: projectRef, TaskID: intent.VideoTaskID, ConfirmationID: intent.ConfirmationID, UnitID: unitID, RunID: run.ID, ActorID: session.UserID}); err != nil {
				return err
			}
		}
		if err := workflow.SubmitTx(ctx, workflowstore.New(tx), workspaceID, projectRef, revision, unitID, idempotencyKey); err != nil {
			return err
		}
		// Task/run/outbox insertion can wait after the initial gates. Any late
		// rejection rolls their writes and the reservation back together.
		reason, err := s.confirmationGatesTx(ctx, tx, session, workspaceID, projectRef, intent)
		if err != nil {
			if reason != "" {
				reject(reason)
			}
			return err
		}
		err = checkFirstQuoteWaitDeadline(ctx, createStore, waitDeadline)
		if errors.Is(err, billing.ErrQuoteExpired) {
			reject("QUOTE_EXPIRED")
		}
		return err
	})
	if err != nil && rejectionReason != "" && rejected.ConfirmationID != "" {
		rejected.ReasonCode = rejectionReason
		recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		if recordErr := s.transactions.WithWorkspaceTx(recordCtx, session, workspaceID, func(tx *sql.Tx) error {
			if _, _, err := s.creation.LoadProject(recordCtx, creationstore.New(tx, creationstore.References{}), workspaceID, projectRef, true); err != nil {
				return err
			}
			return s.creation.RecordRejectedConfirmationTx(recordCtx, creationstore.New(tx, creationstore.References{}), workspaceID, rejected)
		}); recordErr != nil {
			return fmt.Errorf("persist confirmation rejection: %w", recordErr)
		}
	}
	return err
}

func mustDigestFromQuote(binding billing.QuoteContext) string {
	var v struct {
		DocumentDigest string `json:"documentDigest"`
	}
	_ = json.Unmarshal(binding.Scope, &v)
	if len(v.DocumentDigest) == 64 {
		return v.DocumentDigest
	}
	return strings.Repeat("0", 64)
}
