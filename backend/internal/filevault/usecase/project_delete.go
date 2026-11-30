package usecase

import (
	"context"
	"errors"
	"saasforge.local/backend/internal/filevault/port"
)

var ErrAlreadyDeleted = errors.New("file deletion already accepted")

type DeleteReceipt struct {
	ID, Workspace, Key, Operation string
	Revision                      int64
	Confirmed                     bool
}

func (s *ProjectService) Delete(ctx context.Context, wid, id string) error {
	if s.AdmitDelete == nil {
		return ErrMaintenance
	}
	err := s.AdmitDelete(ctx, wid, id)
	if err != nil && !errors.Is(err, ErrAlreadyDeleted) {
		return err
	}
	return s.cleanupDelete(ctx, wid, id)
}
func (s *ProjectService) cleanupDelete(ctx context.Context, wid, id string) error {
	return s.Repo.WithUpload(ctx, "delete/"+id, func() error {
		d, err := s.Repo.DeleteReceipt(ctx, wid, id)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if !d.Confirmed {
			if s.ResumeDelete == nil {
				return ErrMaintenance
			}
			op, err := s.ResumeDelete(ctx, d.Operation)
			if err != nil {
				return err
			}
			if op.Revision != d.Revision || !port.ValidLogicalKey(d.Key) {
				return ErrMaintenance
			}
			if err = op.Store.Delete(ctx, d.Key); err != nil && !errors.Is(err, port.ErrMissing) {
				return err
			}
			if err = s.Repo.ConfirmSourceDelete(ctx, d.Operation); err != nil {
				return err
			}
		}
		if err = s.Gate.FinishProjectOperation(ctx, d.Operation); err != nil {
			return err
		}
		return s.Repo.ClearDelete(ctx, d.Operation)
	})
}
func (s *ProjectService) retryDeletes(ctx context.Context) error {
	pending, err := s.Repo.PendingDeletes(ctx)
	if err != nil {
		return err
	}
	var first error
	for _, item := range pending {
		if err = s.cleanupDelete(ctx, item.Workspace, item.ID); err != nil && !errors.Is(err, ErrConflict) && first == nil {
			first = err
		}
	}
	return first
}
