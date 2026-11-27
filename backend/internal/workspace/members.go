package workspace

import (
	"context"

	"saasforge.local/backend/internal/kernel"
	"errors"
	"strings"

	"unicode/utf8"
)

func (s *Service) ListTeamMembers(ctx context.Context, session kernel.Actor, wid, search, cursor string, limit int) (TeamMembersPage, error) {
	if _, err := s.workspaceUser(ctx, s.reader, session, false); err != nil {
		return TeamMembersPage{}, err
	}
	if _, _, err := s.teamWorkspace(ctx, s.reader, session.UserID, wid, false); err != nil {
		return TeamMembersPage{}, err
	}
	search = strings.TrimSpace(search)
	if limit < 1 || limit > 100 || utf8.RuneCountInString(search) > 100 {
		return TeamMembersPage{}, ErrInvalid
	}
	scope := "team-members:" + session.UserID + ":" + wid + ":" + search
	last, err := s.teamCursor(scope, cursor)
	if err != nil {
		return TeamMembersPage{}, err
	}
	items, err := s.reader.ListMembers(ctx, wid, search, last, limit)
	if err != nil {
		return TeamMembersPage{}, err
	}
	page := TeamMembersPage{Items: items}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		page.PageInfo.NextCursor = s.nextTeamCursor(scope, page.Items[limit-1].UserID)
	}
	return page, nil
}
func (s *Service) UpdateWorkspaceMember(ctx context.Context, session kernel.Actor, wid, target, role, revision string) (TeamMember, error) {
	if !validTeamRole(role) || !validRevision(revision) {
		return TeamMember{}, ErrInvalid
	}
	var result TeamMember
	err := s.hooks.Transact(ctx, func(tx Session) error {
		if err := s.lockTeamUsers(ctx, tx, session, target); err != nil {
			return err
		}
		_, actorRole, err := s.teamWorkspace(ctx, tx, session.UserID, wid, true)
		if err != nil {
			return err
		}
		current, err := tx.MemberDetails(ctx, wid, target)
		if errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !grantsRole(actorRole, role) || !grantsRole(actorRole, current.Role) {
			return ErrForbidden
		}
		if err := s.teamFresh(ctx, tx, session); err != nil {
			return err
		}
		if current.Revision != revision {
			return ErrConflict
		}
		if current.Role == role {
			result = current
			return nil
		}
		if current.Role == "owner" && role != "owner" {
			var count int
			if err := tx.OwnerCount(ctx, wid, &count); err != nil {
				return err
			}
			if count <= 1 {
				return ErrLastOwner
			}
		}
		if err := tx.ChangeMemberRole(ctx, role, wid, target); err != nil {
			return err
		}
		if err := tx.AdvanceSpace(ctx, wid); err != nil {
			return err
		}
		if err := s.teamAudit(ctx, tx, session.UserID, wid, target, "member_role_changed", map[string]string{"beforeRole": current.Role, "afterRole": role}); err != nil {
			return err
		}
		current.Role = role
		var next string
		if err := tx.MemberRevision(ctx, wid, target, &next); err != nil {
			return err
		}
		current.Revision = next
		result = current
		return nil
	})
	return result, err
}
func (s *Service) RemoveWorkspaceMember(ctx context.Context, session kernel.Actor, wid, target, revision string) error {
	if !validRevision(revision) {
		return ErrInvalid
	}
	return s.hooks.Transact(ctx, func(tx Session) error {
		if err := s.lockTeamUsers(ctx, tx, session, target); err != nil {
			return err
		}
		_, actorRole, err := s.teamWorkspace(ctx, tx, session.UserID, wid, true)
		if err != nil {
			return err
		}
		var role, currentRevision string
		err = tx.MemberRoleRevision(ctx, wid, target, &role, &currentRevision)
		if errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !grantsRole(actorRole, role) {
			return ErrForbidden
		}
		if err := s.teamFresh(ctx, tx, session); err != nil {
			return err
		}
		if currentRevision != revision {
			return ErrConflict
		}
		if role == "owner" {
			var count int
			if err := tx.OwnerCount(ctx, wid, &count); err != nil {
				return err
			}
			if count <= 1 {
				return ErrLastOwner
			}
		}
		var next *string
		if err := tx.AlternateSpace(ctx, target, wid, &next); err != nil {
			return err
		}
		var nextID *string
		if next != nil {
			nextID = next
		}
		if err := tx.SwitchDefault(ctx, target, wid, nextID); err != nil {
			return err
		}
		if err := tx.DeleteMember(ctx, wid, target); err != nil {
			return err
		}
		if err := tx.AdvanceSpace(ctx, wid); err != nil {
			return err
		}
		return s.teamAudit(ctx, tx, session.UserID, wid, target, "member_removed", map[string]string{"beforeRole": role})
	})
}
