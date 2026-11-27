package ai

import (
	"time"

	"saasforge.local/backend/internal/kernel"
)

const ExecutionControlV1 = "execution-control-v1"

// These are explicit limits for one selected account, not measured capacity or
// permission to retry a generation. Money/call authority remains in the budget.
type ExecutionControlPolicy struct {
	Version                                                       string
	QueueLimit, WorkspaceSlots                                    int
	MaxAttempts, MaxChecks                                        int64
	QueueWait, ExternalWait, RiskWait, BackoffInitial, BackoffMax time.Duration
}
type ExecutionControlInput struct {
	WorkspaceID, AttemptID, ItemKey string
	QuerySupported                  bool
}
type ExecutionTicket struct {
	ExecutionControlInput
	Reference                           string
	EnqueuedAt, AdmittedAt, NextCheckAt time.Time
	QueueChecks, QueryChecks            int64
	CancelRequested, BusinessTimedOut   bool
	CloseReason                         string
}
type ExecutionControlView struct {
	Ticket                  ExecutionTicket
	NativeState, ExternalID string
	NativeObservedAt        time.Time
	SentAttempts            int64
	ItemClosed              bool
}
type ExecutionCandidate struct {
	WorkspaceID, AttemptID             string
	EnqueuedAt, NextCheckAt, ExpiresAt time.Time
	LastTurn                           int64
}
type ExecutionQueueState struct {
	AccountSlots, Active int
	Unknown              bool
	WorkspaceActive      map[string]int
	Candidates           []ExecutionCandidate
}
type ExecutionControlDecision struct {
	Action, ExternalID                                    string
	NextCheckAt                                           time.Time
	HoldSlot, BusinessTimedOut, AllowPublish, AllowCharge bool
}

func PlanExecutionControl(p ExecutionControlPolicy, v ExecutionControlView, q ExecutionQueueState, now time.Time) (ExecutionControlDecision, error) {
	t := v.Ticket
	d := ExecutionControlDecision{BusinessTimedOut: t.BusinessTimedOut}
	if !validExecutionControlPolicy(p) || !attemptUUID.MatchString(t.WorkspaceID) || !attemptUUID.MatchString(t.AttemptID) || !attemptAccount.MatchString(t.Reference) || !controlItemKey(t.ItemKey) || now.IsZero() || t.EnqueuedAt.IsZero() || t.EnqueuedAt.After(now) || t.QueueChecks < 0 || t.QueryChecks < 0 || v.SentAttempts < 0 || (v.ExternalID != "" && !externalToken.MatchString(v.ExternalID)) {
		return d, kernel.ErrInvalid
	}
	if t.CloseReason != "" {
		if !validControlClosure(t.CloseReason) {
			return d, kernel.ErrConflict
		}
		d.Action = "closed"
		return d, nil
	}
	if !t.AdmittedAt.IsZero() {
		if t.AdmittedAt.Before(t.EnqueuedAt) || t.AdmittedAt.After(now) {
			return d, kernel.ErrConflict
		}
		switch v.NativeState {
		case "succeeded", "failed", "rejected":
			d.BusinessTimedOut = d.BusinessTimedOut || (!v.NativeObservedAt.IsZero() && !v.NativeObservedAt.Before(t.AdmittedAt.Add(p.ExternalWait)))
			if !now.Before(t.AdmittedAt.Add(p.RiskWait)) && (v.NativeObservedAt.IsZero() || !v.NativeObservedAt.Before(t.AdmittedAt.Add(p.RiskWait))) {
				d.Action = "risk_closed"
				return d, nil
			}
			d.Action = "completed"
			// These flags are necessary gates, not delivery/charge authorization.
			d.AllowPublish, d.AllowCharge = v.NativeState == "succeeded" && !v.ItemClosed, v.NativeState == "succeeded" && !v.ItemClosed
			return d, nil
		case "submitting", "unknown", "accepted":
			d.BusinessTimedOut = d.BusinessTimedOut || !now.Before(t.AdmittedAt.Add(p.ExternalWait))
		default:
			return d, kernel.ErrConflict
		}
		riskEnd := t.AdmittedAt.Add(p.RiskWait)
		if !now.Before(riskEnd) {
			d.Action = "risk_closed"
			return d, nil
		}
		d.HoldSlot = true
		d.NextCheckAt = riskEnd
		if !d.BusinessTimedOut {
			d.NextCheckAt = earlier(d.NextCheckAt, t.AdmittedAt.Add(p.ExternalWait))
		}
		if !t.QuerySupported || v.ExternalID == "" || t.QueryChecks >= p.MaxChecks {
			d.Action = "reconcile"
			return d, nil
		}
		d.ExternalID = v.ExternalID
		if t.NextCheckAt.After(now) {
			d.Action = "wait"
			d.NextCheckAt = earlier(d.NextCheckAt, t.NextCheckAt)
			return d, nil
		}
		d.Action = "query"
		d.NextCheckAt = earlier(d.NextCheckAt, now.Add(controlBackoff(p, t.QueryChecks)))
		return d, nil
	}
	if v.NativeState != "" || v.ExternalID != "" {
		return d, kernel.ErrConflict
	}
	if t.CancelRequested {
		d.Action = "canceled"
		return d, nil
	}
	if v.ItemClosed {
		d.Action = "scope_closed"
		return d, nil
	}
	if !now.Before(t.EnqueuedAt.Add(p.QueueWait)) || t.QueueChecks >= p.MaxChecks {
		d.Action = "queue_expired"
		return d, nil
	}
	if v.SentAttempts >= p.MaxAttempts {
		d.Action = "attempt_limit"
		return d, nil
	}
	d.Action = "wait"
	d.NextCheckAt = earlier(t.EnqueuedAt.Add(p.QueueWait), now.Add(controlBackoff(p, t.QueueChecks)))
	if t.NextCheckAt.After(now) {
		d.NextCheckAt = earlier(d.NextCheckAt, t.NextCheckAt)
		return d, nil
	}
	if q.AccountSlots < 1 || q.AccountSlots > 100 || p.WorkspaceSlots > q.AccountSlots || q.Active < 0 || len(q.Candidates) > p.QueueLimit {
		return d, kernel.ErrInvalid
	}
	if q.Unknown || q.Active >= q.AccountSlots || q.WorkspaceActive[t.WorkspaceID] >= p.WorkspaceSlots {
		return d, nil
	}
	var selected *ExecutionCandidate
	seen := map[string]bool{}
	for i := range q.Candidates {
		c := &q.Candidates[i]
		if !attemptUUID.MatchString(c.WorkspaceID) || !attemptUUID.MatchString(c.AttemptID) || c.EnqueuedAt.IsZero() || c.ExpiresAt.IsZero() || !c.ExpiresAt.After(c.EnqueuedAt) || c.EnqueuedAt.After(now) || c.LastTurn < 0 || seen[c.AttemptID] || q.WorkspaceActive[c.WorkspaceID] < 0 {
			return d, kernel.ErrInvalid
		}
		seen[c.AttemptID] = true
		if c.NextCheckAt.After(now) || !now.Before(c.ExpiresAt) || q.WorkspaceActive[c.WorkspaceID] >= p.WorkspaceSlots {
			continue
		}
		if selected == nil || c.LastTurn < selected.LastTurn || (c.LastTurn == selected.LastTurn && (c.EnqueuedAt.Before(selected.EnqueuedAt) || (c.EnqueuedAt.Equal(selected.EnqueuedAt) && c.AttemptID < selected.AttemptID))) {
			selected = c
		}
	}
	if selected != nil && selected.AttemptID == t.AttemptID && selected.WorkspaceID == t.WorkspaceID {
		d.Action = "submit"
		d.NextCheckAt = time.Time{}
	}
	return d, nil
}

