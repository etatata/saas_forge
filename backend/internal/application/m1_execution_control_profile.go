package application

import (
	"time"

	"dianying.local/backend/internal/ai"
	"dianying.local/backend/internal/kernel"
)

// M1ExecutionControlProfile is shared by the private worker and operator command.
// Durations are explicit strings; this parser never supplies deployment defaults.
type M1ExecutionControlProfile struct {
	Version                                                       string
	QueueLimit, WorkspaceSlots                                    int
	MaxAttempts, MaxChecks                                        int64
	QueueWait, ExternalWait, RiskWait, BackoffInitial, BackoffMax string
}

func (c *M1ExecutionControlProfile) Policy() (*ai.ExecutionControlPolicy, error) {
	if c == nil {
		return nil, kernel.ErrInvalid
	}
	out := ai.ExecutionControlPolicy{Version: c.Version, QueueLimit: c.QueueLimit, WorkspaceSlots: c.WorkspaceSlots, MaxAttempts: c.MaxAttempts, MaxChecks: c.MaxChecks}
	for _, entry := range []struct {
		value  string
		target *time.Duration
	}{{c.QueueWait, &out.QueueWait}, {c.ExternalWait, &out.ExternalWait}, {c.RiskWait, &out.RiskWait}, {c.BackoffInitial, &out.BackoffInitial}, {c.BackoffMax, &out.BackoffMax}} {
		d, e := time.ParseDuration(entry.value)
		if e != nil {
			return nil, kernel.ErrInvalid
		}
		*entry.target = d
	}
	if e := ai.ValidateExecutionControlPolicy(out); e != nil {
		return nil, e
	}
	return &out, nil
}
