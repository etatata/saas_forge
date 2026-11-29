package usecase

import (
	"context"
	"io"
	"time"
)

// RegistrationPort contains account registration and email-token initiation.
// It keeps registration orchestration independent from session validation.
type RegistrationPort interface {
	Register(string, string) (User, error)
	RequestMagicLink(string, time.Time) (string, error)
}

// RegistrationWithKeyPort extends registration with a caller-owned retry key.
// The key is scoped to the registration endpoint and must return the same user
// when a request is replayed with the same payload.
type RegistrationWithKeyPort interface {
	RegisterWithKey(string, string, string, string) (User, error)
}

// InvitedRegistrationPort completes a previously delivered workspace
// invitation. The caller supplies an idempotency key so retries return the
// original registration receipt.
type InvitedRegistrationPort interface {
	RegisterInvited(string, string, string, string, string) (RegistrationResult, error)
}

type RegistrationResult struct {
	UserID             string `json:"userId"`
	WorkspaceID        string `json:"workspaceId"`
	EligibilityEventID string `json:"eligibilityEventId"`
	InitialAllowance   string `json:"initialAllowance"`
}

// SessionPort contains credential login and one-time magic-link consumption.
type SessionPort interface {
	Login(string, string, time.Time) (Session, error)
	ConsumeMagicLink(string, time.Time) (Session, error)
}

// SecurityPort contains authenticated user session mutations.
type SecurityPort interface {
	Logout(string) error
	Reauthenticate(string, string, time.Time) error
	ChangePassword(string, string, string, time.Time) error
}

// EmailPort contains account verification and password recovery tokens.
type EmailPort interface {
	RequestEmail(string, string, time.Time) error
	ConsumeEmail(string, string, string, time.Time) error
}

// ProfilePort owns the authenticated user's profile and avatar facts. The
// HTTP boundary passes the raw session token so durable implementations can
// revalidate the session inside the same authorization path as the mutation.
type ProfilePort interface {
	GetProfile(context.Context, string) (Profile, error)
	UpdateProfile(context.Context, string, ProfileInput) (Profile, error)
	UploadAvatar(context.Context, string, string, io.Reader) (Profile, error)
	ReadAvatar(context.Context, string, string) ([]byte, error)
}

// AuthenticatedSession is the minimal user-session view needed by HTTP
// boundaries. It intentionally omits the raw session token and any admin
// permissions.
type AuthenticatedSession struct {
	UserID    string
	Email     string
	ExpiresAt time.Time
}

// SessionAuthenticator validates a user cookie against the canonical session
// store. Admin sessions use a separate implementation and cookie.
type SessionAuthenticator interface {
	AuthenticateSession(context.Context, string) (AuthenticatedSession, error)
}

// OAuthStatePort owns state creation and PKCE binding for an identity session.
type OAuthStatePort interface {
	BeginOAuth(string, string, string, time.Time) (string, error)
}

// AuthPort is retained as the aggregate capability for composition roots that
// need the complete authentication surface. HTTP handlers should depend on
// narrow ports whenever a route only needs one capability.
type AuthPort interface {
	RegistrationPort
	SessionPort
	OAuthStatePort
	CompleteOAuth(string, string, string, string, string, time.Time) (Session, error)
}

type ProviderIdentity struct {
	Subject string
	Email   string
}

type OAuthExchangePort interface {
	Exchange(context.Context, string, string, string, string) (ProviderIdentity, error)
}

type OAuthCompletionPort interface {
	CompleteOAuthIdentity(string, string, string, string, string, string, time.Time) (Session, error)
}

var _ AuthPort = (*AuthService)(nil)
var _ RegistrationPort = (*AuthService)(nil)
var _ RegistrationWithKeyPort = (*AuthService)(nil)
var _ SessionPort = (*AuthService)(nil)
var _ SecurityPort = (*AuthService)(nil)
var _ EmailPort = (*AuthService)(nil)
var _ SessionAuthenticator = (*AuthService)(nil)
var _ OAuthStatePort = (*AuthService)(nil)
var _ OAuthCompletionPort = (*AuthService)(nil)
