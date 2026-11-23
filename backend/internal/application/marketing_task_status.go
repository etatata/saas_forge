package application

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"dianying.local/backend/internal/workspace"
)

type MarketingTaskStatus struct {
	VideoTaskID    string     `json:"videoTaskId"`
	Status         string     `json:"status"`
	Revision       string     `json:"revision"`
	UpdatedAt      time.Time  `json:"updatedAt"`
	WaitKind       *string    `json:"waitKind"`
	DeadlineAt     *time.Time `json:"deadlineAt"`
	NextCheckAt    *time.Time `json:"nextCheckAt"`
	WorkVersionID  *string    `json:"workVersionId"`
	AllowedActions []string   `json:"allowedActions"`
}

func (s *Service) ReadMarketingTaskStatus(ctx context.Context, session identity.Session, wid, project, task string) (MarketingTaskStatus, error) {
	if s == nil || s.transactions == nil || s.creation == nil {
		return MarketingTaskStatus{}, creation.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, project, task) {
		return MarketingTaskStatus{}, identity.ErrInvalid
	}
	var out MarketingTaskStatus
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		store := creationstore.New(tx, creationstore.References{})
		if _, _, err := s.creation.LoadProject(ctx, store, wid, project, false); err != nil {
			return err
		}
		status, err := store.ReadMarketingTaskStatus(ctx, wid, project, task)
		if err != nil {
			return err
		}
		out = MarketingTaskStatus{
			VideoTaskID: task, Status: status.State, Revision: strconv.FormatInt(status.Revision, 10), UpdatedAt: status.UpdatedAt,
			WaitKind: status.WaitKind, DeadlineAt: status.DeadlineAt,
			AllowedActions: []string{"open_storyboard"},
		}
		if status.ScopeID != "" {
			jobs := workflowstore.New(tx)
			switch status.State {
			case "queued", "running":
				out.NextCheckAt, err = jobs.NextTaskCheck(ctx, wid, status.ScopeID, status.Cycle)
				if err != nil {
					return err
				}
			case "succeeded":
				out.WorkVersionID, err = readMarketingTaskFinal(ctx, tx, store, jobs, wid, task, status)
				if err != nil {
					return err
				}
				if out.WorkVersionID != nil {
					out.AllowedActions = append(out.AllowedActions, "review_work")
				}
			}
		}
		if status.ScopeID == "" && (status.State == "awaiting_input" || status.State == "user_not_continued") {
			target := TaskInputTarget{WorkspaceID: wid, ProjectID: project, TaskID: task}
			canSubmit, err := canSubmitTaskInputTx(ctx, tx, store, session.UserID, target)
			if err != nil {
				return err
			}
			if canSubmit {
				out.AllowedActions = append(out.AllowedActions, "submit_input")
			}
		}
		if status.ScopeID != "" && (status.State == "user_not_continued" || status.State == "awaiting_confirmation") && s.billing != nil && s.assets != nil {
			if _, err := s.readTaskWaitRecoveryOfferTx(ctx, tx, session, wid, project, task); err == nil {
				out.AllowedActions = append(out.AllowedActions, "request_recovery_quote")
			} else if !recoveryActionUnavailable(err) {
				return err
			}
		}
		// Current task identity must still match after the cross-domain read.
		current, err := store.ReadTaskOutcome(ctx, wid, task)
		if err != nil {
			return err
		}
		if current.ScopeID != status.ScopeID || current.Cycle != status.Cycle || current.Status != status.State || current.Revision != status.Revision {
			return identity.ErrConflict
		}
		return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
	})
	if err != nil {
		return MarketingTaskStatus{}, err
	}
	return out, nil
}

func recoveryActionUnavailable(err error) bool {
	return errors.Is(err, identity.ErrConflict) || errors.Is(err, identity.ErrNotFound) || errors.Is(err, identity.ErrForbidden) ||
		errors.Is(err, workspace.ErrWorkspaceRestricted) || errors.Is(err, assets.ErrLicenseCheckRequired) ||
		errors.Is(err, creation.ErrUnavailable) || errors.Is(err, creation.ErrRequestRegionRequired) ||
		errors.Is(err, billing.ErrAdditionalQuoteRequired) || errors.Is(err, filevault.ErrUnavailable)
}

func readMarketingTaskFinal(ctx context.Context, tx *sql.Tx, tasks *creationstore.Store, jobs *workflowstore.Store, wid, task string, status creationstore.MarketingTaskStatus) (*string, error) {
	final, found, err := tasks.FindFinalTaskOutput(ctx, wid, status.ScopeID, status.Cycle)
	if err != nil || !found {
		return nil, err
	}
	facts, err := jobs.ReadExecutionOutcome(ctx, wid, status.ScopeID)
	if err != nil {
		return nil, err
	}
	if facts.TaskCycle() != status.Cycle || facts.Evaluation.Status != "succeeded" {
		return nil, nil
	}
	scope := creation.ExecutionScope{WorkspaceID: wid, TaskID: task, RunID: facts.Run.ID}
	technical, err := taskFinalTechnicalState(ctx, tx, scope, facts, final)
	if err != nil || technical != "succeeded" {
		return nil, err
	}
	return &final.WorkVersionID, nil
}
