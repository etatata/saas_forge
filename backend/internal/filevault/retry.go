package filevault

import (
	"context"
	"saasforge.local/backend/internal/kernel"
)

type RetryStore interface {
	LockRetryUpload(context.Context, string, string) (Upload, error)
	ResetRejectedUpload(context.Context, string, string, string) error
	AuditRetry(context.Context, kernel.Actor, string, string) error
	ReadOwnedRetryUpload(context.Context, string, string, string) (Upload, error)
}

func (s *Service) RetryRejected(ctx context.Context, session kernel.Actor, wid, uploadID string) (Upload, error) {
	if !s.enabled() || s.hooks.RetryWithin == nil {
		return Upload{}, ErrUnavailable
	}
	var out Upload
	err := s.hooks.RetryWithin(ctx, session, wid, func(store RetryStore) error {
		current, err := store.LockRetryUpload(ctx, wid, uploadID)
		if err != nil {
			return err
		}
		if current.State != "rejected" {
			return kernel.ErrConflict
		}
		if err := store.ResetRejectedUpload(ctx, wid, uploadID, current.VersionID); err != nil {
			return err
		}
		if err := store.AuditRetry(ctx, session, wid, uploadID); err != nil {
			return err
		}
		out, err = store.ReadOwnedRetryUpload(ctx, session.UserID, wid, uploadID)
		return err
	})
	return out, err
}
