package creation

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"regexp"
	"time"
)

type QueuedConfirmation struct{ ProjectID, TaskID, ConfirmationID, UnitID, RunID, ActorID string }
type RejectedConfirmation struct {
	ProjectID, TaskID, ConfirmationID, UnitID, ActorID, ActionDigest, ReasonCode string
	OccurredAt                                                                   time.Time
}
type ConfirmationOutcomeStore interface {
	LockOutcomeTask(context.Context, string, string) (TaskIdentity, error)
	FindQueuedConfirmation(context.Context, string, string) (QueuedConfirmation, bool, error)
	QueueTask(context.Context, string, string, time.Time) error
	InsertQueuedConfirmation(context.Context, string, string, QueuedConfirmation, time.Time) error
	InsertRejectedConfirmation(context.Context, string, string, RejectedConfirmation, time.Time) error
}

var actionDigestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
var confirmationRejectionReasons = map[string]bool{"CONFIRMATION_FORBIDDEN": true, "INSUFFICIENT_CREDITS": true, "QUOTE_EXPIRED": true, "QUOTE_CONFLICT": true, "WORKSPACE_RESTRICTED": true, "LICENSE_BLOCKED": true, "CONFIRMATION_STALE": true}

func validOutcomeIDs(ids ...string) bool {
	for _, id := range ids {
		if !projectID.MatchString(id) {
			return false
		}
	}
	return true
}
func (s *Service) RecordQueuedConfirmationTx(ctx context.Context, store ConfirmationOutcomeStore, wid string, q QueuedConfirmation) error {
	if s == nil || store == nil || !validOutcomeIDs(wid, q.ProjectID, q.TaskID, q.ConfirmationID, q.UnitID, q.RunID, q.ActorID) {
		return kernel.ErrInvalid
	}
	task, err := store.LockOutcomeTask(ctx, wid, q.TaskID)
	if err != nil {
		return err
	}
	if task.ProjectRef != q.ProjectID {
		return kernel.ErrNotFound
	}
	previous, found, err := store.FindQueuedConfirmation(ctx, wid, q.ConfirmationID)
	if err != nil {
		return err
	}
	if found {
		if previous.ProjectID != q.ProjectID || previous.TaskID != q.TaskID || previous.UnitID != q.UnitID || previous.RunID != q.RunID {
			return kernel.ErrConflict
		}
		return nil
	}
	switch task.Status {
	case "awaiting_confirmation", "queued", "running":
	default:
		return kernel.ErrConflict
	}
	at := s.now().UTC().Truncate(time.Microsecond)
	if task.Status == "awaiting_confirmation" {
		if err := store.QueueTask(ctx, wid, q.TaskID, at); err != nil {
			return err
		}
	}
	return store.InsertQueuedConfirmation(ctx, wid, q.TaskID, q, at)
}

// RequireQueuedConfirmationReceiptTx checks immutable history, not current task status.
func (s *Service) RequireQueuedConfirmationReceiptTx(ctx context.Context, store ConfirmationOutcomeStore, wid, confirmation, project, unit string) error {
	if s == nil || store == nil {
		return kernel.ErrInvalid
	}
	q, found, err := store.FindQueuedConfirmation(ctx, wid, confirmation)
	if err != nil {
		return err
	}
	if !found || q.ProjectID != project || q.UnitID != unit {
		return kernel.ErrConflict
	}
	return nil
}
func (s *Service) RecordRejectedConfirmationTx(ctx context.Context, store ConfirmationOutcomeStore, wid string, r RejectedConfirmation) error {
	if s == nil || store == nil || r.OccurredAt.IsZero() || !validOutcomeIDs(wid, r.ProjectID, r.TaskID, r.ConfirmationID, r.UnitID, r.ActorID) || !actionDigestPattern.MatchString(r.ActionDigest) || !confirmationRejectionReasons[r.ReasonCode] {
		return kernel.ErrInvalid
	}
	task, err := store.LockOutcomeTask(ctx, wid, r.TaskID)
	if err != nil {
		return err
	}
	if task.ProjectRef != r.ProjectID {
		return kernel.ErrNotFound
	}
	r.OccurredAt = r.OccurredAt.UTC().Truncate(time.Microsecond)
	return store.InsertRejectedConfirmation(ctx, wid, r.TaskID, r, s.now().UTC().Truncate(time.Microsecond))
}
