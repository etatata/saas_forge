package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"time"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/platformconfig"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

type taskWaitRecoveryQuoteScope struct {
	workflow.TaskWaitRecoveryTerms
	Kind                string                          `json:"kind"`
	TaskOutcomeRevision int64                           `json:"taskOutcomeRevision"`
	Remainder           []billing.TaskWaitRemainderLine `json:"remainder"`
}

type TaskWaitRecoveryOffer struct {
	VideoTaskID        string `json:"videoTaskId"`
	ExpiryEventID      string `json:"expiryEventId"`
	ProjectRevision    string `json:"projectRevision"`
	Capability         string `json:"capability"`
	Quantity           string `json:"quantity"`
	Unit               string `json:"unit"`
	StoryboardRevision string `json:"storyboardRevision,omitempty"`
}

func (s taskWaitRecoveryQuoteScope) storyboardRevision() string {
	if s.Storyboard != nil {
		return s.Storyboard.Revision
	}
	return ""
}

// ReadTaskWaitRecoveryOffer finds the current scoped wait and checks that it
// still has a priced remainder. It writes no authorization or billing facts.
func (s *Service) ReadTaskWaitRecoveryOffer(ctx context.Context, session identity.Session, wid, project, task string) (TaskWaitRecoveryOffer, error) {
	var offer TaskWaitRecoveryOffer
	if s == nil || s.transactions == nil || s.creation == nil || s.billing == nil || s.assets == nil {
		return offer, creation.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, project, task) {
		return offer, kernel.ErrInvalid
	}
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		var err error
		offer, err = s.readTaskWaitRecoveryOfferTx(ctx, tx, session, wid, project, task)
		if err != nil {
			return err
		}
		return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
	})
	if err != nil {
		return TaskWaitRecoveryOffer{}, err
	}
	return offer, nil
}

func (s *Service) readTaskWaitRecoveryOfferTx(ctx context.Context, tx *sql.Tx, session identity.Session, wid, project, task string) (TaskWaitRecoveryOffer, error) {
	var offer TaskWaitRecoveryOffer
	creates := creationstore.New(tx, creationstore.References{})
	_, revision, err := s.creation.LoadProject(ctx, creates, wid, project, true)
	if err != nil {
		return offer, err
	}
	if _, err := s.confirmationGatesTx(ctx, tx, session, wid, project, creation.StageIntent{}); err != nil {
		return offer, err
	}
	current, err := creates.ReadTaskOutcome(ctx, wid, task)
	if err != nil {
		return offer, err
	}
	if current.ProjectID != project {
		return offer, kernel.ErrNotFound
	}
	event, err := liveReleasedPreviewExpiry(ctx, tx, current)
	if err != nil {
		return offer, err
	}
	if event == "" {
		event, err = creates.FindCurrentScopedTaskWaitExpiry(ctx, current)
		if err != nil {
			return offer, err
		}
	}
	scope, line, _, _, err := s.authorizedTaskWaitRecoveryTermsTx(ctx, tx, current, event, revision)
	if err != nil {
		return offer, err
	}
	return TaskWaitRecoveryOffer{
		VideoTaskID: task, ExpiryEventID: event, ProjectRevision: strconv.FormatInt(revision, 10),
		Capability: line.CapabilityCode, Quantity: scope.Demand.Quantity, Unit: line.Unit, StoryboardRevision: scope.storyboardRevision(),
	}, nil
}

