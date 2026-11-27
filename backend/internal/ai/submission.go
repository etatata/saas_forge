package ai

import (
	"context"
	"saasforge.local/backend/internal/kernel"
	"time"
)

// SubmissionObservation is append-only. A durable submitting marker is a
// consumed POST permit even when the process never observes its response.
type SubmissionObservation struct {
	ID, WorkspaceID, AttemptID, State, ExternalID, RequestID string
	ObservedAt                                               time.Time
}

func (s SubmissionObservation) DefinitivelyFailed() bool {
	return s.State == "failed" && s.ExternalID != "" || s.State == "rejected" && s.ExternalID == ""
}

type SubmissionStore interface {
	LockSubmission(context.Context, string, string) (Attempt, []SubmissionObservation, error)
	AppendSubmission(context.Context, SubmissionObservation) error
	FindExternal(context.Context, string, string) (ExternalIdentity, bool, error)
}

type SubmissionHistoryReader interface {
	ReadSubmissionHistory(context.Context, string, string) ([]SubmissionObservation, error)
	FindExternal(context.Context, string, string) (ExternalIdentity, bool, error)
	FindNativeUsage(context.Context, string, string) (UsageObservation, bool, error)
}

// RequireReplaceableSubmission preserves permits and provider results that
// still require reconciliation before funding another job for the same item.
func RequireReplaceableSubmission(ctx context.Context, s SubmissionHistoryReader, wid, id string) error {
	if s == nil || !attemptUUID.MatchString(wid) || !attemptUUID.MatchString(id) {
		return kernel.ErrInvalid
	}
	if _, found, err := s.FindNativeUsage(ctx, wid, id); err != nil {
		return err
	} else if found {
		return kernel.ErrConflict
	}
	history, err := s.ReadSubmissionHistory(ctx, wid, id)
	if err != nil {
		return err
	}
	if len(history) != 0 {
		last := history[len(history)-1]
		if !last.DefinitivelyFailed() {
			return kernel.ErrConflict
		}
		if last.State == "failed" {
			return nil
		}
	}
	_, known, err := s.FindExternal(ctx, wid, id)
	if err != nil {
		return err
	}
	if known {
		return kernel.ErrConflict
	}
	return nil
}

// BeginSubmissionTx returns a permit only for the first transition. The caller
// must commit this transaction before using it; a commit error means no POST.
func BeginSubmissionTx(ctx context.Context, s SubmissionStore, wid, id string, at time.Time) (bool, error) {
	if s == nil || !attemptUUID.MatchString(wid) || !attemptUUID.MatchString(id) || at.IsZero() {
		return false, kernel.ErrInvalid
	}
	a, history, e := s.LockSubmission(ctx, wid, id)
	if e != nil {
		return false, e
	}
	if a.ID != id || a.WorkspaceID != wid {
		return false, kernel.ErrConflict
	}
	if len(history) > 0 {
		return false, nil
	}
	_, known, e := s.FindExternal(ctx, wid, id)
	if e != nil {
		return false, e
	}
	if known {
		return false, nil
	}
	e = s.AppendSubmission(ctx, SubmissionObservation{ID: kernel.NewID(), WorkspaceID: wid, AttemptID: id, State: "submitting", ObservedAt: at.UTC().Truncate(time.Microsecond)})
	return e == nil, e
}
func ObserveSubmissionTx(ctx context.Context, s SubmissionStore, x SubmissionObservation) error {
	if s == nil || !attemptUUID.MatchString(x.ID) || !attemptUUID.MatchString(x.WorkspaceID) || !attemptUUID.MatchString(x.AttemptID) || x.ObservedAt.IsZero() ||
		(x.ExternalID != "" && !externalToken.MatchString(x.ExternalID)) || (x.RequestID != "" && !externalToken.MatchString(x.RequestID)) {
		return kernel.ErrInvalid
	}
	switch x.State {
	case "unknown", "accepted", "succeeded", "rejected", "failed":
	default:
		return kernel.ErrInvalid
	}
	x.ObservedAt = x.ObservedAt.UTC().Truncate(time.Microsecond)
	a, history, e := s.LockSubmission(ctx, x.WorkspaceID, x.AttemptID)
	if e != nil {
		return e
	}
	if a.ID != x.AttemptID || a.WorkspaceID != x.WorkspaceID {
		return kernel.ErrConflict
	}
	for _, old := range history {
		if old.ID == x.ID {
			if old == x {
				return nil
			}
			return kernel.ErrConflict
		}
	}
	if x.ExternalID != "" {
		external, found, e := s.FindExternal(ctx, x.WorkspaceID, x.AttemptID)
		if e != nil {
			return e
		}
		if !found || external.ExternalID != x.ExternalID {
			return kernel.ErrConflict
		}
	}
	if len(history) == 0 {
		if x.ExternalID == "" || (x.State != "accepted" && x.State != "succeeded" && x.State != "failed") {
			return kernel.ErrConflict
		}
		return s.AppendSubmission(ctx, x)
	}
	last := history[len(history)-1]
	if x.ObservedAt.Before(last.ObservedAt) {
		return kernel.ErrConflict
	}
	switch last.State {
	case "submitting":
	case "unknown":
		if x.State != "unknown" && x.State != "accepted" && !((x.State == "succeeded" || x.State == "failed") && x.ExternalID != "") {
			return kernel.ErrConflict
		}
	case "accepted":
		if x.State != "accepted" && x.State != "succeeded" && x.State != "failed" && x.State != "unknown" {
			return kernel.ErrConflict
		}
	default:
		return kernel.ErrConflict
	}
	if (x.State == "accepted" || x.State == "succeeded") && x.ExternalID == "" {
		return kernel.ErrConflict
	}
	if last.ExternalID != "" && x.ExternalID != last.ExternalID {
		return kernel.ErrConflict
	}
	return s.AppendSubmission(ctx, x)
}
