package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"time"

	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

type MarketingRegenerationReceipt struct {
	VideoTaskID string `json:"videoTaskId"`
	ScopeID     string `json:"scopeId"`
}

func (s *Service) RegenerateMarketingPreview(ctx context.Context, session identity.Session, wid, project, task, kind, output, key string) (MarketingRegenerationReceipt, error) {
	var receipt MarketingRegenerationReceipt
	if !resourceIDForOutcome(wid, project, task, output) || !productionKey(key) ||
		(kind != billing.RegenerateScriptAndStoryboard && kind != billing.RegenerateKeyframe) {
		return receipt, kernel.ErrInvalid
	}
	digest := m1Digest(key)
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		creates := creationstore.New(tx, creationstore.References{})
		source, err := s.loadMarketingPreviewTask(ctx, creates, wid, project, task)
		if err != nil {
			return err
		}
		payments := billingstore.New(tx)
		if old, found, err := payments.FindMarketingRegenerationAction(ctx, wid, session.UserID, digest); err != nil {
			return err
		} else if found {
			if old.TaskID != task || old.Kind != kind || old.SourceOutputID != output || old.FundingUnitID != "" {
				return kernel.ErrConflict
			}
			receipt = MarketingRegenerationReceipt{VideoTaskID: task, ScopeID: old.RootJobID}
			return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
		}
		basis, err := s.prepareMarketingRegenerationTx(ctx, tx, creates, payments, session, source, kind, output, false)
		if err != nil {
			return err
		}
		budget, used := basis.budget, basis.used
		jobs := workflowstore.New(tx)
		if err := budget.RequireIncludedRegeneration(kind, used); err != nil {
			return fmt.Errorf("verify frozen regeneration allowance: %w", err)
		}
		root := kernel.NewID()
		at, err := creates.DBNow(ctx)
		if err != nil {
			return err
		}
		if err := jobs.AppendMarketingRegeneration(ctx, basis.origin, root, at); err != nil {
			return fmt.Errorf("queue preview regeneration: %w", err)
		}
		if err := payments.InsertMarketingRegeneration(ctx, billing.MarketingRegeneration{
			WorkspaceID: wid, BudgetID: budget.ID, TaskID: task, RootJobID: root,
			SourceRootJobID: basis.root, SourceOutputID: output, ActorID: session.UserID,
			ActionDigest: digest, Kind: kind, TargetKey: basis.target,
		}); err != nil {
			return fmt.Errorf("record included regeneration: %w", err)
		}
		if _, err := creation.RegisterTaskExecutionTx(ctx, creates, creation.ExecutionScope{
			WorkspaceID: wid, TaskID: task, ProjectID: project, RequestID: source.RequestID,
			RunID: basis.origin.ID, RootJobID: root, CommandKind: workflow.MarketingRegenerationKind,
			CommandID: basis.origin.ConfirmationID, Phase: "preview",
		}); err != nil {
			return fmt.Errorf("register regeneration execution scope: %w", err)
		}
		receipt = MarketingRegenerationReceipt{VideoTaskID: task, ScopeID: root}
		return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
	})
	if err != nil {
		return MarketingRegenerationReceipt{}, err
	}
	return receipt, nil
}

type MarketingRegenerationQuote struct {
	billing.Quote
	Lines []billing.QuoteLineSnapshot
}

type marketingRegenerationQuoteScope struct {
	Kind                                             string `json:"kind"`
	TaskID, RequestID, BudgetID, BudgetRevision      string
	SourceRootID, SourceOutputID, ActionKind, Target string
	SourceCycle                                      int64
	ExpiryEventID                                    string `json:"expiryEventId,omitempty"`
	ActorID                                          string
}

