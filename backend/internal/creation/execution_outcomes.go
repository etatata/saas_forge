package creation

import (
	"context"
	"time"

	"dianying.local/backend/internal/kernel"
)

// TaskExecutionFacts is supplied only by the server's transactional source
// readers, never a client assertion or monitoring projection.
type TaskExecutionFacts struct {
	Phase, RootStatus, ExecutionStatus, TechnicalState string
	Cycle                                              int64
	FinalSelected, WorkStarted                         bool
}

func EvaluateTaskExecution(f TaskExecutionFacts) (string, error) {
	if (f.Phase != "preview" && f.Phase != "production") || f.Cycle < 0 {
		return "", kernel.ErrInvalid
	}
	switch f.RootStatus {
	case "queued":
		if f.WorkStarted {
			return "running", nil
		}
		return "queued", nil
	case "running":
		return "running", nil
	case "failed", "canceled":
		return "failed", nil
	case "succeeded":
	default:
		return "", kernel.ErrConflict
	}
	if f.Cycle == 0 {
		return "running", nil
	}
	switch f.ExecutionStatus {
	case "queued", "running":
		if f.ExecutionStatus == "queued" && f.WorkStarted {
			return "running", nil
		}
		return f.ExecutionStatus, nil
	case "failed", "canceled":
		return "failed", nil
	case "succeeded":
	default:
		return "", kernel.ErrConflict
	}
	if f.Phase == "preview" {
		return "awaiting_confirmation", nil
	}
	if !f.FinalSelected {
		return "running", nil
	}
	switch f.TechnicalState {
	case "succeeded":
		return "succeeded", nil
	case "failed":
		return "failed", nil
	case "", "pending":
		return "running", nil
	default:
		return "", kernel.ErrConflict
	}
}

type ExecutionScope struct {
	WorkspaceID, TaskID, ProjectID, RequestID, RunID, RootJobID string
	CommandKind, CommandID, Phase                               string
	Sequence                                                    int64
	CreatedAt                                                   time.Time
}
type TaskOutcome struct {
	WorkspaceID, TaskID, ProjectID, RequestID, Kind, Status, ScopeID string
	Cycle, Revision                                                  int64
}
type TaskOutcomeEvent struct {
	ID, PreviousStatus           string
	ControlSourceID, ControlKind string
	WaitID, ResumeExpiryEventID  string
	InputActionID                string
	TaskOutcome
	RecordedAt time.Time
}
type FinalTaskOutput struct {
	WorkspaceID, ScopeID, WorkVersionID, ResultID string
	Cycle                                         int64
}
type TaskOutcomeStore interface {
	DBNow(context.Context) (time.Time, error)
	ReadTaskOutcome(context.Context, string, string) (TaskOutcome, error)
	LockTaskOutcome(context.Context, string, string) (TaskOutcome, error)
	FindExecutionScope(context.Context, string, string) (ExecutionScope, bool, error)
	InsertExecutionScope(context.Context, ExecutionScope) (ExecutionScope, error)
	AppendTaskOutcome(context.Context, TaskOutcome, TaskOutcomeEvent) error
	FindFinalTaskOutput(context.Context, string, string, int64) (FinalTaskOutput, bool, error)
	InsertFinalTaskOutput(context.Context, FinalTaskOutput) error
}

// TaskOutcomeRecorder requires the closure fact even when no control event has
// yet been recorded. An execution result cannot opt out of that gate.
type TaskOutcomeRecorder interface {
	TaskScopeClosed(context.Context, string, string) (bool, error)
	ReadTaskOutcome(context.Context, string, string) (TaskOutcome, error)
	LockTaskOutcome(context.Context, string, string) (TaskOutcome, error)
	DBNow(context.Context) (time.Time, error)
	AppendTaskOutcome(context.Context, TaskOutcome, TaskOutcomeEvent) error
}

// RegisterTaskExecutionTx joins the already authorized confirmation/release
// transaction, whose project lock serializes scope changes. Exact historical
// command replays never move the current scope backwards.
func RegisterTaskExecutionTx(ctx context.Context, s TaskOutcomeStore, in ExecutionScope) (ExecutionScope, error) {
	return registerTaskExecutionTx(ctx, s, in, nil, nil)
}

func RegisterTaskWaitRecoveryExecutionTx(ctx context.Context, s TaskOutcomeStore, in ExecutionScope, expiry TaskWaitExpiry) (ExecutionScope, error) {
	return registerTaskExecutionTx(ctx, s, in, &expiry, nil)
}

func RegisterReleasedPreviewProductionTx(ctx context.Context, s TaskOutcomeStore, in ExecutionScope, preview TaskOutcome) (ExecutionScope, error) {
	return registerTaskExecutionTx(ctx, s, in, nil, &preview)
}

