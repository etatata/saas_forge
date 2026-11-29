package identity

import (
	"context"
	"errors"
	"saasforge.local/backend/internal/identity/facts"
	"saasforge.local/backend/internal/workspace"
	"strings"
	"unicode/utf8"
)

type UserSummary = facts.UserSummary
type UserPage = facts.UserPage
type UserMembership = facts.UserMembership
type UserInvitationRecord = facts.UserInvitationRecord
type UserDetail = facts.UserDetail
type WorkspaceRestriction = workspace.WorkspaceRestriction
type AdminWorkspaceSummary = workspace.AdminWorkspaceSummary
type AdminWorkspacePage = workspace.AdminWorkspacePage
type AdminWorkspaceMember = workspace.AdminWorkspaceMember
type CreditsBalance = workspace.CreditsBalance
type UsageSummaryItem = workspace.UsageSummaryItem
type AdminWorkspaceDetail = workspace.AdminWorkspaceDetail

func maskEmail(email string) string {
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return "***"
	}
	first, _ := utf8.DecodeRuneInString(email)
	return string(first) + "***" + email[at:]
}

func userSummary(r facts.UserRecord) UserSummary {
	r.User.MaskedEmail = maskEmail(r.Email)
	return r.User
}
func (s *Service) ListUsers(ctx context.Context, session Session, query, cursor string, limit int) (UserPage, error) {
	if err := s.consoleReader(ctx, session, PermissionUserRead); err != nil {
		return UserPage{}, err
	}
	if limit < 1 || limit > 100 {
		return UserPage{}, ErrInvalid
	}
	query = strings.TrimSpace(query)
	filter := facts.UserFilter{Limit: limit + 1}
	switch {
	case query == "":
	case validUUID(query):
		filter.ID = query
	case strings.Contains(query, "@"):
		email, err := normalizedEmail(query)
		if err != nil {
			return UserPage{}, ErrInvalid
		}
		query = email
		filter.Email = email
	default:
		return UserPage{Items: []UserSummary{}}, nil
	}
	scope := "users:" + query
	at, last, err := s.decodeCursor(scope, cursor)
	if err != nil {
		return UserPage{}, err
	}
	filter.Before, filter.Last = at, last
	records, err := s.cfg.Store.ListUsers(ctx, filter)
	if err != nil {
		return UserPage{}, err
	}
	page := UserPage{Items: []UserSummary{}}
	for _, r := range records {
		page.Items = append(page.Items, userSummary(r))
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		tail := page.Items[limit-1]
		page.PageInfo.NextCursor = s.encodeCursor(scope, tail.CreatedAt, tail.ID)
	}
	return page, nil
}

func (s *Service) GetUser(ctx context.Context, session Session, id string) (UserDetail, error) {
	if err := s.consoleReader(ctx, session, PermissionUserRead); err != nil {
		return UserDetail{}, err
	}
	if !validUUID(id) {
		return UserDetail{}, ErrNotFound
	}
	record, err := s.cfg.Store.ReadUser(ctx, id)
	if err != nil {
		return UserDetail{}, err
	}
	detail, err := s.cfg.Store.ReadUserHistory(ctx, id, record.Email)
	if err != nil {
		return UserDetail{}, err
	}
	detail.User = userSummary(record)
	for i := range detail.Invitations {
		r := &detail.Invitations[i]
		switch {
		case r.AcceptedAt != nil:
			r.Status = "accepted"
		case r.RevokedAt != nil:
			r.Status = "revoked"
		case !r.ExpiresAt.After(s.cfg.Now()):
			r.Status = "expired"
		default:
			r.Status = "pending"
		}
	}
	return detail, nil
}

func (s *Service) SetUserStatus(ctx context.Context, session Session, id string, disabled bool, reason string) (UserSummary, error) {
	reason, err := consoleReason(reason, true)
	if err != nil {
		return UserSummary{}, err
	}
	var result UserSummary
	err = s.consoleWrite(ctx, session, PermissionUserManage, nil, func(tx Store, op AccountRecord) error {
		if !validUUID(id) {
			return ErrNotFound
		}
		account, err := tx.ReadAccount(ctx, User, "id", id, true)
		status := account.Status
		if errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		next, action := "disabled", "user_disable"
		if !disabled {
			next, action = "active", "user_restore"
		}
		if status == next {
			return ErrConflict
		}
		// The status trigger raises security_version, so existing sessions fail on their next request.
		if err := tx.SetAccountStatus(ctx, User, id, next); err != nil {
			return err
		}
		if disabled {
			if err := tx.RevokeUserSessions(ctx, User, id, s.cfg.Now()); err != nil {
				return err
			}
		}
		if err := consoleAudit(ctx, tx, op.ID, id, "", action, map[string]any{"targetDomain": "user", "reason": reason, "statusBefore": status, "statusAfter": next}); err != nil {
			return err
		}
		record, readErr := tx.ReadUser(ctx, id)
		result, err = userSummary(record), readErr
		return err
	})
	return result, err
}

func (s *Service) ListAdminWorkspaces(ctx context.Context, session Session, query, cursor string, limit int) (AdminWorkspacePage, error) {
	return s.WorkspaceService(session).ListAdminWorkspaces(ctx, workspaceActor(session), query, cursor, limit)
}
func (s *Service) GetAdminWorkspace(ctx context.Context, session Session, id string) (AdminWorkspaceDetail, error) {
	return s.WorkspaceService(session).GetAdminWorkspace(ctx, workspaceActor(session), id)
}
func (s *Service) SetWorkspaceRestriction(ctx context.Context, session Session, id string, restricted bool, reason string) (AdminWorkspaceDetail, error) {
	return s.WorkspaceService(session).SetWorkspaceRestriction(ctx, workspaceActor(session), id, restricted, reason)
}
