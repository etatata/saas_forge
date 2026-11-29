package workspace

import (
	"context"
	"crypto/subtle"

	"encoding/base64"
	"errors"
	"saasforge.local/backend/internal/kernel"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

func (s *Service) EnsureWorkspace(ctx context.Context, session kernel.Actor) (Workspace, error) {
	var result Workspace
	err := s.hooks.Transact(ctx, func(tx Session) error {
		u, err := s.workspaceUser(ctx, tx, session, true)
		if err != nil {
			return err
		}
		result, err = tx.DefaultWorkspace(ctx, u.id)
		if err == nil {
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		result, err = tx.FirstWorkspace(ctx, u.id)
		if errors.Is(err, ErrNotFound) {
			result, err = s.CreateDefaultTx(ctx, tx, u.id)
			return err
		} else if err != nil {
			return err
		}
		err = tx.SetDefault(ctx, u.id, result.ID, false)
		return err
	})
	return workspacePermissions(result), err
}
func (s *Service) GetWorkspace(ctx context.Context, session kernel.Actor, id string) (Workspace, error) {
	if _, err := s.workspaceUser(ctx, s.reader, session, false); err != nil {
		return Workspace{}, err
	}
	result, err := s.reader.WorkspaceForMember(ctx, session.UserID, id)
	if errors.Is(err, ErrNotFound) {
		return Workspace{}, ErrNotFound
	}
	return workspacePermissions(result), err
}

func workspaceName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 80 || strings.ContainsFunc(name, unicode.IsControl) {
		return "", ErrInvalid
	}
	return name, nil
}
func (s *Service) CreateWorkspace(ctx context.Context, session kernel.Actor, name, key string) (WorkspaceCreation, error) {
	name, err := workspaceName(name)
	if err != nil || strings.TrimSpace(key) == "" || len(key) > 128 || strings.ContainsFunc(key, unicode.IsControl) {
		return WorkspaceCreation{}, ErrInvalid
	}
	var result WorkspaceCreation
	err = s.hooks.Transact(ctx, func(tx Session) error {
		u, err := s.workspaceUser(ctx, tx, session, true)
		if err != nil {
			return err
		}
		var hash string
		err = tx.CreationReceipt(ctx, u.id, key, &result.WorkspaceID, &result.Name, &hash)
		if err == nil {
			if hash != digest(name) {
				return ErrConflict
			}
			var member bool
			if err := tx.HasMember(ctx, result.WorkspaceID, u.id, &member); err != nil {
				return err
			}
			if !member {
				return ErrNotFound
			}
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		id := NewID()
		if err := tx.InsertSpace(ctx, id, name); err != nil {
			return err
		}
		if err := tx.InsertOwner(ctx, id, u.id); err != nil {
			return err
		}
		if err := tx.SetDefault(ctx, u.id, id, true); err != nil {
			return err
		}
		if err := tx.SaveCreationReceipt(ctx, u.id, key, digest(name), id, name); err != nil {
			return err
		}
		if err := s.workspaceAudit(ctx, tx, u.id, id, "workspace_created"); err != nil {
			return err
		}
		result = WorkspaceCreation{WorkspaceID: id, Name: name}
		return nil
	})
	return result, err
}
func (s *Service) RenameWorkspace(ctx context.Context, session kernel.Actor, id, name, revision string) (Workspace, error) {
	name, err := workspaceName(name)
	if err != nil {
		return Workspace{}, err
	}
	number, err := strconv.ParseInt(revision, 10, 64)
	if err != nil || number < 0 || strconv.FormatInt(number, 10) != revision {
		return Workspace{}, ErrInvalid
	}
	var result Workspace
	err = s.hooks.Transact(ctx, func(tx Session) error {
		u, err := s.workspaceUser(ctx, tx, session, true)
		if err != nil {
			return err
		}
		// All workspace membership writes use this row before checking/updating roles.
		var current string
		err = tx.LockSpaceRevision(ctx, id, &current)
		if errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var role string
		err = tx.MemberRole(ctx, id, u.id, &role)
		if errors.Is(err, ErrNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if role != "owner" && role != "admin" {
			return ErrForbidden
		}
		if current != revision {
			return ErrConflict
		}

		if err := tx.RenameSpace(ctx, name, id); err != nil {
			return err
		}
		result, err = tx.RenamedWorkspace(ctx, id, u.id)
		if err != nil {
			return err
		}
		return s.renameAudit(ctx, tx, u.id, id)
	})
	return workspacePermissions(result), err
}

func (s *Service) ListWorkspacePage(ctx context.Context, session kernel.Actor, cursor string, limit int) (WorkspacePage, error) {
	if _, err := s.workspaceUser(ctx, s.reader, session, false); err != nil {
		return WorkspacePage{}, err
	}
	if limit < 1 || limit > 100 {
		return WorkspacePage{}, ErrInvalid
	}
	last := ""
	if cursor != "" {
		parts := strings.Split(cursor, ".")
		if len(parts) != 2 || len(cursor) > 256 {
			return WorkspacePage{}, ErrInvalid
		}
		decoded, err := base64.RawURLEncoding.DecodeString(parts[0])
		if err != nil {
			return WorkspacePage{}, ErrInvalid
		}
		last = string(decoded)
		signature := s.signature("workspace-list:" + session.UserID + ":" + last)
		if len(last) != 36 || subtle.ConstantTimeCompare([]byte(parts[1]), []byte(signature)) != 1 {
			return WorkspacePage{}, ErrInvalid
		}
	}
	items, err := s.reader.ListSpaces(ctx, session.UserID, last, limit)
	if err != nil {
		return WorkspacePage{}, err
	}
	for i := range items {
		items[i] = workspacePermissions(items[i])
	}
	page := WorkspacePage{Items: items}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		last = page.Items[limit-1].ID
		next := base64.RawURLEncoding.EncodeToString([]byte(last)) + "." + s.signature("workspace-list:"+session.UserID+":"+last)
		page.PageInfo.NextCursor = &next
	}
	return page, nil
}

func (s *Service) CreateDefaultTx(ctx context.Context, tx Session, uid string) (Workspace, error) {
	id := NewID()
	if err := tx.InsertSpace(ctx, id, "我的空间"); err != nil {
		return Workspace{}, err
	}
	if err := tx.InsertOwner(ctx, id, uid); err != nil {
		return Workspace{}, err
	}
	if err := tx.SetDefault(ctx, uid, id, false); err != nil {
		return Workspace{}, err
	}
	if err := s.workspaceAudit(ctx, tx, uid, id, "workspace_default_created"); err != nil {
		return Workspace{}, err
	}
	return Workspace{ID: id, Name: "我的空间", Role: "owner", Revision: "0", CanConfirmFees: true, MemberCount: 1}, nil
}

func workspacePermissions(w Workspace) Workspace {
	w.CanConfirmFees = w.Role == string(RoleOwner) || w.Role == string(RoleAdmin) || w.Role == string(RoleMember)
	return w
}
