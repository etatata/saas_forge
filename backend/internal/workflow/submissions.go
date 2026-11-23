// Package workflow 维护持久执行的事务交接事实。
package workflow

import (
	"context"
	"dianying.local/backend/internal/kernel"
)

type Submission struct {
	ID, ProjectRef, UnitID string
	ProjectRevision        int64
}

// SubmissionStore 绑定调用方已经授权的事务；不负责提交、回滚或外部 I/O。
type SubmissionStore interface {
	LockUnit(context.Context, string) error
	FindReceipt(context.Context, string, string) (Submission, bool, error)
	FindSubmission(context.Context, string, string) (Submission, bool, error)
	InsertSubmission(context.Context, string, string, Submission) error
	InsertReceipt(context.Context, string, string, string) error
}

// SubmitTx 在领域门禁和预占写入后调用；冲突须令调用方整笔事务回滚。
func SubmitTx(ctx context.Context, store SubmissionStore, wid, project string, revision int64, unitID, key string) error {
	if store == nil || wid == "" || project == "" || revision < 0 || unitID == "" || key == "" {
		return kernel.ErrInvalid
	}
	if err := store.LockUnit(ctx, unitID); err != nil {
		return err
	}
	receipt, found, err := store.FindReceipt(ctx, wid, key)
	if err != nil {
		return err
	}
	if found {
		if receipt.UnitID != unitID || receipt.ProjectRef != project || receipt.ProjectRevision != revision {
			return kernel.ErrConflict
		}
		return nil
	}
	row, found, err := store.FindSubmission(ctx, wid, unitID)
	if err != nil {
		return err
	}
	if found {
		if row.ProjectRef != project || row.ProjectRevision != revision {
			return kernel.ErrConflict
		}
	} else {
		row = Submission{ID: kernel.NewID(), ProjectRef: project, ProjectRevision: revision, UnitID: unitID}
		if err := store.InsertSubmission(ctx, wid, key, row); err != nil {
			return err
		}
	}
	return store.InsertReceipt(ctx, wid, key, row.ID)
}

// ReplayTx 只读取已提交回执；当前会话与成员仍由调用方在事务内重验。
func ReplayTx(ctx context.Context, store SubmissionStore, wid, project, unitID, key string) (bool, error) {
	row, found, err := store.FindReceipt(ctx, wid, key)
	if err != nil || !found {
		return false, err
	}
	if row.ProjectRef != project || row.UnitID != unitID {
		return false, kernel.ErrConflict
	}
	return true, nil
}
