package identity

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/url"
	"time"
)

func (s *Service) RequestEmail(ctx context.Context, domain Domain, email, purpose string, client ...string) error {
	if purpose != "verify_email" && purpose != "reset_password" {
		return ErrInvalid
	}
	if err := validateDomain(domain); err != nil {
		return err
	}
	if s.cfg.Sender == nil {
		return ErrDelivery
	}
	email, err := normalizedEmail(email)
	if err != nil {
		return nil
	}
	source := "service"
	if len(client) > 0 {
		source = client[0]
	}
	if _, err := s.recordBudget(ctx, domain, "email:"+purpose, email, source); err != nil {
		return err
	}
	u, err := s.authStore().ReadAccount(ctx, domain, "email", email, false)
	if err == ErrNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	if u.Status != "active" || (purpose == "reset_password" && u.VerifiedAt == nil) || (purpose == "verify_email" && u.VerifiedAt != nil) {
		return nil
	}
	return s.queueEmail(ctx, domain, u.ID, purpose)
}

// A challenge digest and encrypted delivery envelope are committed together.
// HTTP requests never wait for SMTP or keep the raw credential in persistent text.
func (s *Service) queueEmail(ctx context.Context, domain Domain, uid, purpose string) error {
	return s.transactAuth(ctx, func(tx AuthStore) error {
		return s.queueEmailTx(ctx, tx, domain, uid, purpose)
	})
}

func (s *Service) queueEmailTx(ctx context.Context, tx AuthStore, domain Domain, uid, purpose string) error {
	err := validateDomain(domain)
	if err != nil {
		return err
	}
	u, err := tx.ReadAccount(ctx, domain, "id", uid, true)
	if err != nil {
		return err
	}
	activation := purpose == "activate_admin"
	if activation && (domain != Admin || u.Status != "pending") {
		return ErrInvalid
	}
	if !activation && (u.Status != "active" || (purpose == "reset_password" && u.VerifiedAt == nil)) {
		return ErrInvalid
	}
	token := newToken()
	id := NewID()
	now := s.cfg.Now().UTC()
	expires := now.Add(30 * time.Minute)
	route := "/verify-email"
	subject := "验证 SaaSForge 邮箱"
	intro := "请在 30 分钟内打开此链接；如非本人操作请忽略。\n"
	if purpose == "reset_password" {
		route = "/reset-password"
		subject = "重设 SaaSForge 密码"
	}
	if activation {
		expires = now.Add(24 * time.Hour)
		route = "/activate"
		subject = "激活 SaaSForge 运营后台账号"
		intro = "你已被添加为 SaaSForge 运营后台账号。请在 24 小时内打开此链接，设置密码并绑定 MFA 验证器；链接只能使用一次，如非预期请忽略。\n"
	}
	if domain == Admin {
		route = "/admin/zh-CN" + route
	} else {
		route = "/zh-CN" + route
	}
	message := Message{To: u.Email, Subject: subject, Text: intro + s.Origin(domain) + route + "?token=" + url.QueryEscape(token)}
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	nonce := make([]byte, s.cipher.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	encrypted := s.cipher.Seal(nonce, nonce, data, []byte("identity-mail:"+string(domain)+":"+id))
	if err := tx.InvalidateChallenges(ctx, domain, uid, purpose, now); err != nil {
		return err
	}
	if err := tx.InsertChallenge(ctx, domain, ChallengeRecord{TokenDigest: digest(token), UserID: uid, Purpose: purpose, SecurityVersion: u.SecurityVersion, CreatedAt: now, ExpiresAt: expires}); err != nil {
		return err
	}
	return tx.EnqueueMail(ctx, MailRecord{ID: id, Domain: domain, UserID: uid, TokenDigest: digest(token), EncryptedMessage: encrypted, CreatedAt: now, ExpiresAt: expires})
}

func (s *Service) ConsumeEmail(ctx context.Context, domain Domain, purpose, token, password string) error {
	err := validateDomain(domain)
	if err != nil {
		return ErrInvalid
	}
	if (purpose != "verify_email" && purpose != "reset_password") || len(token) < 32 || len(token) > 128 {
		return ErrInvalid
	}
	challenge, err := s.authStore().FindChallenge(ctx, domain, digest(token), purpose, s.cfg.Now(), false)
	uid := challenge.UserID
	if err == ErrNotFound {
		return ErrInvalid
	}
	if err != nil {
		return err
	}
	hash := ""
	if purpose == "reset_password" {
		hash, err = passwordHash(password)
		if err != nil {
			return err
		}
	}
	return s.transactAuth(ctx, func(tx AuthStore) error {
		u, err := tx.ReadAccount(ctx, domain, "id", uid, true)
		if err != nil {
			return err
		}
		if u.Status != "active" || (purpose == "reset_password" && u.VerifiedAt == nil) {
			return ErrInvalid
		}
		challenge, err := tx.FindChallenge(ctx, domain, digest(token), purpose, s.cfg.Now(), true)
		version := challenge.SecurityVersion
		if err == ErrNotFound {
			return ErrInvalid
		}
		if err != nil {
			return err
		}
		if version != u.SecurityVersion {
			return ErrInvalid
		}
		if err := tx.ConsumeChallenge(ctx, domain, digest(token), s.cfg.Now()); err != nil {
			return err
		}
		if purpose == "verify_email" {
			if err := tx.VerifyEmail(ctx, domain, uid, s.cfg.Now()); err != nil {
				return err
			}
		}
		if purpose == "reset_password" {
			if err := tx.SetPassword(ctx, domain, uid, hash); err != nil {
				return err
			}
			if err := tx.RevokeUserSessions(ctx, domain, uid, s.cfg.Now()); err != nil {
				return err
			}
		}
		return tx.AppendAudit(ctx, AuditRecord{ID: NewID(), Domain: domain, ActorID: uid, Action: purpose})
	})
}
