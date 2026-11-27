package workspace

import (
	"context"

	"saasforge.local/backend/internal/kernel"
	"encoding/json"
	"errors"
	"time"
)

func (s *Service) IssueWorkspaceInvite(ctx context.Context, session kernel.Actor, wid, email, role, key string) (RegistrationInvitation, error) {
	email, err := s.hooks.NormalizeEmail(email)
	if err != nil || !validTeamRole(role) || !validMutationKey(key) {
		return RegistrationInvitation{}, ErrInvalid
	}
	payload, _ := json.Marshal([]string{email, role})
	var result RegistrationInvitation
	err = s.hooks.Transact(ctx, func(tx Session) error {
		if err := s.registrationEmailLock(ctx, tx, email); err != nil {
			return err
		}
		u, err := s.workspaceUser(ctx, tx, session, true)
		if err != nil {
			return err
		}
		name, actorRole, err := s.teamWorkspace(ctx, tx, u.id, wid, true)
		if err != nil {
			return err
		}
		if !grantsRole(actorRole, role) {
			return ErrForbidden
		}
		if err := s.teamFresh(ctx, tx, session); err != nil {
			return err
		}
		if !s.hooks.HasSender {
			if s.hooks.DeliveryError != nil {
				return s.hooks.DeliveryError
			}
			return ErrInvalid
		}
		var savedHash string
		err = tx.InvitationReceipt(ctx, wid, u.id, key, &result.ID, &result.ExpiresAt, &savedHash)
		if err == nil {
			if savedHash != digest(string(payload)) {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		var already bool
		if err := tx.HasMemberEmail(ctx, wid, email, &already); err != nil {
			return err
		}
		if already {
			return ErrConflict
		}
		now := s.hooks.Now().UTC().Truncate(time.Microsecond)
		var existingRole, existingIssuer string
		err = tx.ActiveInvitation(ctx, wid, email, now, &result.ID, &result.ExpiresAt, &existingRole, &existingIssuer)
		if err == nil {
			valid, e := s.InviterAllows(ctx, tx, existingIssuer, wid, existingRole)
			if e != nil {
				return e
			}
			if !valid {
				if !grantsRole(actorRole, existingRole) {
					return ErrForbidden
				}
				if e := tx.RevokeReplacedInvitation(ctx, now, result.ID); e != nil {
					return e
				}
				if e := s.teamAudit(ctx, tx, u.id, wid, result.ID, "workspace_invitation_replaced", map[string]string{"beforeRole": existingRole, "afterRole": role, "reason": "issuer_permission_changed"}); e != nil {
					return e
				}
				err = ErrNotFound
			} else if existingRole != role {
				return ErrConflict
			}
		}
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if errors.Is(err, ErrNotFound) {
			if err := tx.RevokePriorInvitations(ctx, now, wid, email); err != nil {
				return err
			}
			id, token := NewID(), newToken()
			expires := now.Add(7 * 24 * time.Hour)
			if err := tx.InsertInvitation(ctx, id, email, digest(token), "merchant:"+u.id, now, expires, wid, u.id, role); err != nil {
				return err
			}
			if err := tx.EnqueueInvite(ctx, email, name, role, now, expires, id, token); err != nil {
				return err
			}
			if err := s.teamAudit(ctx, tx, u.id, wid, id, "workspace_invitation_issued", map[string]string{"role": role}); err != nil {
				return err
			}
			result = RegistrationInvitation{ID: id, ExpiresAt: expires}
		}
		err = tx.SaveInvitationReceipt(ctx, wid, u.id, key, digest(string(payload)), result.ID)
		return err
	})
	result.ExpiresAt = result.ExpiresAt.UTC()
	return result, err
}
func (s *Service) RevokeWorkspaceInvite(ctx context.Context, session kernel.Actor, wid, id string) error {
	var email string
	if err := s.reader.InvitationEmail(ctx, id, wid, &email); errors.Is(err, ErrNotFound) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	return s.hooks.Transact(ctx, func(tx Session) error {
		if err := s.registrationEmailLock(ctx, tx, email); err != nil {
			return err
		}
		u, err := s.workspaceUser(ctx, tx, session, true)
		if err != nil {
			return err
		}
		_, actorRole, err := s.teamWorkspace(ctx, tx, u.id, wid, true)
		if err != nil {
			return err
		}
		var role string
		var acceptedAt, revoked *time.Time
		if err := tx.LockInvitationRevocation(ctx, id, wid, &role, &acceptedAt, &revoked); err != nil {
			return err
		}
		if !grantsRole(actorRole, role) {
			return ErrForbidden
		}
		if err := s.teamFresh(ctx, tx, session); err != nil {
			return err
		}
		if acceptedAt != nil {
			return ErrConflict
		}
		if revoked != nil {
			return nil
		}
		if err := tx.RevokeInvitation(ctx, s.hooks.Now(), id); err != nil {
			return err
		}
		return s.teamAudit(ctx, tx, u.id, wid, id, "workspace_invitation_revoked", map[string]string{"role": role})
	})
}
func (s *Service) PreviewWorkspaceInvite(ctx context.Context, token string) (WorkspaceInvitationPreview, error) {
	if len(token) < 32 || len(token) > 128 {
		return WorkspaceInvitationPreview{}, ErrInvalid
	}
	var result WorkspaceInvitationPreview
	var issuer string
	err := s.reader.InvitationPreview(ctx, digest(token), s.hooks.Now(), &result.WorkspaceID, &result.WorkspaceName, &result.Email, &result.Role, &result.ExpiresAt, &issuer)
	if errors.Is(err, ErrNotFound) {
		return result, ErrInvalid
	}
	if err != nil {
		return result, err
	}
	valid, err := s.InviterAllows(ctx, s.reader, issuer, result.WorkspaceID, result.Role)
	if err != nil {
		return result, err
	}
	if !valid {
		return result, ErrInvalid
	}
	result.ExpiresAt = result.ExpiresAt.UTC()
	return result, nil
}
func (s *Service) AcceptWorkspaceInvite(ctx context.Context, session kernel.Actor, token, key string) (WorkspaceEntry, error) {
	if session.Domain != Merchant {
		return WorkspaceEntry{}, ErrForbidden
	}
	if len(token) < 32 || len(token) > 128 || !validMutationKey(key) {
		return WorkspaceEntry{}, ErrInvalid
	}
	var id, email, wid string
	if err := s.reader.InvitationTarget(ctx, digest(token), &id, &email, &wid); errors.Is(err, ErrNotFound) {
		return WorkspaceEntry{}, ErrInvalid
	} else if err != nil {
		return WorkspaceEntry{}, err
	}
	err := s.hooks.Transact(ctx, func(tx Session) error {
		if err := s.registrationEmailLock(ctx, tx, email); err != nil {
			return err
		}
		u, err := s.workspaceUser(ctx, tx, session, true)
		if err != nil {
			return err
		}
		if u.email != email {
			return ErrForbidden
		}
		var spaceID string
		if err := tx.LockSpaceForAcceptance(ctx, wid, &spaceID); errors.Is(err, ErrNotFound) {
			return ErrInvalid
		} else if err != nil {
			return err
		}
		var role, issuer string
		var accepted *string
		err = tx.LockInvitationAcceptance(ctx, id, email, digest(token), s.hooks.Now(), &role, &issuer, &accepted)
		if errors.Is(err, ErrNotFound) {
			return ErrInvalid
		}
		if err != nil {
			return err
		}
		var exists bool
		if err := tx.HasAcceptedMember(ctx, wid, u.id, &exists); err != nil {
			return err
		}
		if accepted != nil {
			if *accepted != u.id {
				return ErrForbidden
			}
			if !exists {
				return ErrInvalid
			}
			return nil
		}
		valid, err := s.InviterAllows(ctx, tx, issuer, wid, role)
		if err != nil {
			return err
		}
		if !valid {
			return ErrInvalid
		}
		if exists {
			return ErrConflict
		}
		if err := tx.InsertMember(ctx, wid, u.id, role); err != nil {
			return err
		}
		if err := tx.SetDefault(ctx, u.id, wid, true); err != nil {
			return err
		}
		if err := tx.AdvanceSpace(ctx, wid); err != nil {
			return err
		}
		if err := tx.AcceptInvitation(ctx, s.hooks.Now(), u.id, wid, s.signature("team-accept:"+id+":"+u.id), key, id); err != nil {
			return err
		}
		return s.teamAudit(ctx, tx, u.id, wid, id, "workspace_invitation_accepted", map[string]string{"role": role})
	})
	if err != nil {
		return WorkspaceEntry{}, err
	}
	return WorkspaceEntry{WorkspaceID: wid}, nil
}
func (s *Service) ListTeamInvitations(ctx context.Context, session kernel.Actor, wid, cursor string, limit int) (TeamInvitationsPage, error) {
	if _, err := s.workspaceUser(ctx, s.reader, session, false); err != nil {
		return TeamInvitationsPage{}, err
	}
	_, actorRole, err := s.teamWorkspace(ctx, s.reader, session.UserID, wid, false)
	if err != nil {
		return TeamInvitationsPage{}, err
	}
	if actorRole != "owner" && actorRole != "admin" {
		return TeamInvitationsPage{}, ErrForbidden
	}
	if limit < 1 || limit > 100 {
		return TeamInvitationsPage{}, ErrInvalid
	}
	scope := "team-invitations:" + session.UserID + ":" + wid
	last, err := s.teamCursor(scope, cursor)
	if err != nil {
		return TeamInvitationsPage{}, err
	}
	items, issuers, err := s.reader.ListInvitations(ctx, wid, last, limit)
	if err != nil {
		return TeamInvitationsPage{}, err
	}
	page := TeamInvitationsPage{Items: items}
	for i := range page.Items {
		page.Items[i].Status = "pending"
		if !page.Items[i].ExpiresAt.After(s.hooks.Now()) {
			page.Items[i].Status = "expired"
		}
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		issuers = issuers[:limit]
		page.PageInfo.NextCursor = s.nextTeamCursor(scope, page.Items[limit-1].ID)
	}
	for i := range page.Items {
		if page.Items[i].Status == "pending" {
			valid, err := s.InviterAllows(ctx, s.reader, issuers[i], wid, page.Items[i].Role)
			if err != nil {
				return TeamInvitationsPage{}, err
			}
			if !valid {
				page.Items[i].Status = "unavailable"
			}
		}
	}
	return page, nil
}
