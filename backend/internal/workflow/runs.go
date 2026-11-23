package workflow

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"regexp"
	"time"
)

const MarketingRegenerationKind = "marketing_regeneration"
const RegenerationKeyframeKind = "regeneration_keyframe"

type RunInput struct {
	RequestID                                                                        string
	WorkspaceID, ProjectID, VideoTaskID, ConfirmationID, UnitID, WorkflowType, Stage string
	ProjectRevision                                                                  int64
}
type Run struct {
	RunInput
	ID, JobID string
	CreatedAt time.Time
}

// RunStore is bound to the confirmation transaction. It owns no transaction lifecycle.
type RunStore interface {
	LockUnit(context.Context, string) error
	FindRun(context.Context, string, string) (Run, bool, error)
	InsertRun(context.Context, Run) error
	InsertStartJob(context.Context, Run) error
	AppendRunReady(context.Context, Run) error
}

var runUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var workflowCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
var stageName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// StartRunTx records the initial stage command, not a provider submission.
func StartRunTx(ctx context.Context, store RunStore, in RunInput, at time.Time) (Run, error) {
	if store == nil || at.IsZero() || in.ProjectRevision < 0 || !workflowCode.MatchString(in.WorkflowType) || !stageName.MatchString(in.Stage) {
		return Run{}, kernel.ErrInvalid
	}
	for _, id := range []string{in.RequestID, in.WorkspaceID, in.ProjectID, in.VideoTaskID, in.ConfirmationID, in.UnitID} {
		if !runUUID.MatchString(id) {
			return Run{}, kernel.ErrInvalid
		}
	}
	if err := store.LockUnit(ctx, in.UnitID); err != nil {
		return Run{}, err
	}
	previous, found, err := store.FindRun(ctx, in.WorkspaceID, in.ConfirmationID)
	if err != nil {
		return Run{}, err
	}
	if found {
		if previous.RunInput != in {
			return Run{}, kernel.ErrConflict
		}
		return previous, nil
	}
	out := Run{RunInput: in, ID: kernel.NewID(), JobID: kernel.NewID(), CreatedAt: at.UTC().Truncate(time.Microsecond)}
	if err := store.InsertRun(ctx, out); err != nil {
		return Run{}, err
	}
	if err := store.InsertStartJob(ctx, out); err != nil {
		return Run{}, err
	}
	if err := store.AppendRunReady(ctx, out); err != nil {
		return Run{}, err
	}
	return out, nil
}

// RequireRunReceiptTx fails closed for pre-migration receipts with no execution.
// It verifies frozen facts, so superseding the current intent cannot erase a receipt.
func RequireRunReceiptTx(ctx context.Context, store RunStore, wid, confirmation, project, unit string) error {
	if store == nil {
		return kernel.ErrInvalid
	}
	row, found, err := store.FindRun(ctx, wid, confirmation)
	if err != nil {
		return err
	}
	if !found || row.ProjectID != project || row.UnitID != unit {
		return kernel.ErrConflict
	}
	return nil
}
