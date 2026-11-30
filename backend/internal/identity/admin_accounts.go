package identity

import (
	"saasforge.local/backend/internal/identity/facts"
	identityperms "saasforge.local/backend/internal/identity/permissions"
	workspaceperms "saasforge.local/backend/internal/workspace/permissions"

	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
)

const (
	PermissionAdminManage = identityperms.AdminManage
	PermissionUserRead    = workspaceperms.UserRead
	PermissionUserManage  = workspaceperms.UserManage
)

type ConsolePageInfo = facts.ConsolePageInfo
type AdminAccount = facts.AdminAccount
type AdminAccountPage = facts.AdminAccountPage
type AdminAuditEntry = facts.AdminAuditEntry
type AdminAccountDetail = facts.AdminAccountDetail
type AdminActivation = facts.AdminActivation

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func validUUID(id string) bool { return uuidPattern.MatchString(id) }

func consoleReason(reason string, required bool) (string, error) {
	reason = strings.TrimSpace(reason)
	if !utf8.ValidString(reason) || utf8.RuneCountInString(reason) > 200 || strings.ContainsFunc(reason, unicode.IsControl) || (required && reason == "") {
		return "", ErrInvalid
	}
	return reason, nil
}
func (s *Service) catalogPermissions(list []string) ([]string, error) {
	out := []string{}
	for _, p := range list {
		if !s.allowedPermissions[p] || slices.Contains(out, p) {
			return nil, ErrInvalid
		}
		out = append(out, p)
	}
	slices.Sort(out)
	return out, nil
}

func (s *Service) encodeCursor(scope string, at time.Time, id string) *string {
	body := strconv.FormatInt(at.UnixMicro(), 10) + ":" + id
	cursor := base64.RawURLEncoding.EncodeToString([]byte(body)) + "." + s.signature("console-cursor:"+scope+":"+body)
	return &cursor
}
func (s *Service) decodeCursor(scope, cursor string) (time.Time, string, error) {
	if cursor == "" {
		return time.Time{}, "", nil
	}
	parts := strings.Split(cursor, ".")
	if len(parts) != 2 || len(cursor) > 256 {
		return time.Time{}, "", ErrInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || subtle.ConstantTimeCompare([]byte(parts[1]), []byte(s.signature("console-cursor:"+scope+":"+string(raw)))) != 1 {
		return time.Time{}, "", ErrInvalid
	}
	micros, id, ok := strings.Cut(string(raw), ":")
	n, err := strconv.ParseInt(micros, 10, 64)
	if !ok || err != nil || !validUUID(id) {
		return time.Time{}, "", ErrInvalid
	}
	return time.UnixMicro(n).UTC(), id, nil
}

// consoleReader re-reads the operator and its current permissions on every call.
func (s *Service) consoleReader(ctx context.Context, session Session, permission string) error {
	if session.IdentityDomain != Admin {
		return ErrForbidden
	}
	u, err := s.sessionCredentials(ctx, session)
	if err != nil {
		return err
	}
	if !slices.Contains(u.Permissions, permission) {
		return ErrForbidden
	}
	return nil
}

func (s *Service) consoleWrite(ctx context.Context, session Session, permission string, accounts []string, fn func(Store, AccountRecord) error) error {
	return s.AdminWrite(ctx, session, permission, accounts, fn)
}
func lockAdminManagers(ctx context.Context, tx Store, ids []string) error {
	return tx.LockAdminManagers(ctx, ids)
}
func requireAdminManagerRemains(ctx context.Context, tx Store, excluding []string) error {
	n, err := tx.AdminManagerCount(ctx, excluding)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrLastAdminManager
	}
	return nil
}
func consoleAudit(ctx context.Context, tx Store, actor, target, wid, action string, details map[string]any) error {
	return tx.AppendAudit(ctx, AuditRecord{ID: NewID(), Domain: Admin, ActorID: actor, TargetID: target, WorkspaceID: wid, Action: action, Details: details})
}
func loadAdminAccount(ctx context.Context, q Store, id string) (AdminAccount, error) {
	return q.ReadAdminAccount(ctx, id)
}
func (s *Service) directoryStore() facts.AdminDirectoryStore {
	if s.adminStore != nil {
		return s.adminStore
	}
	return s.cfg.Store
}

