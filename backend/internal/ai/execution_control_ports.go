package ai

import (
	"context"
	"time"

	"saasforge.local/backend/internal/kernel"
)

type ExecutionControlOperation struct {
	ID, WorkspaceID, AttemptID, Kind string
	Micros                           int64
}
type ExecutionControlEvent struct {
	ID, WorkspaceID, AttemptID, Kind, Operation string
	Micros, Ordinal                             int64
	At, NextCheckAt                             time.Time
}

// All ports share the caller's authorized transaction. Lock order is the
// current attempt, original budget, then account. No port commits or calls HTTP.
type ExecutionControlStore interface {
	SubmissionStore
	ExecutionBudgetStore
	ControlNow(context.Context) (time.Time, error)
	LockExecutionControlPolicy(context.Context, ExecutionBudgetPolicy, ExecutionControlPolicy) (ExecutionControlPolicy, error)
	LoadExecutionTicket(context.Context, string, string) (ExecutionTicket, bool, error)
	InsertExecutionTicket(context.Context, ExecutionTicket) error
	ExecutionItemSubmissions(context.Context, Attempt, string) (int64, bool, error)
	ReadExecutionControlQueue(context.Context, ExecutionBudgetPolicy, ExecutionControlPolicy, time.Time) (ExecutionQueueState, error)
	FindExecutionControlEvent(context.Context, string) (ExecutionControlEvent, bool, error)
	AppendExecutionControlEvent(context.Context, ExecutionControlEvent) error
}

func lockExecutionControl(ctx context.Context, s ExecutionControlStore, p ExecutionControlPolicy, b ExecutionBudgetPolicy, wid, id string) (Attempt, []SubmissionObservation, time.Time, error) {
	if s == nil || !validExecutionControlPolicy(p) || !validExecutionBudgetPolicy(b) || p.WorkspaceSlots > b.AccountSlots || !attemptUUID.MatchString(wid) || !attemptUUID.MatchString(id) {
		return Attempt{}, nil, time.Time{}, kernel.ErrInvalid
	}
	a, h, e := s.LockSubmission(ctx, wid, id)
	if e != nil {
		return a, nil, time.Time{}, e
	}
	if a.WorkspaceID != wid || a.ID != id || a.Selection.Provider != b.Provider || a.Selection.AccountRef != b.AccountRef || a.Selection.Region != b.Region {
		return a, nil, time.Time{}, kernel.ErrConflict
	}
	saved, _, e := s.LockExecutionBudget(ctx, b)
	if e != nil {
		return a, nil, time.Time{}, e
	}
	if saved != b {
		return a, nil, time.Time{}, kernel.ErrConflict
	}
	policy, e := s.LockExecutionControlPolicy(ctx, b, p)
	if e != nil {
		return a, nil, time.Time{}, e
	}
	if policy != p {
		return a, nil, time.Time{}, kernel.ErrConflict
	}
	now, e := s.ControlNow(ctx)
	if e != nil || now.IsZero() {
		if e == nil {
			e = kernel.ErrConflict
		}
		return a, nil, time.Time{}, e
	}
	return a, h, now.UTC().Truncate(time.Microsecond), nil
}

func QueueExecutionTx(ctx context.Context, s ExecutionControlStore, p ExecutionControlPolicy, b ExecutionBudgetPolicy, in ExecutionControlInput) (ExecutionTicket, error) {
	if !controlItemKey(in.ItemKey) {
		return ExecutionTicket{}, kernel.ErrInvalid
	}
	a, h, now, e := lockExecutionControl(ctx, s, p, b, in.WorkspaceID, in.AttemptID)
	if e != nil {
		return ExecutionTicket{}, e
	}
	if in.QuerySupported && a.Selection.CapabilityCode != "video.image_to_video" {
		return ExecutionTicket{}, kernel.ErrInvalid
	}
	old, found, e := s.LoadExecutionTicket(ctx, in.WorkspaceID, in.AttemptID)
	if e != nil {
		return ExecutionTicket{}, e
	}
	if found {
		if old.ExecutionControlInput != in || old.Reference != b.Reference {
			return ExecutionTicket{}, kernel.ErrConflict
		}
		return old, nil
	}
	if len(h) > 0 || a.Number > p.MaxAttempts {
		return ExecutionTicket{}, kernel.ErrConflict
	}
	if _, known, e := s.FindExternal(ctx, in.WorkspaceID, in.AttemptID); e != nil {
		return ExecutionTicket{}, e
	} else if known {
		return ExecutionTicket{}, kernel.ErrConflict
	}
	if _, held, e := s.FindExecutionReservation(ctx, in.WorkspaceID, in.AttemptID); e != nil {
		return ExecutionTicket{}, e
	} else if held {
		return ExecutionTicket{}, kernel.ErrConflict
	}
	t := ExecutionTicket{ExecutionControlInput: in, Reference: b.Reference, EnqueuedAt: now}
	if e = s.InsertExecutionTicket(ctx, t); e != nil {
		return ExecutionTicket{}, e
	}
	return t, nil
}

// Step grants a POST or query only once for its operation ID and only after
// the caller commits. "advance" evaluates/schedules work without granting HTTP.
// A close is a local disposition; native observations and money holds survive.
func StepExecutionTx(ctx context.Context, s ExecutionControlStore, p ExecutionControlPolicy, b ExecutionBudgetPolicy, op ExecutionControlOperation) (ExecutionControlDecision, error) {
	return stepExecutionTx(ctx, s, p, b, op, nil, func(r ExecutionReservation) error {
		return ReserveExecutionTx(ctx, s, b, r)
	}, nil)
}

