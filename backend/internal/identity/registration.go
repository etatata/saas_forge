package identity

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"saasforge.local/backend/internal/workspace"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode"
)

type RegistrationInvitation = workspace.RegistrationInvitation
type RegistrationResult struct {
	UserID             string `json:"userId"`
	WorkspaceID        string `json:"workspaceId"`
	EligibilityEventID string `json:"eligibilityEventId"`
	InitialAllowance   string `json:"initialAllowance"`
}

func (s *Service) registrationEmailLock(ctx context.Context, tx Store, email string) error {
	return tx.LockRegistrationEmail(ctx, s.signature("registration-email:"+email))
}
func (s *Service) IssueRegistrationInvite(ctx context.Context, email string) (RegistrationInvitation, error) {
	if s.cfg.OperatorRef == "" {
		return RegistrationInvitation{}, ErrForbidden
	}
	if s.cfg.Sender == nil {
		return RegistrationInvitation{}, ErrDelivery
	}
	email, err := normalizedEmail(email)
	if err != nil {
		return RegistrationInvitation{}, err
	}
	var result RegistrationInvitation
	err = s.transact(ctx, func(tx Store) error {
		if err := s.registrationEmailLock(ctx, tx, email); err != nil {
			return err
		}
		exists, err := tx.MerchantEmailExists(ctx, email)
		if err != nil {
			return err
		}
		if exists {
			return ErrConflict
		}
		now := s.cfg.Now().UTC().Truncate(time.Microsecond)
		existing, err := tx.ActiveBootstrapInvitation(ctx, email, now)
		result = RegistrationInvitation{ID: existing.ID, ExpiresAt: existing.ExpiresAt}
		if err == nil {
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		if err := tx.RevokeBootstrapInvitations(ctx, email, now); err != nil {
			return err
		}
		id, token := NewID(), newToken()
		expires := now.Add(7 * 24 * time.Hour)
		if err := tx.InsertBootstrapInvitation(ctx, id, email, digest(token), s.cfg.OperatorRef, now, expires); err != nil {
			return err
		}
		message := Message{To: email, Subject: "邀请加入店映 AI", Text: "你收到店映 AI 注册邀请。请在七天内打开链接，显式验证邮箱并设置密码；如非本人需要请忽略。\n" + s.Origin(Merchant) + "/register?token=" + url.QueryEscape(token)}
		jobID := NewID()
		data, err := json.Marshal(message)
		if err != nil {
			return err
		}
		nonce := make([]byte, s.cipher.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			return err
		}
		encrypted := s.cipher.Seal(nonce, nonce, data, []byte("identity-mail:merchant:"+jobID))
		if err := tx.EnqueueMail(ctx, MailRecord{ID: jobID, Domain: Merchant, TokenDigest: digest(token), EncryptedMessage: encrypted, CreatedAt: now, ExpiresAt: expires, Kind: "registration_invitation", InvitationID: id}); err != nil {
			return err
		}
		if err := tx.AppendAudit(ctx, AuditRecord{ID: NewID(), Domain: Merchant, ActorRef: s.cfg.OperatorRef, TargetID: id, Action: "registration_invite_issued"}); err != nil {
			return err
		}
		result = RegistrationInvitation{ID: id, ExpiresAt: expires}
		return nil
	})
	result.ExpiresAt = result.ExpiresAt.UTC()
	return result, err
}
func (s *Service) RevokeRegistrationInvite(ctx context.Context, id string) error {
	if s.cfg.OperatorRef == "" {
		return ErrForbidden
	}
	email, err := s.cfg.Store.BootstrapInvitationEmail(ctx, id)
	if err != nil {
		return err
	}
	return s.transact(ctx, func(tx Store) error {
		if err := s.registrationEmailLock(ctx, tx, email); err != nil {
			return err
		}
		state, err := tx.LockInvitationRevocation(ctx, id)
		if err != nil {
			return err
		}
		if state.AcceptedAt != nil {
			return ErrConflict
		}
		if state.RevokedAt != nil {
			return nil
		}
		if err := tx.RevokeRegistrationInvitation(ctx, id, s.cfg.Now()); err != nil {
			return err
		}
		return tx.AppendAudit(ctx, AuditRecord{ID: NewID(), Domain: Merchant, ActorRef: s.cfg.OperatorRef, TargetID: id, Action: "registration_invite_revoked"})
	})
}
func (s *Service) RegisterInvited(ctx context.Context, email, password, token, key, client string) (RegistrationResult, error) {
	email, err := normalizedEmail(email)
	if err != nil || len(token) < 32 || len(token) > 128 || strings.TrimSpace(key) == "" || len(key) > 128 || strings.ContainsFunc(key, unicode.IsControl) {
		return RegistrationResult{}, ErrInvalid
	}
	if _, err := s.recordBudget(ctx, Merchant, "registration", email, client); err != nil {
		return RegistrationResult{}, err
	}
	invitation, err := s.cfg.Store.FindRegistrationInvitation(ctx, digest(token), email, s.cfg.Now())
	if errors.Is(err, ErrNotFound) {
		return RegistrationResult{}, ErrInvalid
	}
	if err != nil {
		return RegistrationResult{}, err
	}
	id, inviteKind, targetWID := invitation.ID, invitation.Kind, invitation.TargetWorkspaceID
	// Hashing precedes locks; the transaction checks expiry and delivery again.
	hash, err := passwordHash(password)
	if err != nil {
		return RegistrationResult{}, err
	}
	payloadBytes, _ := json.Marshal([]string{email, password})
	mac := s.signature("registration-payload:" + id + ":" + string(payloadBytes))
	var result RegistrationResult
	err = s.transact(ctx, func(tx Store) error {
		if err := s.registrationEmailLock(ctx, tx, email); err != nil {
			return err
		}
		if inviteKind == "workspace" {
			if err := workspace.LockInvitationTarget(ctx, s.workspaceBoundary(Session{}, tx), targetWID); err != nil {
				return err
			}
		}
		accepted, err := tx.LockRegistrationInvitation(ctx, id, email, digest(token), s.cfg.Now())
		issuer, requestedRole := accepted.IssuerID, accepted.Role
		uid, wid, event, previousMAC := accepted.AcceptedUserID, accepted.AcceptedWorkspaceID, accepted.AcceptedEventID, accepted.PayloadMAC
		if errors.Is(err, ErrNotFound) {
			return ErrInvalid
		}
		if err != nil {
			return err
		}
		if uid != nil {
			if subtle.ConstantTimeCompare([]byte(optionalText(previousMAC)), []byte(mac)) != 1 {
				return ErrConflict
			}
			active, err := tx.RegisteredUserActive(ctx, *uid, email)
			if err != nil {
				return err
			}
			if !active {
				return ErrInvalid
			}
			result = RegistrationResult{UserID: *uid, WorkspaceID: optionalText(wid), EligibilityEventID: optionalText(event), InitialAllowance: "not_configured"}
			return nil
		}
		if inviteKind == "workspace" {
			valid, err := s.inviterAllows(ctx, tx, issuer, targetWID, requestedRole)
			if err != nil {
				return err
			}
			if !valid {
				return ErrInvalid
			}
		}
		exists, err := tx.MerchantEmailExists(ctx, email)
		if err != nil {
			return err
		}
		if exists {
			return ErrInvalid
		}
		userID, eventID := NewID(), NewID()
		now := s.cfg.Now().UTC()
		if err := tx.InsertMerchant(ctx, userID, email, hash, now); err != nil {
			return err
		}
		var workspace Workspace
		if inviteKind == "workspace" {
			if err := s.WorkspaceService(Session{}).AddRegisteredMember(ctx, s.workspaceBoundary(Session{}, tx), userID, targetWID, requestedRole, id); err != nil {
				return err
			}
			workspace.ID = targetWID
		} else {
			var err error
			workspace, err = s.createDefaultWorkspaceTx(ctx, tx, userID)
			if err != nil {
				return err
			}
		}
		if err := tx.InsertEligibility(ctx, eventID, userID, workspace.ID, id, now); err != nil {
			return err
		}
		if inviteKind == "workspace" {
			if err := s.WorkspaceService(Session{}).AcceptRegisteredInvitation(ctx, s.workspaceBoundary(Session{}, tx), id, userID, workspace.ID, eventID, mac, key, now); err != nil {
				return err
			}
		} else {
			if err := tx.AcceptBootstrapInvitation(ctx, id, userID, workspace.ID, eventID, mac, key, now); err != nil {
				return err
			}
		}
		if err := tx.AppendAudit(ctx, AuditRecord{ID: NewID(), Domain: Merchant, ActorID: userID, Action: "merchant_registered"}); err != nil {
			return err
		}
		result = RegistrationResult{UserID: userID, WorkspaceID: workspace.ID, EligibilityEventID: eventID, InitialAllowance: "not_configured"}
		return nil
	})
	return result, err
}

func optionalText(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