func (s *Service) ListAdmins(ctx context.Context, session Session, cursor string, limit int) (AdminAccountPage, error) {
	if err := s.consoleReader(ctx, session, PermissionAdminManage); err != nil {
		return AdminAccountPage{}, err
	}
	if limit < 1 || limit > 100 {
		return AdminAccountPage{}, ErrInvalid
	}
	at, last, err := s.decodeCursor("admins", cursor)
	if err != nil {
		return AdminAccountPage{}, err
	}
	items, err := s.directoryStore().ListAdminAccounts(ctx, at, last, limit+1)
	if err != nil {
		return AdminAccountPage{}, err
	}
	page := AdminAccountPage{Items: items}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		tail := page.Items[limit-1]
		page.PageInfo.NextCursor = s.encodeCursor("admins", tail.CreatedAt, tail.ID)
	}
	return page, nil
}

func (s *Service) GetAdmin(ctx context.Context, session Session, id string) (AdminAccountDetail, error) {
	if err := s.consoleReader(ctx, session, PermissionAdminManage); err != nil {
		return AdminAccountDetail{}, err
	}
	if !validUUID(id) {
		return AdminAccountDetail{}, ErrNotFound
	}
	account, err := s.directoryStore().ReadAdminAccount(ctx, id)
	if err != nil {
		return AdminAccountDetail{}, err
	}
	entries, err := s.directoryStore().ReadAdminAudit(ctx, id)
	if err != nil {
		return AdminAccountDetail{}, err
	}
	for i := range entries {
		if entries[i].TargetDomain == "" {
			entries[i].TargetDomain = "admin"
		}
	}
	return AdminAccountDetail{Account: account, Audit: entries}, nil
}

func (s *Service) ProvisionAdminAccount(ctx context.Context, session Session, email string, permissions []string, reason string) (AdminAccount, error) {
	email, err := normalizedEmail(email)
	if err != nil {
		return AdminAccount{}, err
	}
	perms, err := s.catalogPermissions(permissions)
	if err != nil {
		return AdminAccount{}, err
	}
	if reason, err = consoleReason(reason, true); err != nil {
		return AdminAccount{}, err
	}
	unusable, err := bcrypt.GenerateFromPassword([]byte(newToken()), passwordCost)
	if err != nil {
		return AdminAccount{}, err
	}
	var result AdminAccount
	err = s.consoleWrite(ctx, session, PermissionAdminManage, []string{}, func(tx Store, op AccountRecord) error {
		for _, p := range perms {
			if !slices.Contains(op.Permissions, p) {
				return ErrForbidden
			}
		}
		if s.cfg.Sender == nil {
			return ErrDelivery
		}
		exists, err := tx.AdminEmailExists(ctx, email)
		if err != nil {
			return err
		}
		if exists {
			return ErrConflict
		}
		uid := NewID()
		if err := tx.InsertAdmin(ctx, AdminProvisionRecord{ID: uid, Email: email, PasswordHash: string(unusable), Permissions: perms, Status: "pending", ActivationRequired: true, CreatedAt: s.cfg.Now().UTC()}); err != nil {
			return err
		}
		if err := consoleAudit(ctx, tx, op.ID, uid, "", "admin_provision", map[string]any{"reason": reason, "permissionsBefore": []string{}, "permissionsAfter": perms}); err != nil {
			return err
		}
		if err := s.queueEmailTx(ctx, tx, Admin, uid, "activate_admin"); err != nil {
			return err
		}
		result, err = loadAdminAccount(ctx, tx, uid)
		return err
	})
	return result, err
}