// QuoteMarketingPreviewRegeneration snapshots a paid action without reserving
// Credits or scheduling it. The quote key is independent of the confirm key.
func (s *Service) QuoteMarketingPreviewRegeneration(ctx context.Context, session identity.Session, wid, project, task, kind, output, key string) (MarketingRegenerationQuote, error) {
	var out MarketingRegenerationQuote
	if !resourceIDForOutcome(wid, project, task, output) || !productionKey(key) ||
		(kind != billing.RegenerateScriptAndStoryboard && kind != billing.RegenerateKeyframe) {
		return out, kernel.ErrInvalid
	}
	id := "preview-increment-" + m1Digest([]string{wid, session.UserID, key})
	requestHash := m1Digest([]string{wid, project, task, kind, output})
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		creates := creationstore.New(tx, creationstore.References{})
		source, err := s.loadMarketingPreviewTask(ctx, creates, wid, project, task)
		if err != nil {
			return err
		}
		if err := requireWorkspaceConfirmationRole(ctx, tx, session.UserID, wid); err != nil {
			return err
		}
		payments := billingstore.New(tx)
		quote, found, err := s.billing.ReplayQuoteTx(ctx, payments, wid, id, requestHash)
		if err != nil {
			return err
		}
		if !found {
			basis, err := s.prepareMarketingRegenerationTx(ctx, tx, creates, payments, session, source, kind, output, true)
			if err != nil {
				return err
			}
			line, err := basis.budget.RegenerationIncrementLine(kind, basis.used, basis.expiry != "")
			if err != nil {
				return err
			}
			scope, err := json.Marshal(basis.quoteScope(source, session.UserID, kind, output))
			if err != nil {
				return err
			}
			intent, err := s.creation.PrepareMarketingRegenerationConfirmationTx(ctx, creates, session, wid, project, task, id)
			if err != nil {
				return err
			}
			if err := s.billing.CreateQuoteTx(ctx, payments, wid, billing.QuoteSpec{
				ID: id, RequestHash: requestHash, ProjectRef: project, ProjectRevision: basis.origin.ProjectRevision,
				ConfirmationID: intent.ConfirmationID,
				Scope:          scope, Lines: []billing.QuoteLineSpec{line.QuoteLineSpec}, ParameterSnapshot: basis.budget.ParameterSnapshot,
			}, billing.QuoteExpiresAt(s.now())); err != nil {
				return err
			}
			quote, err = s.billing.QuoteTx(ctx, payments, wid, id)
			if err != nil {
				return err
			}
		}
		binding, err := s.billing.QuoteContextTx(ctx, payments, wid, id)
		if err != nil {
			return err
		}
		out = MarketingRegenerationQuote{Quote: quote, Lines: binding.Lines}
		return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
	})
	if err != nil {
		return MarketingRegenerationQuote{}, err
	}
	if out.Status == "open" && !s.now().Before(out.ExpiresAt) {
		out.Status = "expired"
	}
	return out, nil
}

