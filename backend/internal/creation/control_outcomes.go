package creation

import (
	"context"
	"time"

	"dianying.local/backend/internal/kernel"
)

// This is a verified local control disposition, never a supplier/job result.
type TaskControlFact struct {
	WorkspaceID, TaskID, ScopeID, SourceID, Kind string
	Cycle, SourceCycle                           int64
	OccurredAt                                   time.Time
}
type TaskControlPlan struct{ Status, Outcome string }
type TaskControlReceipt struct {
	TaskControlFact
	Outcome, OutcomeEventID string
	RecordedAt              time.Time
}
type TaskControlStore interface {
	TaskOutcomeStore
	FindTaskControlReceipt(context.Context, string, string) (TaskControlReceipt, bool, error)
	InsertTaskControlReceipt(context.Context, TaskControlReceipt) error
	TaskScopeClosed(context.Context, string, string) (bool, error)
}

func IsTaskControlClosure(kind string) bool {
	return kind == "risk_closed" || kind == "queue_expired" || kind == "attempt_limit" || kind == "scope_closed" || kind == "canceled"
}
func PlanTaskControl(current TaskOutcome, scope ExecutionScope, f TaskControlFact, closed bool) (TaskControlPlan, error) {
	p := TaskControlPlan{Status: current.Status, Outcome: "applied"}
	if !validOutcomeIDs(f.WorkspaceID, f.TaskID, f.ScopeID, f.SourceID) || f.Cycle < 0 || f.SourceCycle < 0 || f.SourceCycle > f.Cycle || f.OccurredAt.IsZero() || (!IsTaskControlClosure(f.Kind) && f.Kind != "business_timeout" && f.Kind != "cancel_requested") {
		return p, kernel.ErrInvalid
	}
	if current.WorkspaceID != f.WorkspaceID || current.TaskID != f.TaskID || scope.WorkspaceID != f.WorkspaceID || scope.TaskID != f.TaskID || scope.RootJobID != f.ScopeID {
		return p, kernel.ErrConflict
	}
	if current.ScopeID != f.ScopeID {
		p.Outcome = "stale"
		return p, nil
	}
	if current.Status == "succeeded" || current.Status == "user_not_continued" || closed {
		p.Outcome = "ignored"
		return p, nil
	}
	if IsTaskControlClosure(f.Kind) {
		p.Status = "failed"
		if f.Kind == "canceled" {
			p.Status = "canceled"
		}
		return p, nil
	}
	if (f.SourceCycle != f.Cycle && !(f.SourceCycle == 0 && f.Cycle == 1)) || current.Status == "failed" || current.Status == "canceled" || current.Status == "awaiting_confirmation" {
		p.Outcome = "ignored"
		return p, nil
	}
	if p.Status == "queued" {
		p.Status = "running"
	}
	return p, nil
}
func RecordTaskControlTx(ctx context.Context, s TaskControlStore, scope ExecutionScope, f TaskControlFact) (TaskControlReceipt, error) {
	var empty TaskControlReceipt
	if s == nil {
		return empty, kernel.ErrInvalid
	}
	f.OccurredAt = f.OccurredAt.UTC().Truncate(time.Microsecond)
	if old, found, e := s.FindTaskControlReceipt(ctx, f.WorkspaceID, f.SourceID); e != nil {
		return empty, e
	} else if found {
		a, b := old.TaskControlFact, f
		a.Cycle = b.Cycle
		if a != b {
			return empty, kernel.ErrConflict
		}
		return old, nil
	}
	current, e := s.LockTaskOutcome(ctx, f.WorkspaceID, f.TaskID)
	if e != nil {
		return empty, e
	}
	closed, e := s.TaskScopeClosed(ctx, f.WorkspaceID, f.ScopeID)
	if e != nil {
		return empty, e
	}
	p, e := PlanTaskControl(current, scope, f, closed)
	if e != nil {
		return empty, e
	}
	now, e := s.DBNow(ctx)
	if e != nil {
		return empty, e
	}
	out := TaskControlReceipt{TaskControlFact: f, Outcome: p.Outcome, RecordedAt: now}
	if p.Outcome == "applied" {
		next := current
		next.Status = p.Status
		next.Cycle = f.Cycle
		next.Revision++
		out.OutcomeEventID = kernel.NewID()
		event := TaskOutcomeEvent{ID: out.OutcomeEventID, PreviousStatus: current.Status, TaskOutcome: next, RecordedAt: now, ControlSourceID: f.SourceID, ControlKind: f.Kind}
		if e = s.AppendTaskOutcome(ctx, current, event); e != nil {
			return empty, e
		}
	}
	return out, s.InsertTaskControlReceipt(ctx, out)
}