func (s *Service) SetAdminPermissions(ctx context.Context, session Session, id string, permissions []string, reason string) (AdminAccount, error) {
	perms, err := s.catalogPermissions(permissions)
	if err != nil {
		return AdminAccount{}, err
	}
	if reason, err = consoleReason(reason, true); err != nil {
		return AdminAccount{}, err
	}
	var result AdminAccount
	err = s.consoleWrite(ctx, session, PermissionAdminManage, []string{id}, func(tx Store, op AccountRecord) error {
		if id == op.ID {
			return ErrSelfChange
		}
		target, err := s.consoleTarget(ctx, tx, id)
		if err != nil {
			return err
		}
		changed := false
		for _, p := range perms {
			if !slices.Contains(target.Permissions, p) {
				changed = true
				if !slices.Contains(op.Permissions, p) {
					return ErrForbidden
				}
			}
		}
		for _, p := range target.Permissions {
			if !slices.Contains(perms, p) {
				changed = true
				if !slices.Contains(op.Permissions, p) {
					return ErrForbidden
				}
				if p == PermissionAdminManage {
					if err := requireAdminManagerRemains(ctx, tx, []string{target.ID}); err != nil {
						return err
					}
				}
			}
		}
		if changed {
			if err := tx.SetAdminPermissions(ctx, target.ID, perms); err != nil {
				return err
			}
			if err := consoleAudit(ctx, tx, op.ID, target.ID, "", "admin_permissions_change", map[string]any{"reason": reason, "permissionsBefore": target.Permissions, "permissionsAfter": perms}); err != nil {
				return err
			}
		}
		result, err = loadAdminAccount(ctx, tx, target.ID)
		return err
	})
	return result, err
}

func (s *Service) consoleTarget(ctx context.Context, tx Store, id string) (AccountRecord, error) {
	if !validUUID(id) {
		return AccountRecord{}, ErrNotFound
	}
	u, err := tx.ReadAccount(ctx, Admin, "id", id, false)
	if errors.Is(err, ErrNotFound) {
		return u, ErrNotFound
	}
	if u.Permissions == nil {
		u.Permissions = []string{}
	}
	return u, err
}

func (s *Service) SetAdminStatus(ctx context.Context, session Session, id string, disabled bool, reason string) (AdminAccount, error) {
	reason, err := consoleReason(reason, true)
	if err != nil {
		return AdminAccount{}, err
	}
	var result AdminAccount
	err = s.consoleWrite(ctx, session, PermissionAdminManage, []string{id}, func(tx Store, op AccountRecord) error {
		if id == op.ID {
			return ErrSelfChange
		}
		target, err := s.consoleTarget(ctx, tx, id)
		if err != nil {
			return err
		}
		next, action := "disabled", "admin_disable"
		if disabled {
			if target.Status == "disabled" {
				return ErrConflict
			}
			if slices.Contains(target.Permissions, PermissionAdminManage) {
				if err := requireAdminManagerRemains(ctx, tx, []string{target.ID}); err != nil {
					return err
				}
			}
		} else {
			if target.Status != "disabled" {
				return ErrConflict
			}
			// Restoring re-enables every permission the account holds.
			for _, p := range target.Permissions {
				if !slices.Contains(op.Permissions, p) {
					return ErrForbidden
				}
			}
			pending, err := tx.AdminActivationRequired(ctx, target.ID)
			if err != nil {
				return err
			}
			next, action = "active", "admin_restore"
			if pending {
				next = "pending"
			}
		}
		now := s.cfg.Now()
		if err := tx.SetAccountStatus(ctx, Admin, target.ID, next); err != nil {
			return err
		}
		if err := tx.RevokeUserSessions(ctx, Admin, target.ID, now); err != nil {
			return err
		}
		if err := tx.InvalidateChallenges(ctx, Admin, target.ID, "", now); err != nil {
			return err
		}
		if err := consoleAudit(ctx, tx, op.ID, target.ID, "", action, map[string]any{"reason": reason, "statusBefore": target.Status, "statusAfter": next}); err != nil {
			return err
		}
		result, err = loadAdminAccount(ctx, tx, target.ID)
		return err
	})
	return result, err
}

