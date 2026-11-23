package identity

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAdminPortRechecksPermissionAfterLock(t *testing.T) {
	p := &authorizationMemory{account: AccountRecord{ID: "op", Status: "active", VerifiedAt: timeRef()}, valid: true}
	s := &Service{allowedPermissions: map[string]bool{"edit": true}, cfg: Config{Store: p, Now: func() time.Time { return *timeRef() }}}
	_, err := s.VerifyAdmin(context.Background(), Session{IdentityDomain: Admin, UserID: "op", Permissions: []string{"edit"}}, "edit")
	if !errors.Is(err, ErrForbidden) || !p.locked {
		t.Fatalf("stale permission accepted: %v locked=%v", err, p.locked)
	}
}
func TestAdminPortExpiredSessionCannotEnterCallback(t *testing.T) {
	p := &authorizationMemory{account: AccountRecord{ID: "op", Status: "active", VerifiedAt: timeRef(), Permissions: []string{"edit"}}, valid: false}
	s := &Service{allowedPermissions: map[string]bool{"edit": true}, cfg: Config{Store: p, Now: func() time.Time { return *timeRef() }, Transact: func(ctx context.Context, fn func(Store) error) error { return fn(p) }}}
	called := false
	err := s.AdminWrite(context.Background(), Session{IdentityDomain: Admin, UserID: "op"}, "edit", nil, func(Store, AccountRecord) error { called = true; return nil })
	if !errors.Is(err, ErrUnauthenticated) || called {
		t.Fatalf("unauthorized callback: %v called=%v", err, called)
	}
}

type authorizationMemory struct {
	Store
	account       AccountRecord
	valid, locked bool
}

func (p *authorizationMemory) LockAdminShared(context.Context, string) error {
	p.locked = true
	return nil
}
func (p *authorizationMemory) ReadAccount(context.Context, Domain, string, string, bool) (AccountRecord, error) {
	return p.account, nil
}
func (p *authorizationMemory) SessionValid(context.Context, Domain, string, string, int64, time.Time) (bool, error) {
	return p.valid, nil
}
func (p *authorizationMemory) SessionFresh(context.Context, Domain, string, string, time.Time, time.Time) (bool, error) {
	return true, nil
}
