package identity

import (
	"context"
	"errors"
	"slices"
	"time"
)

// VerifyAdmin is called on a transaction-bound service. The shared operator lock
// is held until the infrastructure commits or rolls back the entire operation.
func (s *Service) VerifyAdmin(ctx context.Context, session Session, permission string) (AccountRecord, error) {
	if session.IdentityDomain != Admin || !s.allowedPermissions[permission] {
		return AccountRecord{}, ErrForbidden
	}
	if err := s.cfg.Store.LockAdminShared(ctx, session.UserID); err != nil {
		return AccountRecord{}, err
	}
	return s.verifyAdminPermission(ctx, session, permission)
}
func (s *Service) verifyAdminPermission(ctx context.Context, session Session, permission string) (AccountRecord, error) {
	op, err := s.verifySession(ctx, session, false)
	if err != nil {
		return AccountRecord{}, err
	}
	if !slices.Contains(op.Permissions, permission) {
		return AccountRecord{}, ErrForbidden
	}
	return op, nil
}

// FreshAdminAuthority captures only the identity facts needed by an already
// authorized, durable operation. Its caller must bind it to that operation.
func (s *Service) FreshAdminAuthority(ctx context.Context, session Session, permission string) (int64, time.Time, error) {
	actor, err := s.VerifyAdmin(ctx, session, permission)
	if err != nil {
		return 0, time.Time{}, err
	}
	if err = s.RequireFresh(ctx, session); err != nil {
		return 0, time.Time{}, err
	}
	stored, err := s.cfg.Store.ReadSession(ctx, Admin, session.digest, s.cfg.Now())
	if err != nil {
		return 0, time.Time{}, err
	}
	if stored.UserID != actor.ID || stored.SecurityVersion != actor.SecurityVersion || stored.ReauthenticatedAt == nil {
		return 0, time.Time{}, ErrUnauthenticated
	}
	return actor.SecurityVersion, minTime(stored.ExpiresAt, stored.ReauthenticatedAt.Add(reauthenticationWindow)).UTC(), nil
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// VerifyDelegatedAdmin locks the original actor's authorization rather than
// manufacturing a login session in the process that executes the operation.
func (s *Service) VerifyDelegatedAdmin(ctx context.Context, actor, permission string, securityVersion int64, expires time.Time) error {
	if !s.allowedPermissions[permission] {
		return ErrForbidden
	}
	if err := s.cfg.Store.LockAdminShared(ctx, actor); err != nil {
		return err
	}
	current, err := s.cfg.Store.ReadAccount(ctx, Admin, "id", actor, false)
	if errors.Is(err, ErrNotFound) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	if current.Status != "active" || current.VerifiedAt == nil || current.SecurityVersion != securityVersion || !slices.Contains(current.Permissions, permission) {
		return ErrForbidden
	}
	if !s.cfg.Now().Before(expires) {
		return ErrReauthentication
	}
	return nil
}

// AdminWrite preserves preflight and post-lock checks for high-risk changes.
func (s *Service) AdminWrite(ctx context.Context, session Session, permission string, targets []string, fn func(Store, AccountRecord) error) error {
	if session.IdentityDomain != Admin || !s.allowedPermissions[permission] {
		return ErrForbidden
	}
	if _, err := s.verifyAdminPermission(ctx, session, permission); err != nil {
		return err
	}
	if err := s.RequireFresh(ctx, session); err != nil {
		return err
	}
	return s.transact(ctx, func(tx Store) error {
		if targets != nil {
			if err := tx.LockAdminManagers(ctx, append([]string{session.UserID}, targets...)); err != nil {
				return err
			}
		} else if err := tx.LockAdminShared(ctx, session.UserID); err != nil {
			return err
		}
		bound := s.Bind(tx)
		op, err := bound.verifyAdminPermission(ctx, session, permission)
		if err != nil {
			return err
		}
		if err = bound.RequireFresh(ctx, session); err != nil {
			return err
		}
		return fn(tx, op)
	})
}
func (s *Service) VerifyMerchantFresh(ctx context.Context, session Session) error {
	if _, err := s.VerifyMerchant(ctx, session, false); err != nil {
		return err
	}
	return s.RequireFresh(ctx, session)
}
func (s *Service) LockMerchantUsers(ctx context.Context, session Session, target string) error {
	if session.IdentityDomain != Merchant {
		return ErrForbidden
	}
	ids, err := s.cfg.Store.LockMerchantAccounts(ctx, []string{session.UserID, target})
	if err != nil {
		return err
	}
	if !slices.Contains(ids, target) {
		return ErrNotFound
	}
	_, err = s.VerifyMerchant(ctx, session, false)
	return err
}
func (s *Service) RequireAdminManagerRemains(ctx context.Context, excluding []string) error {
	n, err := s.cfg.Store.AdminManagerCount(ctx, excluding)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrLastAdminManager
	}
	return nil
}
