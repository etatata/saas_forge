package identity

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"testing"
	"time"
)

func TestEmailPortDoesNotDiscloseMissingAccount(t *testing.T) {
	p := &emailMemory{missing: true}
	s := emailPortService(p)
	if err := s.RequestEmail(context.Background(), Merchant, "missing@example.test", "reset_password"); err != nil {
		t.Fatal(err)
	}
	if p.challenges != 0 || p.outbox != 0 {
		t.Fatal("missing account queued mail")
	}
}
func TestEmailPortOutboxFailureRollsBackChallenge(t *testing.T) {
	p := &emailMemory{outboxError: errors.New("outbox unavailable")}
	s := emailPortService(p)
	err := s.RequestEmail(context.Background(), Merchant, "owner@example.test", "reset_password")
	if !errors.Is(err, p.outboxError) || p.challenges != 0 || p.outbox != 0 {
		t.Fatalf("partial email: %v %+v", err, p)
	}
}
func emailPortService(p *emailMemory) *Service {
	block, _ := aes.NewCipher(make([]byte, 32))
	aead, _ := cipher.NewGCM(block)
	return &Service{cipher: aead, cfg: Config{Sender: portSender{}, Now: func() time.Time { return *timeRef() }, Store: p, Transact: func(ctx context.Context, fn func(Store) error) error {
		working := *p
		err := fn(&working)
		if err == nil {
			*p = working
		}
		return err
	}}}
}

type portSender struct{}

func (portSender) Send(context.Context, Message) error { return nil }

type emailMemory struct {
	Store
	missing            bool
	challenges, outbox int
	outboxError        error
}

func (p *emailMemory) IncrementBudget(context.Context, Domain, string, time.Time, time.Time) (int, error) {
	return 1, nil
}
func (p *emailMemory) ReadAccount(context.Context, Domain, string, string, bool) (AccountRecord, error) {
	if p.missing {
		return AccountRecord{}, ErrNotFound
	}
	return AccountRecord{ID: "u", Email: "owner@example.test", Status: "active", VerifiedAt: timeRef()}, nil
}
func (p *emailMemory) InvalidateChallenges(context.Context, Domain, string, string, time.Time) error {
	return nil
}
func (p *emailMemory) InsertChallenge(context.Context, Domain, ChallengeRecord) error {
	p.challenges++
	return nil
}
func (p *emailMemory) EnqueueMail(context.Context, MailRecord) error {
	if p.outboxError != nil {
		return p.outboxError
	}
	p.outbox++
	return nil
}
