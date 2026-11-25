package usecase

import "time"

import "context"

// AuthPort is the protocol-independent identity capability used by HTTP and
// worker composition roots. Implementations may be in-memory test doubles or
// the canonical PostgreSQL adapter.
type AuthPort interface {
	Register(string, string) (User, error)
	Login(string, string, time.Time) (Session, error)
	RequestMagicLink(string, time.Time) (string, error)
	ConsumeMagicLink(string, time.Time) (Session, error)
	BeginOAuth(string, string, string, time.Time) (string, error)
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
var _ OAuthCompletionPort = (*AuthService)(nil)
