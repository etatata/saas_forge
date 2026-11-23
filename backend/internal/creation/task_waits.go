package creation

import (
	"context"
	"time"

	"dianying.local/backend/internal/kernel"
)

type TaskWaitKind string

const (
	WaitForQuote      TaskWaitKind = "quote"
	WaitForInput      TaskWaitKind = "input"
	WaitForStoryboard TaskWaitKind = "storyboard"
	WaitForSample     TaskWaitKind = "sample"
	WaitForRecovery   TaskWaitKind = "recovery"
)

type TaskWaitPolicy struct {
	TimeoutVersion, ReminderVersion int64
	TimeoutHours, ReminderHours     int64
}

type TaskWait struct {
	ID                            string
	Task                          TaskOutcome
	Kind                          TaskWaitKind
	Policy                        TaskWaitPolicy
	OpenedAt, RemindAt, ExpiresAt time.Time
}

type TaskWaitExpiry struct {
	EventID, WaitID, WorkspaceID, TaskID, ProjectID, ScopeID string
	Revision, Cycle                                          int64
}

type TaskWaitRecoveryCandidate struct {
	VideoTaskID string    `json:"videoTaskId"`
	ExpiredAt   time.Time `json:"expiredAt"`
}

type TaskWaitAction string

const (
	NoTaskWaitAction TaskWaitAction = ""
	RemindTaskWait   TaskWaitAction = "remind"
	ExpireTaskWait   TaskWaitAction = "expire"
)

type TaskWaitStore interface {
	DBNow(context.Context) (time.Time, error)
	LockTaskOutcome(context.Context, string, string) (TaskOutcome, error)
	InsertTaskWait(context.Context, TaskWait) error
}

type TaskWaitExpiryStore interface {
	DBNow(context.Context) (time.Time, error)
	ReadTaskWait(context.Context, string, string) (TaskWait, error)
	LockTaskProject(context.Context, string, string) (string, error)
	LockTaskOutcome(context.Context, string, string) (TaskOutcome, error)
	SampleWaitContinued(context.Context, string, string, int64) (bool, error)
	AppendTaskOutcome(context.Context, TaskOutcome, TaskOutcomeEvent) error
}

type FirstQuoteWaitReturnStore interface {
	DBNow(context.Context) (time.Time, error)
	LockTaskOutcome(context.Context, string, string) (TaskOutcome, error)
	AppendTaskOutcome(context.Context, TaskOutcome, TaskOutcomeEvent) error
}

type TaskWaitReminderStore interface {
	DBNow(context.Context) (time.Time, error)
	ReadTaskWait(context.Context, string, string) (TaskWait, error)
	LockTaskOutcome(context.Context, string, string) (TaskOutcome, error)
	SampleWaitContinued(context.Context, string, string, int64) (bool, error)
	HasTaskWaitReminder(context.Context, string) (bool, error)
	InsertTaskWaitReminder(context.Context, string, time.Time) error
}

func RecordTaskWaitTx(ctx context.Context, s TaskWaitStore, wid, task string, kind TaskWaitKind, policy TaskWaitPolicy) error {
	if s == nil || !validOutcomeIDs(wid, task) {
		return kernel.ErrInvalid
	}
	current, err := s.LockTaskOutcome(ctx, wid, task)
	if err != nil {
		return err
	}
	opened, err := s.DBNow(ctx)
	if err != nil {
		return err
	}
	wait, err := FreezeTaskWait(current, kind, policy, opened)
	if err != nil {
		return err
	}
	return s.InsertTaskWait(ctx, wait)
}

func FreezeTaskWait(task TaskOutcome, kind TaskWaitKind, policy TaskWaitPolicy, opened time.Time) (TaskWait, error) {
	if !validOutcomeIDs(task.WorkspaceID, task.TaskID, task.ProjectID, task.RequestID) || task.Revision < 0 || task.Cycle < 0 ||
		(task.ScopeID == "" && task.Cycle != 0) || (task.ScopeID != "" && !validOutcomeIDs(task.ScopeID)) || opened.IsZero() ||
		policy.TimeoutVersion < 1 || policy.ReminderVersion < 1 || policy.TimeoutHours < 1 || policy.TimeoutHours > 1000000000 ||
		policy.ReminderHours < 0 || policy.ReminderHours >= policy.TimeoutHours {
		return TaskWait{}, kernel.ErrInvalid
	}
	if (task.Kind != "single" && task.Kind != "variant" && !(task.Kind == "batch_parent" && kind == WaitForQuote)) || !kind.appliesTo(task) {
		return TaskWait{}, kernel.ErrConflict
	}
	opened = opened.UTC().Truncate(time.Microsecond)
	return TaskWait{ID: kernel.NewID(), Task: task, Kind: kind, Policy: policy, OpenedAt: opened,
		RemindAt: addWaitHours(opened, policy.TimeoutHours-policy.ReminderHours), ExpiresAt: addWaitHours(opened, policy.TimeoutHours)}, nil
}

