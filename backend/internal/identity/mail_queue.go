package identity

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

func (s *Service) ProcessMailBatch(ctx context.Context) (int, error) {
	if s.cfg.Sender == nil && s.cfg.SenderRegistry == nil {
		return 0, ErrDelivery
	}
	delivered := 0
	var deliveryError error
	for range 20 {
		job := MailJob{Owner: newToken()}
		now := s.cfg.Now().UTC()
		err := s.transactAuth(ctx, func(tx AuthStore) error {
			if err := tx.ExpireMail(ctx, now, 3); err != nil {
				return err
			}
			claimed, found, err := tx.ClaimMail(ctx, now, job.Owner, now.Add(time.Minute), 3)
			if err != nil {
				return err
			}
			if found {
				job = claimed
			}
			return nil
		})
		if err == nil && job.ID == "" {
			break
		}
		if err != nil {
			return delivered, err
		}
		var valid bool
		if job.Kind == "registration_invitation" {
			valid, err = s.registrationInviteDeliverable(ctx, job)
		} else {
			record, readErr := s.authStore().ReadChallengeDelivery(ctx, job.Domain, job.TokenDigest, job.UserID, s.cfg.Now())
			err = readErr
			if errors.Is(err, ErrNotFound) {
				err = nil
			} else if err == nil {
				valid = record.ChallengeVersion == record.UserVersion && (record.Status == "active" || (record.Purpose == "activate_admin" && record.Status == "pending"))
			}
		}
		var message Message
		if err == nil && valid && len(job.Data) >= s.cipher.NonceSize() {
			nonce := job.Data[:s.cipher.NonceSize()]
			var plain []byte
			plain, err = s.cipher.Open(nil, nonce, job.Data[s.cipher.NonceSize():], []byte("identity-mail:"+string(job.Domain)+":"+job.ID))
			if err == nil {
				err = json.Unmarshal(plain, &message)
			}
		} else if err == nil {
			err = ErrInvalid
		}
		if err == nil {
			sender := s.cfg.Sender
			if s.cfg.SenderRegistry != nil {
				_, sender, _, _ = s.cfg.SenderRegistry.Current()
			}
			if sender == nil {
				err = ErrDelivery
			} else {
				err = sender.Send(ctx, message)
			}
		}
		sent := err == nil
		completionCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		completeErr := s.transactAuth(completionCtx, func(tx AuthStore) error {
			lease, leaseErr := tx.ReadMailLease(completionCtx, job.ID)
			if leaseErr != nil {
				return leaseErr
			}
			if lease.Owner != job.Owner || !lease.Until.After(s.cfg.Now()) {
				return ErrInvalid
			}
			state := "sent"
			if !sent {
				state = "pending"
				if errors.Is(err, ErrInvalid) || job.Attempts+1 >= 3 {
					state = "failed"
				}
			}
			if e := tx.CompleteMail(completionCtx, job.ID, state, s.cfg.Now().Add(time.Minute*time.Duration(job.Attempts+1))); e != nil {
				return e
			}
			inviteID := ""
			if job.Kind == "registration_invitation" {
				inviteID = job.InvitationID
			}
			return tx.MarkMailDelivery(completionCtx, job.Domain, job.TokenDigest, inviteID, sent, s.cfg.Now())
		})
		cancel()
		if completeErr != nil {
			return delivered, completeErr
		}
		if sent {
			delivered++
		} else {
			deliveryError = ErrDelivery
		}
	}
	return delivered, deliveryError
}