// CreateTaskWaitRecoveryQuote prepares the commercial terms for a new explicit
// authorization of the same task. Recovery execution must consume the quote in
// its own authorization transaction before any reservation or outbound work.
func (s *Service) CreateTaskWaitRecoveryQuote(ctx context.Context, session identity.Session, wid, project, task, expiry, projectRevision, storyboardRevision, key string) (billing.Quote, error) {
	var quote billing.Quote
	if s == nil || s.transactions == nil || s.creation == nil || s.billing == nil || s.assets == nil {
		return quote, creation.ErrUnavailable
	}
	revision, err := strconv.ParseInt(projectRevision, 10, 64)
	if err != nil || revision < 0 || strconv.FormatInt(revision, 10) != projectRevision || !resourceIDForOutcome(wid, project, task, expiry) || !productionKey(key) {
		return quote, kernel.ErrInvalid
	}
	if storyboardRevision != "" {
		doc, err := strconv.ParseInt(storyboardRevision, 10, 64)
		if err != nil || doc <= 0 || strconv.FormatInt(doc, 10) != storyboardRevision {
			return quote, kernel.ErrInvalid
		}
	}
	quoteID := "wait-recovery-" + m1Digest([]string{wid, session.UserID, key})
	input := []string{wid, project, task, expiry, projectRevision}
	if storyboardRevision != "" {
		input = append(input, storyboardRevision)
	}
	hash := m1Digest(input)
	err = s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		creates := creationstore.New(tx, creationstore.References{})
		_, currentRevision, err := s.creation.LoadProject(ctx, creates, wid, project, true)
		if err != nil {
			return err
		}
		if _, err := s.confirmationGatesTx(ctx, tx, session, wid, project, creation.StageIntent{}); err != nil {
			return err
		}
		store := billingstore.New(tx)
		if old, found, err := s.billing.ReplayQuoteTx(ctx, store, wid, quoteID, hash); err != nil || found {
			quote = old
			return err
		}
		if currentRevision != revision {
			return kernel.ErrConflict
		}
		current, err := creates.ReadTaskOutcome(ctx, wid, task)
		if err != nil {
			return err
		}
		if current.ProjectID != project {
			return kernel.ErrNotFound
		}
		terms, spec, _, _, err := s.authorizedTaskWaitRecoveryTermsTx(ctx, tx, current, expiry, revision)
		if err != nil {
			return err
		}
		prepare := s.creation.PrepareTaskWaitRecoveryConfirmationTx
		if terms.ReleasedPreviewRevision != 0 && current.Status == "awaiting_confirmation" {
			prepare = s.creation.PrepareReleasedPreviewProductionConfirmationTx
		}
		intent, err := prepare(ctx, creates, session, wid, project, task, quoteID)
		if err != nil {
			return err
		}
		if terms.storyboardRevision() != storyboardRevision {
			return kernel.ErrConflict
		}
		scope, err := json.Marshal(terms)
		if err != nil {
			return err
		}
		params, err := platformconfig.ReadSnapshot(ctx, platformconfigstore.New(tx))
		if err != nil {
			return err
		}
		paramSnapshot, err := json.Marshal(params)
		if err != nil {
			return err
		}
		if err := s.billing.CreateQuoteTx(ctx, store, wid, billing.QuoteSpec{ID: quoteID, RequestHash: hash, ConfirmationID: intent.ConfirmationID, Lines: []billing.QuoteLineSpec{spec},
			ProjectRef: project, ProjectRevision: revision, Scope: scope, ParameterSnapshot: paramSnapshot}, billing.QuoteExpiresAt(s.now())); err != nil {
			return err
		}
		if _, err := s.confirmationGatesTx(ctx, tx, session, wid, project, creation.StageIntent{}); err != nil {
			return err
		}
		quote, err = s.billing.QuoteTx(ctx, store, wid, quoteID)
		return err
	})
	if err != nil {
		return billing.Quote{}, err
	}
	if quote.Status == "open" && !s.now().Before(quote.ExpiresAt) {
		quote.Status = "expired"
	}
	return quote, nil
}

func (s *Service) authorizedTaskWaitRecoveryTermsTx(ctx context.Context, tx *sql.Tx, current creation.TaskOutcome, event string, revision int64) (taskWaitRecoveryQuoteScope, billing.QuoteLineSpec, creation.TaskWaitExpiry, time.Time, error) {
	var scope taskWaitRecoveryQuoteScope
	var line billing.QuoteLineSpec
	creates := creationstore.New(tx, creationstore.References{})
	expired, err := creates.ReadTaskWaitExpiry(ctx, current.WorkspaceID, event)
	if err != nil {
		return scope, line, expired, time.Time{}, err
	}
	if expired.ProjectID != current.ProjectID || expired.TaskID != current.TaskID {
		return scope, line, expired, time.Time{}, kernel.ErrNotFound
	}
	if current.Status == "awaiting_confirmation" {
		previous, err := releasedPreviewExpiry(ctx, tx, current)
		if err != nil {
			return scope, line, expired, time.Time{}, err
		}
		if previous != event {
			return scope, line, expired, time.Time{}, kernel.ErrConflict
		}
		deadline, err := creates.CurrentTaskWaitDeadline(ctx, current.WorkspaceID, current.TaskID, creation.WaitForStoryboard)
		if err != nil {
			return scope, line, expired, time.Time{}, err
		}
		scope, line, err = s.releasedPreviewProductionTermsTx(ctx, tx, expired, current, revision)
		return scope, line, expired, deadline, err
	}
	if expired.ScopeID == "" || current.Status != "user_not_continued" || current.Revision != expired.Revision || current.ScopeID != expired.ScopeID || current.Cycle != expired.Cycle {
		return scope, line, expired, time.Time{}, kernel.ErrConflict
	}
	scope, line, err = s.taskWaitRecoveryTermsTx(ctx, tx, expired, revision)
	return scope, line, expired, time.Time{}, err
}

