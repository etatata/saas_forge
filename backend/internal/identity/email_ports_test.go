package identity

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestEmailPortDoesNotDiscloseMissingAccount(t *testing.T) {
	p := &emailMemory{missing: true}
	s := emailPortService(p)
	if err := s.RequestEmail(context.Background(), User, "missing@example.test", "reset_password"); err != nil {
		t.Fatal(err)
	}
	if p.challenges != 0 || p.outbox != 0 {
		t.Fatal("missing account queued mail")
	}
}
func TestEmailPortOutboxFailureRollsBackChallenge(t *testing.T) {
	p := &emailMemory{outboxError: errors.New("outbox unavailable")}
	s := emailPortService(p)
	err := s.RequestEmail(context.Background(), User, "owner@example.test", "reset_password")
	if !errors.Is(err, p.outboxError) || p.challenges != 0 || p.outbox != 0 {
		t.Fatalf("partial email: %v %+v", err, p)
	}
}

func TestAdminEmailLinksUseDefaultChineseLocale(t *testing.T) {
	p := &emailMemory{}
	s := emailPortService(p)
	ctx := context.Background()
	if err := s.RequestEmail(ctx, Admin, "owner@example.test", "reset_password"); err != nil {
		t.Fatal(err)
	}
	message := decryptMailMessage(t, s, p.mail)
	if !strings.Contains(message.Text, "https://admin.test/zh-CN/admin/reset-password?token=") {
		t.Fatalf("admin reset link = %q", message.Text)
	}

	p.account = AccountRecord{ID: "u", Email: "owner@example.test", Status: "pending"}
	if err := s.queueEmailTx(ctx, p, Admin, "u", "activate_admin"); err != nil {
		t.Fatal(err)
	}
	message = decryptMailMessage(t, s, p.mail)
	if !strings.Contains(message.Text, "https://admin.test/zh-CN/admin/activate?token=") {
		t.Fatalf("admin activation link = %q", message.Text)
	}
}

func decryptMailMessage(t *testing.T, s *Service, record MailRecord) Message {
	t.Helper()
	nonceSize := s.cipher.NonceSize()
	plain, err := s.cipher.Open(nil, record.EncryptedMessage[:nonceSize], record.EncryptedMessage[nonceSize:], []byte("identity-mail:"+string(record.Domain)+":"+record.ID))
	if err != nil {
		t.Fatal(err)
	}
	var message Message
	if err := json.Unmarshal(plain, &message); err != nil {
		t.Fatal(err)
	}
	return message
}
func emailPortService(p *emailMemory) *Service {
	block, _ := aes.NewCipher(make([]byte, 32))
	aead, _ := cipher.NewGCM(block)
	return &Service{cipher: aead, cfg: Config{Sender: portSender{}, UserOrigin: "https://user.test", AdminOrigin: "https://admin.test", Now: func() time.Time { return *timeRef() }, Store: p, Transact: func(ctx context.Context, fn func(Store) error) error {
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
	account            AccountRecord
	mail               MailRecord
}

func (p *emailMemory) IncrementBudget(context.Context, Domain, string, time.Time, time.Time) (int, error) {
	return 1, nil
}
func (p *emailMemory) ReadAccount(context.Context, Domain, string, string, bool) (AccountRecord, error) {
	if p.missing {
		return AccountRecord{}, ErrNotFound
	}
	if p.account.ID != "" {
		return p.account, nil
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
func (p *emailMemory) EnqueueMail(_ context.Context, record MailRecord) error {
	if p.outboxError != nil {
		return p.outboxError
	}
	p.mail = record
	p.outbox++
	return nil
}