// Funding hooks are private: both paths retain the same admission, deadlines,
// fairness and unique submission permit inside the caller's transaction.
func stepExecutionTx(ctx context.Context, s ExecutionControlStore, p ExecutionControlPolicy, b ExecutionBudgetPolicy, op ExecutionControlOperation, check func(Attempt, ExecutionTicket) error, reserve func(ExecutionReservation) error, planner func(ExecutionControlPolicy, ExecutionControlView, ExecutionQueueState, time.Time) (ExecutionControlDecision, error)) (ExecutionControlDecision, error) {
	var empty ExecutionControlDecision
	if !attemptUUID.MatchString(op.ID) || (op.Kind != "advance" && op.Kind != "submit" && op.Kind != "query" && op.Kind != "cancel") || (op.Kind == "submit" && (op.Micros < 1 || op.Micros > b.LimitMicros)) || (op.Kind != "submit" && op.Micros != 0) {
		return empty, kernel.ErrInvalid
	}
	a, h, now, e := lockExecutionControl(ctx, s, p, b, op.WorkspaceID, op.AttemptID)
	if e != nil {
		return empty, e
	}
	t, found, e := s.LoadExecutionTicket(ctx, op.WorkspaceID, op.AttemptID)
	if e != nil {
		return empty, e
	}
	if !found || t.Reference != b.Reference {
		return empty, kernel.ErrConflict
	}
	if check != nil {
		if e = check(a, t); e != nil {
			return empty, e
		}
	}
	n, closed, e := s.ExecutionItemSubmissions(ctx, a, t.ItemKey)
	if e != nil {
		return empty, e
	}
	v := ExecutionControlView{Ticket: t, SentAttempts: n, ItemClosed: closed}
	if len(h) > 0 {
		v.NativeState = h[len(h)-1].State
		v.NativeObservedAt = h[len(h)-1].ObservedAt
	}
	if external, known, e := s.FindExternal(ctx, op.WorkspaceID, op.AttemptID); e != nil {
		return empty, e
	} else if known {
		v.ExternalID = external.ExternalID
	}
	q, e := s.ReadExecutionControlQueue(ctx, b, p, now)
	if e != nil {
		return empty, e
	}
	plan := PlanExecutionControl
	if planner != nil {
		plan = planner
	}
	d, e := plan(p, v, q, now)
	if e != nil {
		return empty, e
	}
	old, seen, e := s.FindExecutionControlEvent(ctx, op.ID)
	if e != nil {
		return empty, e
	}
	if seen {
		if old.WorkspaceID != op.WorkspaceID || old.AttemptID != op.AttemptID || old.Operation != op.Kind || old.Micros != op.Micros {
			return empty, kernel.ErrConflict
		}
		d.Action = "duplicate"
		d.ExternalID = ""
		return d, nil
	}
	appendEvent := func(id, kind, operation string, micros int64, next time.Time) error {
		return s.AppendExecutionControlEvent(ctx, ExecutionControlEvent{ID: id, WorkspaceID: op.WorkspaceID, AttemptID: op.AttemptID, Kind: kind, Operation: operation, Micros: micros, At: now, NextCheckAt: next})
	}
	if d.Action == "closed" {
		return d, nil
	}
	if d.BusinessTimedOut && !t.BusinessTimedOut && !t.AdmittedAt.IsZero() {
		if e = appendEvent(kernel.NewID(), "business_timeout", "advance", 0, time.Time{}); e != nil {
			return empty, e
		}
	}
	if d.Action == "completed" {
		return d, nil
	}
	if validControlClosure(d.Action) {
		if e = appendEvent(op.ID, d.Action, op.Kind, op.Micros, time.Time{}); e != nil {
			return empty, e
		}
		return d, nil
	}
	if op.Kind == "cancel" {
		if !t.CancelRequested {
			if e = appendEvent(op.ID, "cancel_requested", op.Kind, 0, time.Time{}); e != nil {
				return empty, e
			}
		}
		v.Ticket.CancelRequested = true
		d, e = plan(p, v, q, now)
		if e != nil {
			return empty, e
		}
		if d.Action == "canceled" {
			if e = appendEvent(kernel.NewID(), "canceled", op.Kind, 0, time.Time{}); e != nil {
				return empty, e
			}
			return d, nil
		}
		d.Action = "cancel_requested"
		d.ExternalID = ""
		return d, nil
	}
	if d.Action == "submit" {
		if op.Kind != "submit" {
			d.Action = "ready"
			return d, nil
		}
		if e = appendEvent(op.ID, "admitted", op.Kind, op.Micros, time.Time{}); e != nil {
			return empty, e
		}
		if e = reserve(ExecutionReservation{WorkspaceID: op.WorkspaceID, AttemptID: op.AttemptID, Reference: b.Reference, Micros: op.Micros}); e != nil {
			return empty, e
		}
		permit, e := BeginSubmissionTx(ctx, s, op.WorkspaceID, op.AttemptID, now)
		if e != nil {
			return empty, e
		}
		if !permit {
			return empty, ErrSubmissionUnknown
		}
		return d, nil
	}
	if d.Action == "query" {
		if op.Kind != "query" {
			d.Action = "ready_query"
			d.ExternalID = ""
			return d, nil
		}
		if e = appendEvent(op.ID, "query", op.Kind, 0, d.NextCheckAt); e != nil {
			return empty, e
		}
		return d, nil
	}
	if d.Action == "wait" && t.AdmittedAt.IsZero() && !t.NextCheckAt.After(now) {
		if e = appendEvent(op.ID, "queue_wait", op.Kind, op.Micros, d.NextCheckAt); e != nil {
			return empty, e
		}
	}
	return d, nil
}
