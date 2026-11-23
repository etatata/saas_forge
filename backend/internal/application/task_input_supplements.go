package application

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/ops"
	opsperms "dianying.local/backend/internal/ops/permissions"
	opsstore "dianying.local/backend/internal/ops/store"
)

type TaskInputTarget = ops.TaskInputTarget
type TaskInputCommand = ops.TaskInputCommand
type TaskInputAction = ops.TaskInputAction
type TaskInputSupplement = ops.TaskInputSupplement

type TaskInputTransactions interface {
	WorkspaceTransactions
	RevalidateAdminTx(context.Context, *sql.Tx, identity.Session, string) error
	WithAdminTx(context.Context, identity.Session, string, func(*sql.Tx, string) error) error
}

type TaskInputSupplements struct{ transactions TaskInputTransactions }

func NewTaskInputSupplements(tx TaskInputTransactions) *TaskInputSupplements {
	return &TaskInputSupplements{transactions: tx}
}

var taskInputID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func validTaskInputTarget(target TaskInputTarget) bool {
	return taskInputID.MatchString(target.WorkspaceID) && taskInputID.MatchString(target.ProjectID) && taskInputID.MatchString(target.TaskID)
}

func (s *TaskInputSupplements) Request(ctx context.Context, session identity.Session, target TaskInputTarget, in TaskInputCommand) (TaskInputAction, error) {
	return s.change(ctx, session, target, in, "request")
}

func (s *TaskInputSupplements) Submit(ctx context.Context, session identity.Session, target TaskInputTarget, in TaskInputCommand) (TaskInputAction, error) {
	return s.change(ctx, session, target, in, "submission")
}

func (s *TaskInputSupplements) Review(ctx context.Context, session identity.Session, target TaskInputTarget, in TaskInputCommand) (TaskInputAction, error) {
	return s.change(ctx, session, target, in, "review")
}

func (s *TaskInputSupplements) change(ctx context.Context, session identity.Session, target TaskInputTarget, in TaskInputCommand, kind string) (TaskInputAction, error) {
	in.Text = strings.TrimSpace(in.Text)
	if !validTaskInputTarget(target) || !taskInputID.MatchString(in.ActionID) || in.Revision < 0 ||
		!utf8.ValidString(in.Text) || utf8.RuneCountInString(in.Text) > 4000 || strings.ContainsRune(in.Text, 0) ||
		!validTaskInputCommand(in, kind) {
		return TaskInputAction{}, kernel.ErrInvalid
	}
	var out TaskInputAction
	change := func(tx *sql.Tx, actor string) error {
		creates := creationstore.New(tx, creationstore.References{})
		if _, err := creates.LockProject(ctx, target.WorkspaceID, target.ProjectID); err != nil {
			return err
		}
		task, recipient, err := loadTaskInputTarget(ctx, creates, target, true)
		if err != nil {
			return err
		}
		if kind == "submission" {
			if actor != recipient {
				return kernel.ErrNotFound
			}
			if err := s.transactions.RevalidateWorkspaceTx(ctx, tx, session, target.WorkspaceID); err != nil {
				return err
			}
		} else if err := s.transactions.RevalidateAdminTx(ctx, tx, session, opsperms.TaskInputManage); err != nil {
			return err
		}
		actions := opsstore.New(tx)
		a := ops.TaskInputAction{TaskInputTarget: target, TaskInputCommand: in, Kind: kind, ActorID: actor, RecipientID: recipient}
		replay, err := actions.FindTaskInputReplay(ctx, a)
		if err != nil {
			return err
		}
		if replay != nil {
			if replay.TaskInputTarget != target || replay.TaskInputCommand != in {
				return kernel.ErrConflict
			}
			out = *replay
			out.ExpiresAt, err = creates.InputActionWaitDeadline(ctx, out.WorkspaceID, out.TaskID, out.ID)
			return err
		}
		if task.Revision != in.Revision {
			return kernel.ErrConflict
		}
		view, err := readTaskInputSupplement(ctx, creates, actions, task, target)
		if err != nil {
			return err
		}
		next, err := authorizeTaskInputAction(view, in, kind)
		if err != nil {
			return err
		}
		a.RecordedAt, err = creates.DBNow(ctx)
		if err != nil {
			return err
		}
		returning := kind == "submission" && task.Status == "user_not_continued" && next == creation.WaitForInput
		untrackedRequest := kind == "request" && view.ExpiresAt == nil
		checkDeadline := !returning && !untrackedRequest
		if checkDeadline && (view.ExpiresAt == nil || !a.RecordedAt.Before(*view.ExpiresAt)) {
			return kernel.ErrConflict
		}
		a.ID = kernel.NewID()
		if err := actions.InsertTaskInputAction(ctx, a); err != nil {
			return err
		}
		if next != "" {
			if err := creation.ChangeFirstQuoteInputWait(ctx, creates, task, a.ID, next); err != nil {
				return err
			}
			if err := recordTaskWaitTx(ctx, tx, creates, target.WorkspaceID, target.TaskID, next); err != nil {
				return err
			}
			a.ExpiresAt, err = creates.InputActionWaitDeadline(ctx, a.WorkspaceID, a.TaskID, a.ID)
			if err != nil {
				return err
			}
		}
		out = a
		if checkDeadline {
			return requireTaskWaitUnexpired(ctx, creates, *view.ExpiresAt)
		}
		return nil
	}
	var err error
	if kind == "submission" {
		err = s.transactions.WithWorkspaceTx(ctx, session, target.WorkspaceID, func(tx *sql.Tx) error {
			return change(tx, session.UserID)
		})
	} else {
		err = s.transactions.WithAdminTx(ctx, session, opsperms.TaskInputManage, change)
	}
	if err != nil {
		return TaskInputAction{}, err
	}
	return out, nil
}

