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

// AdminAuthStore extends credentials with the operator-only legacy enrollment transition.
type AdminAuthStore interface {
	AuthStore
	facts.AdminDirectoryStore
	BeginAdminEnrollment(context.Context, string, time.Time) (bool, error)
}

type AdminDirectory interface {
	ListAdmins(context.Context, Session, string, int) (AdminAccountPage, error)
	GetAdmin(context.Context, Session, string) (AdminAccountDetail, error)
}

type AdminAuthService interface {
	AdminDirectory
	InviteLegacyAdmin(context.Context, string) error
	AuthPort
	ReauthenticateAdminMFA(context.Context, Session, string) error
	NotificationPort
	CSRFToken(Domain) string
	ValidCSRF(Domain, string) bool
	Origin(Domain) string
	StartAdminActivation(context.Context, string) (AdminActivation, error)
	CompleteAdminActivation(context.Context, string, string, string, string) error
	ProvisionAdmin(context.Context, string, string, []string) (Enrollment, error)
	ProvisionAdminPersisted(context.Context, string, string, []string, func(Enrollment) error) (Enrollment, error)
}

func NewAdminAuth(cfg Config, store AdminAuthStore, transact func(context.Context, func(AdminAuthStore) error) error) (AdminAuthService, error) {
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
		return s.adminTransact(ctx, func(tx AdminAuthStore) error { return fn(tx) })
	}
	return s.transact(ctx, func(store Store) error { return fn(store) })
}

// InviteLegacyAdmin verifies the stored mailbox through the existing activation
// flow. A repeated invocation cannot replace an enrolled authenticator.
func (s *Service) InviteLegacyAdmin(ctx context.Context, email string) error {
	if s.cfg.OperatorRef == "" || s.adminTransact == nil {
		return ErrForbidden
	}
	email, err := normalizedEmail(email)
	if err != nil {
		return err
	}
	return s.adminTransact(ctx, func(tx AdminAuthStore) error {
		account, err := tx.ReadAccount(ctx, Admin, "email", email, true)
		if err != nil {
			return err
		}
		if account.Status == "disabled" || (account.Status == "active" && len(account.MFACiphertext) > 0) || account.TOTPCounter >= 0 {
			return ErrConflict
		}
		ok, err := tx.BeginAdminEnrollment(ctx, account.ID, s.cfg.Now())
		if err != nil {
			return err
		}
		if !ok {
			return ErrConflict
		}
		if err := s.queueEmailTx(ctx, tx, Admin, account.ID, "activate_admin"); err != nil {
			return err
		}
		return tx.AppendAudit(ctx, AuditRecord{ID: NewID(), Domain: Admin, ActorRef: s.cfg.OperatorRef, TargetID: account.ID, Action: "admin_mfa_enrollment_invite"})
	})
}
