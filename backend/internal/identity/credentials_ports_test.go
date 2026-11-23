package identity

import (
	"context"
	"errors"
	"golang.org/x/crypto/bcrypt"
	"testing"
	"time"
)

func TestCredentialPortLoginRollbackOnAuditFailure(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte(fixturePassword), bcrypt.MinCost)
	p := &memoryCredentials{account: AccountRecord{ID: "u", Email: "owner@example.test", PasswordHash: string(hash), Status: "active", VerifiedAt: timeRef()}, auditError: errors.New("audit down")}
	s := credentialPortService(p)
	_, raw, err := s.Login(context.Background(), Merchant, "OWNER@example.test", fixturePassword, "", "client")
	if !errors.Is(err, p.auditError) || raw != "" || p.sessions != 0 {
		t.Fatalf("partial login: sessions=%d raw=%q err=%v", p.sessions, raw, err)
	}
}
func TestCredentialPortDisabledLoginHasNoSession(t *testing.T) {
	hash, _ := bcrypt.GenerateFromPassword([]byte(fixturePassword), bcrypt.MinCost)
	p := &memoryCredentials{account: AccountRecord{ID: "u", PasswordHash: string(hash), Status: "disabled", VerifiedAt: timeRef()}}
	s := credentialPortService(p)
	_, _, err := s.Login(context.Background(), Merchant, "owner@example.test", fixturePassword, "", "client")
	if !errors.Is(err, ErrUnauthenticated) || p.sessions != 0 {
		t.Fatalf("disabled login: %v %d", err, p.sessions)
	}
}
func credentialPortService(p *memoryCredentials) *Service {
	return &Service{cfg: Config{Now: func() time.Time { return *timeRef() }, Store: p, Transact: func(ctx context.Context, fn func(Store) error) error {
		working := *p
		err := fn(&working)
		if err == nil {
			*p = working
		}
		return err
	}}}
}

type memoryCredentials struct {
	Store
	account    AccountRecord
	sessions   int
	auditError error
}

func (p *memoryCredentials) ReadAccount(context.Context, Domain, string, string, bool) (AccountRecord, error) {
	return p.account, nil
}
func (p *memoryCredentials) IncrementBudget(context.Context, Domain, string, time.Time, time.Time) (int, error) {
	return 1, nil
}
func (p *memoryCredentials) ClearBudget(context.Context, Domain, string, string) error { return nil }
func (p *memoryCredentials) CreateSession(context.Context, Domain, string, string, int64, time.Time, time.Time) error {
	p.sessions++
	return nil
}
func (p *memoryCredentials) AppendAudit(context.Context, AuditRecord) error { return p.auditError }