func (s *Service) ConfirmMarketingPreviewRegeneration(ctx context.Context, session identity.Session, wid, project, task, quoteID, key string) (MarketingRegenerationReceipt, error) {
	var receipt MarketingRegenerationReceipt
	if !resourceIDForOutcome(wid, project, task) || !productionKey(quoteID) || !productionKey(key) {
		return receipt, kernel.ErrInvalid
	}
	digest := m1Digest(key)
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		creates := creationstore.New(tx, creationstore.References{})
		source, err := s.loadMarketingPreviewTask(ctx, creates, wid, project, task)
		if err != nil {
			return err
		}
		payments := billingstore.New(tx)
		binding, err := s.billing.QuoteContextTx(ctx, payments, wid, quoteID)
		if err != nil {
			return err
		}
		var frozen marketingRegenerationQuoteScope
		if json.Unmarshal(binding.Scope, &frozen) != nil || frozen.Kind != billing.MarketingRegenerationQuoteKind ||
			frozen.TaskID != task || frozen.RequestID != source.RequestID || binding.ProjectRef != project || !resourceIDForOutcome(frozen.ActorID) {
			return kernel.ErrConflict
		}
		if old, found, err := payments.FindMarketingRegenerationAction(ctx, wid, session.UserID, digest); err != nil {
			return err
		} else if found {
			if old.TaskID != task || old.FundingUnitID == "" || old.FundingUnitID != binding.UnitID ||
				old.Kind != frozen.ActionKind || old.SourceRootJobID != frozen.SourceRootID || old.SourceOutputID != frozen.SourceOutputID {
				return kernel.ErrConflict
			}
			receipt = MarketingRegenerationReceipt{VideoTaskID: task, ScopeID: old.RootJobID}
			return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
		}
		if frozen.ActorID != session.UserID {
			_, role, err := workspace.NameAndRole(ctx, workspacestore.New(tx), session.UserID, wid, false)
			if err != nil {
				return err
			}
			if role != "owner" && role != "admin" {
				return kernel.ErrForbidden
			}
		}
		basis, err := s.prepareMarketingRegenerationTx(ctx, tx, creates, payments, session, source, frozen.ActionKind, frozen.SourceOutputID, true)
		if err != nil {
			return err
		}
		if frozen != basis.quoteScope(source, frozen.ActorID, frozen.ActionKind, frozen.SourceOutputID) || binding.ProjectRevision != basis.origin.ProjectRevision {
			return kernel.ErrConflict
		}
		line, err := basis.budget.RegenerationIncrementLine(frozen.ActionKind, basis.used, basis.expiry != "")
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(binding.Lines, []billing.QuoteLineSnapshot{line}) {
			return kernel.ErrConflict
		}
		intent, err := s.creation.RequireMarketingRegenerationConfirmationTx(ctx, creates, wid, project, binding.ConfirmationID, basis.expiry != "")
		if err != nil || intent.VideoTaskID != task {
			if err != nil {
				return err
			}
			return kernel.ErrConflict
		}
		unit, err := s.billing.ConfirmMarketingRegenerationQuoteTx(ctx, payments, wid, quoteID, intent.ConfirmationID, s.now, memberFeeConfirmation(tx, session.UserID, wid))
		if err != nil {
			return err
		}
		jobs := workflowstore.New(tx)
		at, err := creates.DBNow(ctx)
		if err != nil {
			return err
		}
		run, err := workflow.StartRunTx(ctx, jobs, workflow.RunInput{WorkspaceID: wid, ProjectID: project, RequestID: source.RequestID,
			VideoTaskID: task, ConfirmationID: intent.ConfirmationID, UnitID: unit, WorkflowType: source.WorkflowType,
			Stage: workflow.MarketingRegenerationKind, ProjectRevision: binding.ProjectRevision}, at)
		if err != nil {
			return err
		}
		if err := payments.InsertMarketingRegeneration(ctx, billing.MarketingRegeneration{WorkspaceID: wid, BudgetID: basis.budget.ID,
			TaskID: task, RootJobID: run.JobID, SourceRootJobID: basis.root, SourceOutputID: frozen.SourceOutputID,
			ActorID: session.UserID, ActionDigest: digest, Kind: frozen.ActionKind, TargetKey: basis.target,
			FundingUnitID: unit, ExpiryEventID: basis.expiry}); err != nil {
			return err
		}
		scope := creation.ExecutionScope{WorkspaceID: wid, TaskID: task, ProjectID: project, RequestID: source.RequestID,
			RunID: run.ID, RootJobID: run.JobID, CommandKind: workflow.MarketingRegenerationKind, CommandID: intent.ConfirmationID, Phase: "preview"}
		if basis.expiry != "" {
			expired, err := creates.ReadTaskWaitExpiry(ctx, wid, basis.expiry)
			if err != nil {
				return err
			}
			_, err = creation.RegisterTaskWaitRecoveryExecutionTx(ctx, creates, scope, expired)
			if err != nil {
				return err
			}
		} else if _, err := creation.RegisterTaskExecutionTx(ctx, creates, scope); err != nil {
			return err
		}
		if err := s.creation.RecordQueuedConfirmationTx(ctx, creates, wid, creation.QueuedConfirmation{
			ProjectID: project, TaskID: task, ConfirmationID: intent.ConfirmationID, UnitID: unit, RunID: run.ID, ActorID: session.UserID,
		}); err != nil {
			return err
		}
		if err := requireTaskWaitUnexpired(ctx, creates, basis.deadline); err != nil {
			return err
		}
		if _, err := s.confirmationGatesTx(ctx, tx, session, wid, project, intent); err != nil {
			return err
		}
		receipt = MarketingRegenerationReceipt{VideoTaskID: task, ScopeID: run.JobID}
		return nil
	})
	if err != nil {
		return MarketingRegenerationReceipt{}, err
	}
	return receipt, nil
}

type marketingRegenerationBasis struct {
	budget               billing.MarketingBudget
	origin               workflow.Run
	root, target, expiry string
	cycle, used          int64
	deadline             time.Time
}

func (b marketingRegenerationBasis) quoteScope(source creation.RequestExecutionIdentity, actor, kind, output string) marketingRegenerationQuoteScope {
	return marketingRegenerationQuoteScope{Kind: billing.MarketingRegenerationQuoteKind, TaskID: source.TaskID, RequestID: source.RequestID,
		BudgetID: b.budget.ID, BudgetRevision: b.budget.Revision, SourceRootID: b.root, SourceOutputID: output, ActionKind: kind,
		Target: b.target, SourceCycle: b.cycle, ExpiryEventID: b.expiry, ActorID: actor}
}