func validTaskInputCommand(in TaskInputCommand, kind string) bool {
	switch kind {
	case "request":
		return in.Text != "" && in.RequestID == "" && in.SubmissionID == "" && in.Decision == ""
	case "submission":
		return in.Text != "" && taskInputID.MatchString(in.RequestID) && in.Decision == "" &&
			(in.SubmissionID == "" || taskInputID.MatchString(in.SubmissionID))
	case "review":
		return taskInputID.MatchString(in.RequestID) && taskInputID.MatchString(in.SubmissionID) &&
			((in.Decision == "approved" && in.Text == "") || (in.Decision == "returned" && in.Text != ""))
	}
	return false
}

func authorizeTaskInputAction(view TaskInputSupplement, in TaskInputCommand, kind string) (creation.TaskWaitKind, error) {
	if kind == "request" {
		if view.CanRequest {
			return creation.WaitForInput, nil
		}
		return "", kernel.ErrConflict
	}
	if view.Request == nil || view.Request.ID != in.RequestID {
		return "", kernel.ErrConflict
	}
	var latest string
	if view.Submission != nil {
		latest = view.Submission.ID
	}
	if latest != in.SubmissionID {
		return "", kernel.ErrConflict
	}
	switch {
	case kind == "submission" && view.CanSubmit:
		if view.Status == "user_not_continued" {
			return creation.WaitForInput, nil
		}
		return "", nil
	case kind == "review" && view.CanReview:
		if in.Decision == "approved" {
			return creation.WaitForQuote, nil
		}
		return "", nil
	default:
		return "", kernel.ErrConflict
	}
}

func loadTaskInputTarget(ctx context.Context, s *creationstore.Store, target TaskInputTarget, lock bool) (creation.TaskOutcome, string, error) {
	read := s.ReadTaskOutcome
	if lock {
		read = s.LockTaskOutcome
	}
	task, err := read(ctx, target.WorkspaceID, target.TaskID)
	if err != nil {
		return task, "", err
	}
	if task.ProjectID != target.ProjectID || task.Kind != "single" {
		return task, "", kernel.ErrNotFound
	}
	source, found, err := s.ReadExecutionRequestOrigin(ctx, creation.RequestExecutionIdentity{
		WorkspaceID: task.WorkspaceID, ProjectID: task.ProjectID, TaskID: task.TaskID, RequestID: task.RequestID, WorkflowType: "marketing_video",
	})
	if err == nil && !found {
		err = kernel.ErrNotFound
	}
	return task, source.ActorID, err
}

