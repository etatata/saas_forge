package workspace

import (
	"context"

	"saasforge.local/backend/internal/kernel"
	"errors"

	"strings"
	"time"
	"unicode/utf8"
)

func (s *Service) ListAdminWorkspaces(ctx context.Context, session kernel.Actor, query, cursor string, limit int) (AdminWorkspacePage, error) {
	if err := s.hooks.AdminRead(ctx, session, PermissionMerchantRead); err != nil {
		return AdminWorkspacePage{}, err
	}
	query = strings.TrimSpace(query)
	if limit < 1 || limit > 100 || utf8.RuneCountInString(query) > 80 {
		return AdminWorkspacePage{}, ErrInvalid
	}
	scope := "workspaces:" + query
	at, last, err := s.decodeAdminCursor(scope, cursor)
	if err != nil {
		return AdminWorkspacePage{}, err
	}
	items, err := s.reader.ListAdminSpaces(ctx, query, validID(query), at, last, limit)
	if err != nil {
		return AdminWorkspacePage{}, err
	}
	page := AdminWorkspacePage{Items: items}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		tail := page.Items[limit-1]
		page.PageInfo.NextCursor = s.encodeAdminCursor(scope, tail.CreatedAt, tail.ID)
	}
	return page, nil
}

func (s *Service) GetAdminWorkspace(ctx context.Context, session kernel.Actor, id string) (AdminWorkspaceDetail, error) {
	if err := s.hooks.AdminRead(ctx, session, PermissionMerchantRead); err != nil {
		return AdminWorkspaceDetail{}, err
	}
	if !validID(id) {
		return AdminWorkspaceDetail{}, ErrNotFound
	}
	var detail AdminWorkspaceDetail
	err := s.hooks.Transact(ctx, func(tx Session) error {
		var err error
		detail, err = s.loadAdminWorkspace(ctx, tx, id)
		return err
	})
	return detail, err
}

func (s *Service) loadAdminWorkspace(ctx context.Context, tx Session, id string) (AdminWorkspaceDetail, error) {
	d := AdminWorkspaceDetail{Members: []AdminWorkspaceMember{}, Usage: []UsageSummaryItem{}}
	var restrictedAt *time.Time
	var reason, by *string
	err := tx.AdminSpaceDetails(ctx, id, &d.ID, &d.Name, &d.CreatedAt, &d.MemberCount, &restrictedAt, &reason, &by)
	if errors.Is(err, ErrNotFound) {
		return d, ErrNotFound
	}
	if err != nil {
		return d, err
	}
	d.CreatedAt = d.CreatedAt.UTC()
	if restrictedAt != nil {
		d.Restriction = &WorkspaceRestriction{RestrictedAt: restrictedAt.UTC(), Reason: optionalString(reason), RestrictedBy: optionalString(by)}
	}
	members, err := tx.AdminMembers(ctx, id)
	if err != nil {
		return d, err
	}
	for _, member := range members {
		member.AdminWorkspaceMember.MaskedEmail = maskEmail(member.Email)
		d.Members = append(d.Members, member.AdminWorkspaceMember)
	}
	d.UsageSince = s.hooks.Now().UTC().Add(-30 * 24 * time.Hour).Truncate(time.Second)
	d.Wallet, d.Usage, err = tx.ReadBalanceAndUsage(ctx, id, d.UsageSince)
	return d, err
}

func (s *Service) SetWorkspaceRestriction(ctx context.Context, session kernel.Actor, id string, restricted bool, reason string) (AdminWorkspaceDetail, error) {
	reason, err := consoleReason(reason, true)
	if err != nil {
		return AdminWorkspaceDetail{}, err
	}
	var result AdminWorkspaceDetail
	err = s.hooks.AdminWrite(ctx, session, PermissionMerchantManage, func(tx Session, operator string) error {
		if !validID(id) {
			return ErrNotFound
		}
		var current bool
		err := tx.LockRestriction(ctx, id, &current)
		if errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if current == restricted {
			return ErrConflict
		}
		action := "workspace_unrestrict"
		if restricted {
			action = "workspace_restrict"
			err = tx.RestrictSpace(ctx, s.hooks.Now(), reason, operator, id)
		} else {
			err = tx.UnrestrictSpace(ctx, id)
		}
		if err != nil {
			return err
		}
		if err := tx.AdminAudit(ctx, operator, id, id, action, map[string]any{"targetDomain": "merchant", "reason": reason, "restrictedBefore": current, "restrictedAfter": restricted}); err != nil {
			return err
		}
		result, err = s.loadAdminWorkspace(ctx, tx, id)
		return err
	})
	return result, err
}