// ValidateExecutionControlPolicy validates explicit configuration without creating
// execution identities, inferring defaults, or claiming measured capacity.
func ValidateExecutionControlPolicy(p ExecutionControlPolicy) error {
	if !validExecutionControlPolicy(p) {
		return kernel.ErrInvalid
	}
	return nil
}
func validExecutionControlPolicy(p ExecutionControlPolicy) bool {
	return p.Version == ExecutionControlV1 && p.QueueLimit >= 1 && p.QueueLimit <= 1000 && p.WorkspaceSlots >= 1 && p.WorkspaceSlots <= 100 && p.MaxAttempts >= 1 && p.MaxAttempts <= 2 && p.MaxChecks >= 1 && p.MaxChecks <= 10000 &&
		boundedControlDuration(p.QueueWait, 15*time.Minute) && boundedControlDuration(p.ExternalWait, 30*time.Minute) && boundedControlDuration(p.RiskWait, 24*time.Hour) && p.RiskWait >= p.ExternalWait &&
		boundedControlDuration(p.BackoffInitial, time.Minute) && boundedControlDuration(p.BackoffMax, time.Minute) && p.BackoffInitial <= p.BackoffMax
}
func boundedControlDuration(d, max time.Duration) bool {
	return d >= time.Millisecond && d <= max && d%time.Microsecond == 0
}
func controlItemKey(s string) bool {
	if len(s) < 1 || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
func validControlClosure(s string) bool {
	return s == "canceled" || s == "queue_expired" || s == "attempt_limit" || s == "risk_closed" || s == "scope_closed"
}
func controlBackoff(p ExecutionControlPolicy, n int64) time.Duration {
	d := p.BackoffInitial
	for i := int64(0); i < n && d < p.BackoffMax; i++ {
		if d > p.BackoffMax/2 {
			return p.BackoffMax
		}
		d *= 2
	}
	return d
}
func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