func readTaskInputSupplement(ctx context.Context, creates *creationstore.Store, actions *opsstore.Store, task creation.TaskOutcome, target TaskInputTarget) (TaskInputSupplement, error) {
	out := TaskInputSupplement{TaskInputTarget: target, Status: task.Status, Revision: task.Revision}
	var err error
	out.Request, err = actions.LatestTaskInputAction(ctx, target, "request", "", "")
	if err != nil {
		return out, err
	}
	if out.Request != nil {
		out.Submission, err = actions.LatestTaskInputAction(ctx, target, "submission", out.Request.ID, "")
		if err != nil {
			return out, err
		}
		if out.Submission != nil {
			out.Review, err = actions.LatestTaskInputAction(ctx, target, "review", out.Request.ID, out.Submission.ID)
			if err != nil {
				return out, err
			}
		}
	}
	if task.ScopeID != "" || task.Cycle != 0 {
		return out, nil
	}
	var kind creation.TaskWaitKind
	switch task.Status {
	case "awaiting_confirmation":
		kind = creation.WaitForQuote
	case "awaiting_input":
		kind = creation.WaitForInput
	case "user_not_continued":
		if out.Request == nil {
			return out, nil
		}
		out.CanSubmit, err = creates.IsFirstQuoteInputWaitExpiry(ctx, task)
		if err != nil || out.CanSubmit || out.Review == nil || out.Review.Decision != "approved" {
			return out, err
		}
		_, err = creates.FindFirstQuoteWaitExpiry(ctx, task)
		out.CanGetQuote = err == nil
		if errors.Is(err, kernel.ErrConflict) {
			err = nil
		}
		return out, err
	default:
		return out, nil
	}
	deadline, err := creates.CurrentTaskWaitDeadline(ctx, task.WorkspaceID, task.TaskID, kind)
	if err != nil {
		return out, err
	}
	if deadline.IsZero() {
		out.CanRequest = kind == creation.WaitForQuote && task.Revision == 0
		return out, nil
	}
	out.ExpiresAt = &deadline
	now, err := creates.DBNow(ctx)
	if err != nil || !now.Before(deadline) {
		return out, err
	}
	out.CanRequest = kind == creation.WaitForQuote
	out.CanGetQuote = out.CanRequest && out.Review != nil && out.Review.Decision == "approved"
	inputCurrent := kind == creation.WaitForInput && out.Request != nil
	out.CanSubmit = inputCurrent
	out.CanReview = inputCurrent && out.Submission != nil && out.Review == nil
	return out, nil
}

func canSubmitTaskInputTx(ctx context.Context, tx *sql.Tx, creates *creationstore.Store, actor string, target TaskInputTarget) (bool, error) {
	task, recipient, err := loadTaskInputTarget(ctx, creates, target, false)
	if errors.Is(err, kernel.ErrNotFound) {
		return false, nil
	}
	if err != nil || recipient != actor {
		return false, err
	}
	view, err := readTaskInputSupplement(ctx, creates, opsstore.New(tx), task, target)
	return view.CanSubmit, err
}

func (s *TaskInputSupplements) AdminView(ctx context.Context, session identity.Session, target TaskInputTarget) (TaskInputSupplement, error) {
	if !validTaskInputTarget(target) {
		return TaskInputSupplement{}, kernel.ErrInvalid
	}
	var out TaskInputSupplement
	err := s.transactions.WithAdminTx(ctx, session, opsperms.TaskInputManage, func(tx *sql.Tx, _ string) error {
		creates := creationstore.New(tx, creationstore.References{})
		task, _, err := loadTaskInputTarget(ctx, creates, target, false)
		if err != nil {
			return err
		}
		out, err = readTaskInputSupplement(ctx, creates, opsstore.New(tx), task, target)
		out.CanSubmit, out.CanGetQuote = false, false
		return err
	})
	return out, err
}

func (s *TaskInputSupplements) MerchantList(ctx context.Context, session identity.Session, wid, project string) ([]TaskInputSupplement, error) {
	if !taskInputID.MatchString(wid) || !taskInputID.MatchString(project) {
		return nil, kernel.ErrInvalid
	}
	out := []TaskInputSupplement{}
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		creates, actions := creationstore.New(tx, creationstore.References{}), opsstore.New(tx)
		if _, err := creates.ReadProject(ctx, wid, project, false); err != nil {
			return err
		}
		ids, err := actions.ListTaskInputTasks(ctx, wid, project, session.UserID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			target := TaskInputTarget{WorkspaceID: wid, ProjectID: project, TaskID: id}
			task, recipient, err := loadTaskInputTarget(ctx, creates, target, false)
			if err != nil {
				return err
			}
			if recipient != session.UserID {
				continue
			}
			view, err := readTaskInputSupplement(ctx, creates, actions, task, target)
			if err != nil {
				return err
			}
			view.CanRequest, view.CanReview = false, false
			out = append(out, view)
		}
		return nil
	})
	return out, err
}
