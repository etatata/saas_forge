package identity

import (
	"context"
	"crypto/cipher"
	"saasforge.local/backend/internal/kernel"
	"saasforge.local/backend/internal/workspace"
	"time"
)

type Message struct{ To, Subject, Text string }
type Sender interface {
	Send(context.Context, Message) error
}
type Config struct {
	Workspace               func(Session, Store) *workspace.Service
	Store                   Store
	Transact                func(context.Context, func(Store) error) error
	AllowedPermissions      []string
	Key                     []byte
	UserOrigin, AdminOrigin string
	Now                     kernel.Clock
	Sender                  Sender
	SenderRegistry          *SenderRegistry
	AvatarStore             AvatarStore
	OperatorRef             string
}
type Session struct {
	UserID            string     `json:"userId"`
	IdentityDomain    Domain     `json:"identityDomain"`
	Email             string     `json:"email"`
	Permissions       []string   `json:"permissions"`
	ExpiresAt         time.Time  `json:"expiresAt"`
	ReauthenticatedAt *time.Time `json:"reauthenticatedAt"`
	digest            string
}
type Enrollment struct{ UserID, URI string }
type Service struct {
	adminStore         AdminAuthStore
	adminTransact      func(context.Context, func(AdminAuthStore) error) error
	allowedPermissions map[string]bool
	cfg                Config
	cipher             cipher.AEAD
}

func (s *Service) OperatorRef() string { return s.cfg.OperatorRef }