func (kind TaskWaitKind) appliesTo(task TaskOutcome) bool {
	switch kind {
	case WaitForQuote:
		return task.Status == "awaiting_confirmation"
	case WaitForInput:
		return task.Status == "awaiting_input"
	case WaitForStoryboard:
		return task.Status == "awaiting_confirmation" && task.ScopeID != "" && task.Cycle > 0
	case WaitForSample:
		return task.Status == "running" && task.ScopeID != "" && task.Cycle > 0
	case WaitForRecovery:
		return task.Status == "failed" && task.ScopeID != "" && task.Cycle > 0
	}
	return false
}

func addWaitHours(at time.Time, hours int64) time.Time {
	// The published hour range exceeds time.Duration; the inputs are UTC.
	return at.AddDate(0, 0, int(hours/24)).Add(time.Duration(hours%24) * time.Hour)
}

func (w TaskWait) NextAction(task TaskOutcome, now time.Time, reminded bool) TaskWaitAction {
	if w.Task != task || w.ExpiresAt.IsZero() {
		return NoTaskWaitAction
	}
	if !now.Before(w.ExpiresAt) {
		return ExpireTaskWait
	}
	if !reminded && !now.Before(w.RemindAt) {
		return RemindTaskWait
	}
	return NoTaskWaitAction
}

// ExpireTaskWaitTx commits only the current task transition and its outbox.
// A later transaction consumes the event to release eligible reservations.
func ExpireTaskWaitTx(ctx context.Context, s TaskWaitExpiryStore, wid, waitID string) error {
	if s == nil || !validOutcomeIDs(wid, waitID) {
		return kernel.ErrInvalid
	}
	wait, err := s.ReadTaskWait(ctx, wid, waitID)
	if err != nil {
		return err
	}
	project, err := s.LockTaskProject(ctx, wid, wait.Task.TaskID)
	if err != nil {
		return err
	}
	if project != wait.Task.ProjectID {
		return kernel.ErrConflict
	}
	current, err := s.LockTaskOutcome(ctx, wid, wait.Task.TaskID)
	if err != nil {
		return err
	}
	now, err := s.DBNow(ctx)
	if err != nil {
		return err
	}
	if wait.NextAction(current, now, true) != ExpireTaskWait {
		return nil
	}
	if wait.Kind == WaitForSample {
		continued, err := s.SampleWaitContinued(ctx, wid, current.ScopeID, current.Cycle)
		if err != nil || continued {
			return err
		}
	}
	next := current
	next.Status = "user_not_continued"
	next.Revision++
	return s.AppendTaskOutcome(ctx, current, TaskOutcomeEvent{ID: kernel.NewID(), PreviousStatus: current.Status, TaskOutcome: next, RecordedAt: now, WaitID: wait.ID})
}

// ReturnToFirstQuoteWaitTx runs under the project's lock. The outcome event
// records the precise expiry that allowed the caller to reopen the wait.
func ReturnToFirstQuoteWaitTx(ctx context.Context, s FirstQuoteWaitReturnStore, wid, task, expiry string, revision int64) error {
	if s == nil || !validOutcomeIDs(wid, task, expiry) || revision <= 0 {
		return kernel.ErrInvalid
	}
	current, err := s.LockTaskOutcome(ctx, wid, task)
	if err != nil {
		return err
	}
	if current.ScopeID != "" || current.Cycle != 0 || current.Revision != revision || current.Status != "user_not_continued" {
		return kernel.ErrConflict
	}
	now, err := s.DBNow(ctx)
	if err != nil {
		return err
	}
	next := current
	next.Status = "awaiting_confirmation"
	next.Revision++
	return s.AppendTaskOutcome(ctx, current, TaskOutcomeEvent{ID: kernel.NewID(), PreviousStatus: current.Status,
		TaskOutcome: next, RecordedAt: now, ResumeExpiryEventID: expiry})
}

func RecordTaskWaitReminderTx(ctx context.Context, s TaskWaitReminderStore, wid, waitID string) (bool, error) {
	if s == nil || !validOutcomeIDs(wid, waitID) {
		return false, kernel.ErrInvalid
	}
	wait, err := s.ReadTaskWait(ctx, wid, waitID)
	if err != nil {
		return false, err
	}
	current, err := s.LockTaskOutcome(ctx, wid, wait.Task.TaskID)
	if err != nil {
		return false, err
	}
	now, err := s.DBNow(ctx)
	if err != nil {
		return false, err
	}
	posted, err := s.HasTaskWaitReminder(ctx, waitID)
	if err != nil || wait.NextAction(current, now, posted) != RemindTaskWait {
		return false, err
	}
	if wait.Kind == WaitForSample {
		continued, err := s.SampleWaitContinued(ctx, wid, current.ScopeID, current.Cycle)
		if err != nil || continued {
			return false, err
		}
	}
	if err := s.InsertTaskWaitReminder(ctx, waitID, now); err != nil {
		return false, err
	}
	return true, nil
}