func registerTaskExecutionTx(ctx context.Context, s TaskOutcomeStore, in ExecutionScope, expiry *TaskWaitExpiry, preview *TaskOutcome) (ExecutionScope, error) {
	validCommand := in.CommandKind == "stage_start" || in.CommandKind == "storyboard_production" || (in.CommandKind == "marketing_regeneration" && in.Phase == "preview")
	if expiry != nil {
		validCommand = (in.CommandKind == taskWaitRecoveryStage && in.CommandID == expiry.EventID ||
			in.CommandKind == "marketing_regeneration" && in.Phase == "preview") && expiry.ScopeID != "" && expiry.ScopeID != in.RootJobID
	}
	if preview != nil {
		validCommand = in.CommandKind == taskWaitRecoveryStage && in.Phase == "production" &&
			preview.Status == "awaiting_confirmation" && preview.ScopeID != "" && preview.ScopeID != in.RootJobID && preview.Cycle > 0
	}
	if s == nil || !validOutcomeIDs(in.WorkspaceID, in.TaskID, in.ProjectID, in.RequestID, in.RunID, in.RootJobID, in.CommandID) ||
		(in.Phase != "preview" && in.Phase != "production") || !validCommand {
		return ExecutionScope{}, kernel.ErrInvalid
	}
	task, err := s.LockTaskOutcome(ctx, in.WorkspaceID, in.TaskID)
	if err != nil {
		return ExecutionScope{}, err
	}
	if task.ProjectID != in.ProjectID || task.RequestID != in.RequestID {
		return ExecutionScope{}, kernel.ErrConflict
	}
	old, found, err := s.FindExecutionScope(ctx, in.WorkspaceID, in.RootJobID)
	if err != nil {
		return ExecutionScope{}, err
	}
	if found {
		a, b := old, in
		a.Sequence = 0
		a.CreatedAt = time.Time{}
		b.Sequence = 0
		b.CreatedAt = time.Time{}
		if a != b {
			return ExecutionScope{}, kernel.ErrConflict
		}
		return old, nil
	}
	if task.Status == "succeeded" || (task.Status == "user_not_continued") != (expiry != nil) {
		return ExecutionScope{}, kernel.ErrConflict
	}
	if preview != nil && (task.Status != preview.Status || task.ScopeID != preview.ScopeID || task.Cycle != preview.Cycle || task.Revision != preview.Revision) {
		return ExecutionScope{}, kernel.ErrConflict
	}
	var resumed string
	if expiry != nil {
		if task.WorkspaceID != expiry.WorkspaceID || task.ProjectID != expiry.ProjectID || task.TaskID != expiry.TaskID ||
			task.ScopeID != expiry.ScopeID || task.Cycle != expiry.Cycle || task.Revision != expiry.Revision {
			return ExecutionScope{}, kernel.ErrConflict
		}
		resumed = expiry.EventID
	}
	at, err := s.DBNow(ctx)
	if err != nil {
		return ExecutionScope{}, err
	}
	in.CreatedAt = at
	out, err := s.InsertExecutionScope(ctx, in)
	if err != nil {
		return ExecutionScope{}, err
	}
	next := task
	next.ScopeID = in.RootJobID
	next.Cycle = 0
	next.Status = "queued"
	next.Revision++
	err = s.AppendTaskOutcome(ctx, task, TaskOutcomeEvent{ID: kernel.NewID(), PreviousStatus: task.Status, TaskOutcome: next, RecordedAt: at, ResumeExpiryEventID: resumed})
	return out, err
}

// RecordTaskOutcomeTx runs after current run/graph reads, with the project
// still locked. Monitoring is never an input. Successful and user-closed tasks
// cannot be reopened by delayed execution notifications.
func RecordTaskOutcomeTx(ctx context.Context, s TaskOutcomeRecorder, scope ExecutionScope, f TaskExecutionFacts) (TaskOutcome, error) {
	if s == nil {
		return TaskOutcome{}, kernel.ErrInvalid
	}
	closed, err := s.TaskScopeClosed(ctx, scope.WorkspaceID, scope.RootJobID)
	if err != nil {
		return TaskOutcome{}, err
	}
	if closed {
		return s.ReadTaskOutcome(ctx, scope.WorkspaceID, scope.TaskID)
	}
	status, err := EvaluateTaskExecution(f)
	if err != nil {
		return TaskOutcome{}, err
	}
	task, err := s.LockTaskOutcome(ctx, scope.WorkspaceID, scope.TaskID)
	if err != nil {
		return TaskOutcome{}, err
	}
	if task.ScopeID != scope.RootJobID || f.Phase != scope.Phase || f.Cycle < task.Cycle {
		return TaskOutcome{}, kernel.ErrConflict
	}
	if task.Kind == "batch_parent" && status == "succeeded" {
		status = "awaiting_confirmation"
	}
	if task.Status == "succeeded" || task.Status == "user_not_continued" {
		return task, nil
	}
	if (task.Status == "failed" || task.Status == "canceled") && f.Cycle == task.Cycle && status != task.Status {
		return task, nil
	}
	if task.Status == status && task.Cycle == f.Cycle {
		return task, nil
	}
	at, err := s.DBNow(ctx)
	if err != nil {
		return TaskOutcome{}, err
	}
	next := task
	next.Status = status
	next.Cycle = f.Cycle
	next.Revision++
	err = s.AppendTaskOutcome(ctx, task, TaskOutcomeEvent{ID: kernel.NewID(), PreviousStatus: task.Status, TaskOutcome: next, RecordedAt: at})
	return next, err
}
