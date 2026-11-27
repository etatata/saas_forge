package identity

import (
	"context"
	"saasforge.local/backend/internal/identity/facts"
	"saasforge.local/backend/internal/workspace"
	"errors"
	"strings"
	"unicode/utf8"
)

type MerchantUserSummary = facts.MerchantUserSummary
type MerchantUserPage = facts.MerchantUserPage
type MerchantMembership = facts.MerchantMembership
type MerchantInvitationRecord = facts.MerchantInvitationRecord
type MerchantUserDetail = facts.MerchantUserDetail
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

func merchantSummary(r facts.MerchantUserRecord) MerchantUserSummary {
	r.User.MaskedEmail = maskEmail(r.Email)
	return r.User
}
func (s *Service) ListMerchantUsers(ctx context.Context, session Session, query, cursor string, limit int) (MerchantUserPage, error) {
	if err := s.consoleReader(ctx, session, PermissionMerchantRead); err != nil {
		return MerchantUserPage{}, err
	}
	if limit < 1 || limit > 100 {
		return MerchantUserPage{}, ErrInvalid
	}
	query = strings.TrimSpace(query)
	filter := facts.MerchantFilter{Limit: limit + 1}
	switch {
	case query == "":
	case validUUID(query):
		filter.ID = query
	case strings.Contains(query, "@"):
		email, err := normalizedEmail(query)
		if err != nil {
			return MerchantUserPage{}, ErrInvalid
		}
		query = email
		filter.Email = email
	default:
		return MerchantUserPage{Items: []MerchantUserSummary{}}, nil
	}
	scope := "merchant-users:" + query
	at, last, err := s.decodeCursor(scope, cursor)
	if err != nil {
		return MerchantUserPage{}, err
	}
	filter.Before, filter.Last = at, last
	records, err := s.cfg.Store.ListMerchantUsers(ctx, filter)
	if err != nil {
		return MerchantUserPage{}, err
	}
	page := MerchantUserPage{Items: []MerchantUserSummary{}}
	for _, r := range records {
		page.Items = append(page.Items, merchantSummary(r))
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		tail := page.Items[limit-1]
		page.PageInfo.NextCursor = s.encodeCursor(scope, tail.CreatedAt, tail.ID)
	}
	return page, nil
}

func (s *Service) GetMerchantUser(ctx context.Context, session Session, id string) (MerchantUserDetail, error) {
	if err := s.consoleReader(ctx, session, PermissionMerchantRead); err != nil {
		return MerchantUserDetail{}, err
	}
	if !validUUID(id) {
		return MerchantUserDetail{}, ErrNotFound
	}
	record, err := s.cfg.Store.ReadMerchantUser(ctx, id)
	if err != nil {
		return MerchantUserDetail{}, err
	}
	detail, err := s.cfg.Store.ReadMerchantHistory(ctx, id, record.Email)
	if err != nil {
		return MerchantUserDetail{}, err
	}
	detail.User = merchantSummary(record)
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

func (s *Service) SetMerchantUserStatus(ctx context.Context, session Session, id string, disabled bool, reason string) (MerchantUserSummary, error) {
	reason, err := consoleReason(reason, true)
	if err != nil {
		return MerchantUserSummary{}, err
	}
	var result MerchantUserSummary
	err = s.consoleWrite(ctx, session, PermissionMerchantManage, nil, func(tx Store, op AccountRecord) error {
		if !validUUID(id) {
			return ErrNotFound
		}
		account, err := tx.ReadAccount(ctx, Merchant, "id", id, true)
		status := account.Status
		if errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		next, action := "disabled", "merchant_user_disable"
		if !disabled {
			next, action = "active", "merchant_user_restore"
		}
		if status == next {
			return ErrConflict
		}
		// The status trigger raises security_version, so existing sessions fail on their next request.
		if err := tx.SetAccountStatus(ctx, Merchant, id, next); err != nil {
			return err
		}
		if disabled {
			if err := tx.RevokeUserSessions(ctx, Merchant, id, s.cfg.Now()); err != nil {
				return err
			}
		}
		if err := consoleAudit(ctx, tx, op.ID, id, "", action, map[string]any{"targetDomain": "merchant", "reason": reason, "statusBefore": status, "statusAfter": next}); err != nil {
			return err
		}
		record, readErr := tx.ReadMerchantUser(ctx, id)
		result, err = merchantSummary(record), readErr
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