func (s *Service) ResendAdminActivation(ctx context.Context, session Session, id, reason string) (AdminAccount, error) {
	reason, err := consoleReason(reason, false)
	if err != nil {
		return AdminAccount{}, err
	}
	var result AdminAccount
	err = s.consoleWrite(ctx, session, PermissionAdminManage, []string{id}, func(tx Store, op AccountRecord) error {
		if id == op.ID {
			return ErrSelfChange
		}
		target, err := s.consoleTarget(ctx, tx, id)
		if err != nil {
			return err
		}
		if target.Status != "pending" {
			return ErrConflict
		}
		if s.cfg.Sender == nil {
			return ErrDelivery
		}
		if err := s.queueEmailTx(ctx, tx, Admin, target.ID, "activate_admin"); err != nil {
			return err
		}
		if err := consoleAudit(ctx, tx, op.ID, target.ID, "", "admin_activation_resend", map[string]any{"reason": reason}); err != nil {
			return err
		}
		result, err = loadAdminAccount(ctx, tx, target.ID)
		return err
	})
	return result, err
}

func (s *Service) activationUser(ctx context.Context, tx AuthStore, token string) (AccountRecord, error) {
	challenge, err := tx.FindChallenge(ctx, Admin, digest(token), "activate_admin", s.cfg.Now(), true)
	uid, version := challenge.UserID, challenge.SecurityVersion
	if errors.Is(err, ErrNotFound) {
		return AccountRecord{}, ErrInvalid
	}
	if err != nil {
		return AccountRecord{}, err
	}
	u, err := tx.ReadAccount(ctx, Admin, "id", uid, true)
	if err != nil {
		return AccountRecord{}, err
	}
	if u.Status != "pending" || u.SecurityVersion != version {
		return AccountRecord{}, ErrInvalid
	}
	return u, nil
}

// StartAdminActivation (re)generates the MFA secret; it is returned only to the
// holder of the emailed link and stored encrypted like operator enrollment.
func (s *Service) StartAdminActivation(ctx context.Context, token string) (AdminActivation, error) {
	if len(token) < 32 || len(token) > 128 {
		return AdminActivation{}, ErrInvalid
	}
	var result AdminActivation
	err := s.transactAuth(ctx, func(tx AuthStore) error {
		u, err := s.activationUser(ctx, tx, token)
		if err != nil {
			return err
		}
		key, err := totp.Generate(totp.GenerateOpts{Issuer: "SaaSForge Admin", AccountName: u.Email})
		if err != nil {
			return err
		}
		nonce := make([]byte, s.cipher.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			return err
		}
		encrypted := s.cipher.Seal(nonce, nonce, []byte(key.Secret()), []byte("admin-mfa:"+u.ID))
		if err := tx.SetMFA(ctx, u.ID, encrypted, -1); err != nil {
			return err
		}
		result = AdminActivation{Email: u.Email, Secret: key.Secret(), URI: key.URL()}
		return nil
	})
	return result, err
}

func (s *Service) CompleteAdminActivation(ctx context.Context, token, password, code, client string) error {
	if len(token) < 32 || len(token) > 128 {
		return ErrInvalid
	}
	hash, err := passwordHash(password)
	if err != nil {
		return err
	}
	email, err := s.authStore().ActivationEmail(ctx, digest(token), s.cfg.Now())
	if errors.Is(err, ErrNotFound) {
		return ErrInvalid
	}
	if err != nil {
		return err
	}
	budget, err := s.recordBudget(ctx, Admin, "activation", email, client)
	if err != nil {
		return err
	}
	return s.transactAuth(ctx, func(tx AuthStore) error {
		u, err := s.activationUser(ctx, tx, token)
		if err != nil {
			return err
		}
		counter, err := s.verifyRecordMFA(u, code)
		if err != nil {
			return err
		}
		now := s.cfg.Now()
		if err := tx.ActivateAdmin(ctx, u.ID, hash, now, counter); err != nil {
			return err
		}
		if err := tx.InvalidateChallenges(ctx, Admin, u.ID, "", now); err != nil {
			return err
		}
		if err := tx.ClearBudget(ctx, Admin, budget.account, budget.source); err != nil {
			return err
		}
		return tx.AppendAudit(ctx, AuditRecord{ID: NewID(), Domain: Admin, ActorID: u.ID, TargetID: u.ID, Action: "admin_activate"})
	})
}
