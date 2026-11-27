package identity

import (
	"context"
	"saasforge.local/backend/internal/identity/facts"
	"saasforge.local/backend/internal/workspace"
	"errors"
)

type Store = facts.Store
type AccountRecord = facts.AccountRecord
type AuditRecord = facts.AuditRecord
type AccountStore = facts.AccountStore
type ProfileStore = facts.ProfileStore
type SessionRecord = facts.SessionRecord
type CredentialStore = facts.CredentialStore
type AuthorizationStore = facts.AuthorizationStore
type ChallengeRecord = facts.ChallengeRecord
type MailRecord = facts.MailRecord

// Bind reuses domain configuration with capabilities supplied by infrastructure.
// It never begins or commits a transaction, and cannot escape a bound transaction.
func (s *Service) Bind(store Store) *Service {
	bound := s.withStore(store)
	bound.cfg.Transact = func(ctx context.Context, fn func(Store) error) error { return fn(store) }
	bound.cfg.Workspace = func(session Session, _ Store) *workspace.Service { return bound.NewWorkspaceService(session) }
	return bound
}
func (s *Service) transact(ctx context.Context, fn func(Store) error) error {
	if s.cfg.Transact == nil {
		return errors.New("identity transaction capability unavailable")
	}
	return s.cfg.Transact(ctx, fn)
}

// VerifyMerchant retains the private session credential in identity. Account
// locks precede session revalidation, including after a contended lock wait.
func (s *Service) VerifyMerchant(ctx context.Context, session Session, lock bool) (AccountRecord, error) {
	if session.IdentityDomain != Merchant {
		return AccountRecord{}, ErrForbidden
	}
	return s.verifySession(ctx, session, lock)
}
func (s *Service) verifySession(ctx context.Context, session Session, lock bool) (AccountRecord, error) {
	u, err := s.cfg.Store.ReadAccount(ctx, session.IdentityDomain, "id", session.UserID, lock)
	if errors.Is(err, ErrNotFound) {
		return AccountRecord{}, ErrUnauthenticated
	}
	if err != nil {
		return AccountRecord{}, err
	}
	if u.Status != "active" || u.VerifiedAt == nil {
		return AccountRecord{}, ErrUnauthenticated
	}
	valid, err := s.cfg.Store.SessionValid(ctx, session.IdentityDomain, session.digest, session.UserID, u.SecurityVersion, s.cfg.Now())
	if err != nil {
		return AccountRecord{}, err
	}
	if !valid {
		return AccountRecord{}, ErrUnauthenticated
	}
	return u, nil
}

type AdminProvisionRecord = facts.AdminProvisionRecord

type MailJob = facts.MailJob
type MailLease = facts.MailLease
type ChallengeDeliveryRecord = facts.ChallengeDeliveryRecord

// withStore binds reads while preserving the owning transaction runner.
func (s *Service) withStore(store Store) *Service {
	bound := *s
	bound.cfg = s.cfg
	bound.cfg.Store = store
	return &bound
}
