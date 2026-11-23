package ops

import (
	"context"
	"time"

	"dianying.local/backend/internal/kernel"
)

// WorkQualityAppealInput contains exact output identity checked by the
// application against the locked media version in the same transaction.
type WorkQualityAppealInput struct {
	WorkspaceID, ActorID, ActionID                               string
	WorkVersionID, FileID, FileVersionID, FileSHA256, ReasonCode string
}

type WorkQualityAppeal struct {
	WorkQualityAppealInput
	ID          string
	SubmittedAt time.Time
}

type WorkAppealRepairSource struct {
	WorkspaceID, WorkVersionID, AppealID, QualityEventID string
	FileID, FileVersionID, FileSHA256                    string
}

type WorkAppealRepairAuthorization struct {
	WorkAppealRepairSource
	ID, ActorID, ActionID string
	SecurityVersion       int64
	AuthorizedUntil       time.Time
}

type WorkAppealRepairDisposition struct {
	WorkAppealRepairAuthorization
	Outcome, RepairID string
}

type WorkQualityAppealStore interface {
	DBNow(context.Context) (time.Time, error)
	InsertWorkQualityAppeal(context.Context, WorkQualityAppeal) (bool, error)
	FindWorkQualityAppealAction(context.Context, string, string, string) (WorkQualityAppeal, bool, error)
}

func SubmitWorkQualityAppealTx(ctx context.Context, store WorkQualityAppealStore, in WorkQualityAppealInput) (WorkQualityAppeal, error) {
	at, err := store.DBNow(ctx)
	if err != nil {
		return WorkQualityAppeal{}, err
	}
	appeal := WorkQualityAppeal{WorkQualityAppealInput: in, ID: kernel.NewID(), SubmittedAt: at.UTC()}
	inserted, err := store.InsertWorkQualityAppeal(ctx, appeal)
	if err != nil {
		return WorkQualityAppeal{}, err
	}
	if inserted {
		return appeal, nil
	}
	original, found, err := store.FindWorkQualityAppealAction(ctx, in.WorkspaceID, in.ActorID, in.ActionID)
	if err != nil {
		return WorkQualityAppeal{}, err
	}
	if !found || original.WorkQualityAppealInput != in {
		return WorkQualityAppeal{}, kernel.ErrConflict
	}
	return original, nil
}
