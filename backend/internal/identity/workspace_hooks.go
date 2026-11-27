package identity

import (
	"context"
	"crypto/rand"
	"saasforge.local/backend/internal/identity/facts"
	"saasforge.local/backend/internal/kernel"
	"saasforge.local/backend/internal/workspace"
	"encoding/json"
	"net/url"
	"time"
)

// WorkspaceService preserves the configured factory and binds the complete
// private session. The returned capability rechecks it on each operation.
func (s *Service) WorkspaceService(session Session) *workspace.Service {
	return s.cfg.Workspace(session, s.cfg.Store)
}

// NewWorkspaceService binds semantic workspace persistence to private identity
// checks. The configured runner alone owns transaction lifecycle.
func (s *Service) NewWorkspaceService(session Session) *workspace.Service {
	return workspace.New(s.workspaceBoundary(session, s.cfg.Store), workspace.Hooks{
		DeliveryError: ErrDelivery,
		Transact: func(ctx context.Context, fn func(workspace.Session) error) error {
			return s.transact(ctx, func(tx Store) error { return fn(s.workspaceBoundary(session, tx)) })
		},
		AdminRead: func(ctx context.Context, actor kernel.Actor, perm string) error {
			if actor.UserID != session.UserID || actor.Domain != session.IdentityDomain {
				return ErrForbidden
			}
			return s.consoleReader(ctx, session, perm)
		},
		AdminWrite: func(ctx context.Context, actor kernel.Actor, perm string, fn func(workspace.Session, string) error) error {
			if actor.UserID != session.UserID || actor.Domain != session.IdentityDomain {
				return ErrForbidden
			}
			return s.AdminWrite(ctx, session, perm, nil, func(tx Store, op AccountRecord) error { return fn(s.workspaceBoundary(session, tx), op.ID) })
		},
		Sign: s.signature, NormalizeEmail: normalizedEmail, HasSender: s.cfg.Sender != nil, Now: s.cfg.Now,
	})
}
func (s *Service) EnqueueWorkspaceInvite(ctx context.Context, tx Store, email, name, role string, now, expires time.Time, id, token string) error {
	label := map[string]string{"owner": "所有者", "admin": "管理员", "member": "成员"}[role]
	message := Message{To: email, Subject: "店映 AI 空间邀请", Text: "你受邀以" + label + "身份加入工作空间「" + name + "」。邀请七天有效；已有账号请登录后接受，首次使用请受邀注册。\n" + s.Origin(Merchant) + "/join?token=" + url.QueryEscape(token)}
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	jobID := NewID()
	nonce := make([]byte, s.cipher.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	encrypted := s.cipher.Seal(nonce, nonce, data, []byte("identity-mail:merchant:"+jobID))
	return tx.EnqueueMail(ctx, MailRecord{ID: jobID, Domain: Merchant, TokenDigest: digest(token), EncryptedMessage: encrypted, CreatedAt: now, ExpiresAt: expires, Kind: "registration_invitation", InvitationID: id})
}

type workspaceBoundary struct {
	facts.WorkspaceData
	owner   *Service
	session Session
	store   Store
}

func (s *Service) workspaceBoundary(session Session, store Store) *workspaceBoundary {
	return &workspaceBoundary{WorkspaceData: store.WorkspaceData(), owner: s.Bind(store), session: session, store: store}
}
func (b *workspaceBoundary) matches(actor kernel.Actor) bool {
	return actor.UserID == b.session.UserID && actor.Domain == b.session.IdentityDomain
}
func (b *workspaceBoundary) Verify(ctx context.Context, actor kernel.Actor, lock bool) (workspace.Account, error) {
	if !b.matches(actor) {
		return workspace.Account{}, ErrForbidden
	}
	u, err := b.owner.VerifyMerchant(ctx, b.session, lock)
	return workspace.Account{ID: u.ID, Email: u.Email}, err
}
func (b *workspaceBoundary) Fresh(ctx context.Context, actor kernel.Actor) error {
	if !b.matches(actor) {
		return ErrForbidden
	}
	return b.owner.VerifyMerchantFresh(ctx, b.session)
}
func (b *workspaceBoundary) LockUsers(ctx context.Context, actor kernel.Actor, target string) error {
	if !b.matches(actor) {
		return ErrForbidden
	}
	return b.owner.LockMerchantUsers(ctx, b.session, target)
}
func (b *workspaceBoundary) EmailLock(ctx context.Context, email string) error {
	return b.store.LockRegistrationEmail(ctx, b.owner.signature("registration-email:"+email))
}
func (b *workspaceBoundary) Audit(ctx context.Context, e workspace.AuditEntry) error {
	return b.store.AppendAudit(ctx, AuditRecord{ID: NewID(), Domain: Merchant, ActorID: e.ActorID, WorkspaceID: e.WorkspaceID, TargetID: e.TargetID, Action: e.Action, Details: workspaceAuditDetails(e.Details)})
}
func (b *workspaceBoundary) SetDefault(ctx context.Context, uid, wid string, onlyEmpty bool) error {
	return b.store.SetDefaultWorkspace(ctx, uid, wid, onlyEmpty)
}
func (b *workspaceBoundary) SwitchDefault(ctx context.Context, uid, old string, next *string) error {
	return b.store.SwitchDefaultWorkspace(ctx, uid, old, next)
}
func (b *workspaceBoundary) EnqueueInvite(ctx context.Context, email, name, role string, now, expires time.Time, id, token string) error {
	return b.owner.EnqueueWorkspaceInvite(ctx, b.store, email, name, role, now, expires, id, token)
}
func (b *workspaceBoundary) AdminAudit(ctx context.Context, actor, target, wid, action string, details map[string]any) error {
	return consoleAudit(ctx, b.store, actor, target, wid, action, details)
}

var _ workspace.Session = (*workspaceBoundary)(nil)

func workspaceAuditDetails(details map[string]string) map[string]any {
	if details == nil {
		return nil
	}
	out := map[string]any{}
	for key, value := range details {
		out[key] = value
	}
	return out
}
