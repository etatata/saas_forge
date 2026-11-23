package creation

import (
	"context"

	"dianying.local/backend/internal/kernel"
)

// ChangeFirstQuoteInputWait records the consequence of an exact ops action.
// The caller holds the project and task locks and freezes the new wait in this transaction.
func ChangeFirstQuoteInputWait(ctx context.Context, s TaskOutcomeStore, current TaskOutcome, actionID string, next TaskWaitKind) error {
	if current.ScopeID != "" || current.Cycle != 0 || actionID == "" {
		return kernel.ErrConflict
	}
	status := ""
	switch {
	case next == WaitForInput && (current.Status == "awaiting_confirmation" || current.Status == "user_not_continued"):
		status = "awaiting_input"
	case next == WaitForQuote && current.Status == "awaiting_input":
		status = "awaiting_confirmation"
	default:
		return kernel.ErrConflict
	}
	now, err := s.DBNow(ctx)
	if err != nil {
		return err
	}
	updated := current
	updated.Status = status
	updated.Revision++
	return s.AppendTaskOutcome(ctx, current, TaskOutcomeEvent{
		ID: kernel.NewID(), PreviousStatus: current.Status, InputActionID: actionID, TaskOutcome: updated, RecordedAt: now,
	})
}