func (s *Service) taskWaitRecoveryTermsTx(ctx context.Context, tx *sql.Tx, expired creation.TaskWaitExpiry, revision int64) (taskWaitRecoveryQuoteScope, billing.QuoteLineSpec, error) {
	var quote taskWaitRecoveryQuoteScope
	var spec billing.QuoteLineSpec
	creates := creationstore.New(tx, creationstore.References{})
	wait, err := creates.ReadTaskWait(ctx, expired.WorkspaceID, expired.WaitID)
	if err != nil {
		return quote, spec, err
	}
	scope, found, err := creates.FindExecutionScope(ctx, expired.WorkspaceID, expired.ScopeID)
	if err != nil {
		return quote, spec, err
	}
	if !found || scope.TaskID != expired.TaskID {
		return quote, spec, kernel.ErrConflict
	}
	record, regenerated, err := findRegenerationScope(ctx, tx, expired.WorkspaceID, expired.ScopeID, scope.CommandKind)
	if err != nil {
		return quote, spec, err
	}
	if wait.Kind == creation.WaitForStoryboard && regenerated && record.FundingUnitID != "" && record.ExpiryEventID != "" {
		current, err := creates.ReadTaskOutcome(ctx, expired.WorkspaceID, expired.TaskID)
		if err != nil {
			return quote, spec, err
		}
		return s.releasedPreviewProductionTermsTx(ctx, tx, expired, current, revision)
	}
	root, cycle := expired.ScopeID, expired.Cycle
	fallback := regenerated && wait.Kind == creation.WaitForRecovery
	if fallback {
		if record.TaskID != expired.TaskID {
			return quote, spec, kernel.ErrConflict
		}
		root = record.SourceRootJobID
	}
	jobs := workflowstore.New(tx)
	facts, err := jobs.LockExecutionOutcome(ctx, expired.WorkspaceID, root)
	if err != nil {
		return quote, spec, err
	}
	if facts.Run.ProjectID != expired.ProjectID || facts.Run.VideoTaskID != expired.TaskID || facts.Graph == nil || facts.Graph.Scope.ProjectRevision != revision {
		return quote, spec, kernel.ErrConflict
	}
	if fallback {
		cycle = facts.TaskCycle()
	}
	source, err := workflow.FreezeTaskWaitRecoverySource(facts, cycle)
	if err != nil {
		return quote, spec, err
	}
	var line billing.TaskWaitRemainderLine
	var demand workflow.TaskWaitRecoveryDemand
	var storyboard *workflow.TaskWaitRecoveryProduction
	switch {
	case wait.Kind == creation.WaitForStoryboard || fallback:
		if facts.Evaluation.Status != "succeeded" {
			return quote, spec, kernel.ErrConflict
		}
		line, demand, storyboard, err = s.taskWaitProductionPlanTx(ctx, tx, expired, *facts.Graph)
		if err == nil && regenerated {
			err = requireRegenerationRecoveryPreview(ctx, tx, creates, jobs, facts, storyboard)
		}
	case wait.Kind == creation.WaitForSample:
		if facts.Evaluation.Status != "succeeded" || facts.SampleContinuation != nil {
			return quote, spec, kernel.ErrConflict
		}
		line, demand, storyboard, err = s.taskWaitSamplePlanTx(ctx, tx, expired, facts, source)
	case wait.Kind == creation.WaitForRecovery:
		if facts.SampleContinuation != nil {
			line, demand, storyboard, err = s.taskWaitSamplePlanTx(ctx, tx, expired, facts, source)
			break
		}
		if facts.Graph.Scope.Production.IsSample() && !s.sampleProductionReady {
			return quote, spec, creation.ErrUnavailable
		}
		var lines []billing.TaskWaitRemainderLine
		lines, err = readTaskWaitRemaindersTx(ctx, tx, expired.WorkspaceID, expired.EventID)
		if err != nil {
			return quote, spec, err
		}
		line, demand, err = taskWaitRecoveryDemandTx(ctx, tx, *facts.Graph, source, lines)
	default:
		return quote, spec, kernel.ErrConflict
	}
	if err != nil {
		return quote, spec, err
	}
	consumed, err := billingstore.New(tx).TaskWaitReleaseConsumed(ctx, expired.WorkspaceID, line.CloseActionID)
	if err != nil {
		return quote, spec, err
	}
	if consumed {
		return quote, spec, kernel.ErrConflict
	}
	spec, err = line.CumulativeQuoteSpec(demand.Quantity)
	if err != nil {
		return quote, spec, err
	}
	terms := workflow.TaskWaitRecoveryTerms{ExpiryEventID: expired.EventID, VideoTaskID: expired.TaskID, OriginalScopeID: expired.ScopeID,
		OriginalCycle: expired.Cycle, Source: source, Demand: demand, Storyboard: storyboard, RegenerationFallback: fallback}
	if source.CommandKind == workflow.TaskWaitRecoveryKind && storyboard == nil {
		terms.Continuation = "preview"
		if line.CapabilityCode == "video.image_to_video" {
			terms.Continuation = "production"
		}
	}
	return taskWaitRecoveryQuoteScope{TaskWaitRecoveryTerms: terms, Kind: billing.TaskWaitRecoveryQuoteKind,
		TaskOutcomeRevision: expired.Revision, Remainder: []billing.TaskWaitRemainderLine{line}}, spec, nil
}