func (s *Service) prepareMarketingRegenerationTx(ctx context.Context, tx *sql.Tx, creates *creationstore.Store, payments *billingstore.Store, session identity.Session, source creation.RequestExecutionIdentity, kind, output string, allowReleased bool) (marketingRegenerationBasis, error) {
	wid, project, task := source.WorkspaceID, source.ProjectID, source.TaskID
	if err := requireWorkspaceConfirmationRole(ctx, tx, session.UserID, wid); err != nil {
		return marketingRegenerationBasis{}, err
	}
	if err := workspace.RequireUnrestricted(ctx, workspacestore.New(tx), wid); err != nil {
		return marketingRegenerationBasis{}, err
	}
	if _, err := s.requestPolicySourceTx(ctx, tx, source, true); err != nil {
		return marketingRegenerationBasis{}, fmt.Errorf("verify original request for regeneration: %w", err)
	}
	if err := s.assets.RequireProjectLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, s.creation)), wid, project, s.now()); err != nil {
		return marketingRegenerationBasis{}, err
	}
	preview, err := readMarketingStagePreviewTx(ctx, tx, creates, source)
	if err != nil {
		return marketingRegenerationBasis{}, err
	}
	current, err := creates.ReadTaskOutcome(ctx, wid, task)
	if err != nil {
		return marketingRegenerationBasis{}, err
	}
	root, cycle := preview.rootJobID, preview.cycle
	var expiry string
	var deadline time.Time
	if allowReleased && kind == billing.RegenerateKeyframe && current.Status == "user_not_continued" && preview.previousRootJobID != "" {
		expiry, err = creates.FindCurrentScopedTaskWaitExpiry(ctx, current)
		if err != nil {
			return marketingRegenerationBasis{}, err
		}
		root, cycle = preview.previousRootJobID, preview.previousCycle
	} else if !preview.ProductionConfirmable || current.ScopeID != root || current.Status != "awaiting_confirmation" {
		return marketingRegenerationBasis{}, ErrMarketingPreviewNotReady
	} else {
		deadline, err = creates.CurrentTaskWaitDeadline(ctx, wid, task, creation.WaitForStoryboard)
		if err != nil {
			return marketingRegenerationBasis{}, err
		}
	}
	target, err := regenerationTarget(preview, kind, output)
	if err != nil {
		return marketingRegenerationBasis{}, err
	}
	jobs := workflowstore.New(tx)
	origin, err := jobs.ReadExecutionRoot(ctx, wid, root)
	if err != nil {
		return marketingRegenerationBasis{}, err
	}
	budget, found, err := payments.ReadMarketingBudget(ctx, wid, task, true)
	if err != nil {
		return marketingRegenerationBasis{}, err
	}
	if !found || budget.ProjectID != project || (origin.CommandKind != "stage_start" && origin.CommandKind != workflow.MarketingRegenerationKind) {
		return marketingRegenerationBasis{}, fmt.Errorf("preview does not use the original marketing budget: %w", kernel.ErrConflict)
	}
	projectFact, err := creates.ReadProject(ctx, wid, project, false)
	if err != nil {
		return marketingRegenerationBasis{}, err
	}
	if projectFact.Revision != origin.Run.ProjectRevision || budget.SourceRevision != strconv.FormatInt(projectFact.Revision, 10) {
		return marketingRegenerationBasis{}, ErrMarketingPreviewNotReady
	}
	run := origin.Run
	if run.UnitID != budget.BaseUnitID {
		record, found, err := findRegenerationScope(ctx, tx, wid, root, origin.CommandKind)
		if err != nil {
			return marketingRegenerationBasis{}, err
		}
		if !found || record.FundingUnitID != run.UnitID {
			return marketingRegenerationBasis{}, kernel.ErrConflict
		}
		if _, _, err := paidRegenerationFunding(ctx, payments, budget, record); err != nil {
			return marketingRegenerationBasis{}, err
		}
		if !allowReleased {
			quote, err := payments.GenerationQuoteID(ctx, wid, budget.BaseUnitID)
			if err != nil {
				return marketingRegenerationBasis{}, err
			}
			binding, err := s.billing.QuoteContextTx(ctx, payments, wid, quote)
			if err != nil {
				return marketingRegenerationBasis{}, err
			}
			run, found, err = jobs.FindRun(ctx, wid, binding.ConfirmationID)
			if err != nil {
				return marketingRegenerationBasis{}, err
			}
			if !found || run.ProjectID != project || run.VideoTaskID != task || run.RequestID != source.RequestID || run.UnitID != budget.BaseUnitID {
				return marketingRegenerationBasis{}, kernel.ErrConflict
			}
		}
	}
	if expiry != "" {
		if !preview.KeyframeRequoteAvailable {
			return marketingRegenerationBasis{}, ErrMarketingPreviewNotReady
		}
	} else if err := requireOpenRegenerationLines(ctx, payments, budget, kind); err != nil {
		return marketingRegenerationBasis{}, err
	}
	used, err := payments.CountMarketingRegenerations(ctx, wid, budget.ID, kind, target)
	if err != nil {
		return marketingRegenerationBasis{}, err
	}
	return marketingRegenerationBasis{budget: budget, origin: run, root: root, cycle: cycle, target: target, used: used, expiry: expiry, deadline: deadline}, nil
}

