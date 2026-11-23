package identity

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

// Delivery is external I/O and must run after the claim transaction has closed.
func TestMailPortSendsOutsideTransactionAndFinalizesLease(t *testing.T) {
	p := &mailMemory{}
	base := emailPortService(&emailMemory{})
	now := *timeRef()
	data, _ := json.Marshal(Message{To: "owner@example.test", Subject: "test"})
	nonce := make([]byte, base.cipher.NonceSize())
	p.job = MailJob{ID: "job", Domain: Merchant, UserID: "u", TokenDigest: "digest", Data: base.cipher.Seal(nonce, nonce, data, []byte("identity-mail:merchant:job"))}
	base.cfg.Store = p
	base.cfg.Transact = func(ctx context.Context, fn func(Store) error) error {
		p.inTx = true
		defer func() { p.inTx = false }()
		return fn(p)
	}
	base.cfg.Sender = portSenderFunc(func(context.Context, Message) error {
		if p.inTx {
			t.Fatal("delivery inside transaction")
		}
		return nil
	})
	count, err := base.ProcessMailBatch(context.Background())
	if err != nil || count != 1 || p.state != "sent" || !p.delivered {
		t.Fatalf("delivery %d %v %+v at %v", count, err, p, now)
	}
}

type portSenderFunc func(context.Context, Message) error

func (f portSenderFunc) Send(ctx context.Context, m Message) error { return f(ctx, m) }

type mailMemory struct {
	Store
	job                      MailJob
	claimed, inTx, delivered bool
	state                    string
}

func (p *mailMemory) ExpireMail(context.Context, time.Time, int) error { return nil }
func (p *mailMemory) ClaimMail(_ context.Context, _ time.Time, owner string, _ time.Time, _ int) (MailJob, bool, error) {
	if p.claimed {
		return MailJob{}, false, nil
	}
	p.claimed = true
	p.job.Owner = owner
	return p.job, true, nil
}
func (p *mailMemory) ReadChallengeDelivery(context.Context, Domain, string, string, time.Time) (ChallengeDeliveryRecord, error) {
	return ChallengeDeliveryRecord{Status: "active"}, nil
}
func (p *mailMemory) ReadMailLease(context.Context, string) (MailLease, error) {
	return MailLease{Owner: p.job.Owner, Until: timeRef().Add(time.Minute)}, nil
}
func (p *mailMemory) CompleteMail(_ context.Context, _ string, state string, _ time.Time) error {
	p.state = state
	return nil
}
func (p *mailMemory) MarkMailDelivery(_ context.Context, _ Domain, _, _ string, sent bool, _ time.Time) error {
	p.delivered = sent
	return nil
}
