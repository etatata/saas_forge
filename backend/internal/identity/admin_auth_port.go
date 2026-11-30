package identity

import (
	"context"
	"errors"
	"time"

	"saasforge.local/backend/internal/identity/facts"
)

// AuthStore holds exactly the capabilities needed to authenticate an account,
// enroll an administrator and deliver the associated challenges.
type AuthStore interface {
	facts.AccountStore
	facts.CredentialStore
	facts.EmailStore
	facts.MailStore
	AppendAudit(context.Context, AuditRecord) error
	InsertAdmin(context.Context, AdminProvisionRecord) error
	SetMFA(context.Context, string, []byte, int64) error
	ActivationEmail(context.Context, string, time.Time) (string, error)
	ActivateAdmin(context.Context, string, string, time.Time, int64) error
}

type AdminAuthService interface {
	AuthPort
	NotificationPort
	CSRFToken(Domain) string
	ValidCSRF(Domain, string) bool
	Origin(Domain) string
	StartAdminActivation(context.Context, string) (AdminActivation, error)
	CompleteAdminActivation(context.Context, string, string, string, string) error
	ProvisionAdmin(context.Context, string, string, []string) (Enrollment, error)
	ProvisionAdminPersisted(context.Context, string, string, []string, func(Enrollment) error) (Enrollment, error)
}

func NewAdminAuth(cfg Config, store AuthStore, transact func(context.Context, func(AuthStore) error) error) (AdminAuthService, error) {
	if store == nil || transact == nil {
		return nil, errors.New("admin identity persistence required")
	}
	s, err := newIdentityService(cfg)
	if err != nil {
		return nil, err
	}
	s.adminStore = store
	s.adminTransact = transact
	return s, nil
}

func (s *Service) authStore() AuthStore {
	if s.adminStore != nil {
		return s.adminStore
	}
	return s.cfg.Store
}
func (s *Service) transactAuth(ctx context.Context, fn func(AuthStore) error) error {
	if s.adminTransact != nil {
		return s.adminTransact(ctx, fn)
	}
	return s.transact(ctx, func(store Store) error { return fn(store) })
}