func releasedKeyframeRegeneration(ctx context.Context, tx *sql.Tx, creates *creationstore.Store, current creation.TaskOutcome, record billing.MarketingRegeneration) (bool, error) {
	if record.Kind != billing.RegenerateKeyframe {
		return false, nil
	}
	event, err := creates.FindCurrentScopedTaskWaitExpiry(ctx, current)
	if err != nil {
		return false, err
	}
	payments := billingstore.New(tx)
	budget, found, err := payments.ReadMarketingBudget(ctx, record.WorkspaceID, record.TaskID, false)
	if err != nil {
		return false, err
	}
	if !found || budget.ID != record.BudgetID {
		return false, kernel.ErrConflict
	}
	unit := budget.BaseUnitID
	line, err := m1StageLine(budget.Lines, "image.generate")
	if record.FundingUnitID != "" {
		unit = record.FundingUnitID
		_, line, err = paidRegenerationFunding(ctx, payments, budget, record)
	}
	if err != nil {
		return false, err
	}
	_, released, err := payments.ReadTaskWaitRelease(ctx, record.WorkspaceID, event, budget.ID, unit, line.Key)
	if err != nil || released || record.FundingUnitID == "" {
		return released, err
	}
	history, err := payments.ReadSettlementHistory(ctx, record.WorkspaceID, unit, line.Key)
	if err != nil {
		return false, err
	}
	for _, entry := range history {
		if entry.Fact.Kind != "close" || entry.Fact.Reason != "no_delivery" {
			continue
		}
		receipt, found, err := creates.FindTaskControlReceipt(ctx, record.WorkspaceID, entry.Fact.ProofID)
		if err != nil {
			return false, err
		}
		if found && receipt.ScopeID == record.RootJobID && receipt.TaskID == record.TaskID && creation.IsTaskControlClosure(receipt.Kind) {
			return true, nil
		}
	}
	return false, nil
}

func requireOpenRegenerationLines(ctx context.Context, payments *billingstore.Store, budget billing.MarketingBudget, kind string) error {
	if err := payments.RequireGenerationAuthority(ctx, budget.WorkspaceID, budget.BaseUnitID); err != nil {
		return fmt.Errorf("verify original generation reservation: %w", err)
	}
	capabilities := []string{"image.generate"}
	if kind == billing.RegenerateScriptAndStoryboard {
		capabilities = append(capabilities, "script.generate")
	}
	for _, capability := range capabilities {
		line, err := m1StageLine(budget.Lines, capability)
		if err != nil {
			return err
		}
		closed, err := payments.GenerationLineClosed(ctx, budget.WorkspaceID, budget.BaseUnitID, line.Key)
		if err != nil {
			return err
		}
		if closed {
			return ErrMarketingPreviewNotReady
		}
	}
	return nil
}

func regenerationTarget(preview MarketingStagePreview, kind, output string) (string, error) {
	if kind == billing.RegenerateScriptAndStoryboard && preview.Script != nil && preview.Script.OutputID == output {
		return "", nil
	}
	if kind == billing.RegenerateKeyframe {
		for _, frame := range preview.Keyframes {
			if frame.OutputID == output {
				return frame.ShotID, nil
			}
		}
	}
	return "", kernel.ErrConflict
}

func loadMarketingRegeneration(ctx context.Context, tx *sql.Tx, job workflow.LeasedJob, command workflow.ExecutionCommand) (billing.MarketingRegeneration, bool, error) {
	root := job.JobID
	if command.Node != nil {
		graph, err := workflowstore.New(tx).ReadDAG(ctx, job.WorkspaceID, command.GraphID)
		if err != nil {
			return billing.MarketingRegeneration{}, false, err
		}
		root = graph.RootJobID
	}
	return billingstore.New(tx).FindMarketingRegenerationScope(ctx, job.WorkspaceID, root)
}
