package usecase

import (
	"context"
	"time"
)

// RegistrationPort contains account registration and email-token initiation.
// It keeps registration orchestration independent from session validation.
type RegistrationPort interface {
	Register(string, string) (User, error)
	RequestMagicLink(string, time.Time) (string, error)
}

// SessionPort contains credential login and one-time magic-link consumption.
type SessionPort interface {
	Login(string, string, time.Time) (Session, error)
	ConsumeMagicLink(string, time.Time) (Session, error)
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
var _ SessionPort = (*AuthService)(nil)
var _ SessionAuthenticator = (*AuthService)(nil)
var _ OAuthStatePort = (*AuthService)(nil)
var _ OAuthCompletionPort = (*AuthService)(nil)
