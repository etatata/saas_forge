package workspacestore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"saasforge.local/backend/internal/database"
	"saasforge.local/backend/internal/workspace"
)

type CanonicalDB interface {
	database.PgxBeginner
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type WorkspacePreferences interface {
	LockPreference(context.Context, pgx.Tx, string) (string, error)
	SavePreference(context.Context, pgx.Tx, string, string) error
}
type CanonicalStore struct {
	preferences    WorkspacePreferences
	db             CanonicalDB
	inviteDelivery func(context.Context, pgx.Tx, string, string, string, string, string, time.Time) error
}

func NewCanonicalStore(db CanonicalDB, preferences WorkspacePreferences) *CanonicalStore {
	return &CanonicalStore{db: db, preferences: preferences}
}

// SetInvitationDelivery wires the durable notification outbox at the
// composition root. The callback runs in the invitation transaction so a
// receipt cannot commit without its delivery record.
func (s *CanonicalStore) SetInvitationDelivery(delivery func(context.Context, pgx.Tx, string, string, string, string, string, time.Time) error) {
	s.inviteDelivery = delivery
}

func (s *CanonicalStore) query(ctx context.Context, query string, args ...any) (pgx.Rows, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("workspace database is unavailable")
	}
	return s.db.Query(ctx, query, args...)
}

func (s *CanonicalStore) EnsureWorkspace(userID string) (workspace.Workspace, error) {
	return s.selectDefault(userID, "")
}

func (s *CanonicalStore) SetDefaultWorkspace(userID, id string) (workspace.Workspace, error) {
	if id == "" {
		return workspace.Workspace{}, workspace.ErrInvalid
	}
	return s.selectDefault(userID, id)
}

func (s *CanonicalStore) selectDefault(userID, target string) (workspace.Workspace, error) {
	if userID == "" {
		return workspace.Workspace{}, workspace.ErrInvalid
	}
	var result workspace.Workspace
	ctx := context.Background()
	err := database.WithinPgxTx(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		result, err = s.resolveDefaultTx(ctx, tx, userID, target)
		return err
	})
	return result, err
}

// EnsureDefaultWorkspaceTx initializes the verified account in its registration transaction.
func (s *CanonicalStore) EnsureDefaultWorkspaceTx(ctx context.Context, tx pgx.Tx, userID string) error {
	_, err := s.resolveDefaultTx(ctx, tx, userID, "")
	return err
}

func findPreferredWorkspace(ctx context.Context, tx pgx.Tx, userID, saved string) (workspace.Workspace, error) {
	var result workspace.Workspace
	err := tx.QueryRow(ctx, canonicalWorkspaceQuery+` WHERE wm.user_id=$1
        ORDER BY (w.id::text=$2) DESC, w.created_at, w.id LIMIT 1 FOR SHARE OF wm`, userID, saved).Scan(workspaceScanArgs(&result)...)
	return result, err
}

// Membership mutations already hold the user's preference lock. With no
// remaining memberships, leave initialization to the next authenticated ensure.
func (s *CanonicalStore) syncMembershipPreference(ctx context.Context, tx pgx.Tx, userID, saved string) error {
	next, err := findPreferredWorkspace(ctx, tx, userID, saved)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if next.ID == saved {
		return nil
	}
	return s.preferences.SavePreference(ctx, tx, userID, next.ID)
}

func (s *CanonicalStore) resolveDefaultTx(ctx context.Context, tx pgx.Tx, userID, target string) (workspace.Workspace, error) {
	var result workspace.Workspace
	saved, err := s.preferences.LockPreference(ctx, tx, userID)
	if err != nil {
		return result, err
	}
	if target != "" {
		err = tx.QueryRow(ctx, canonicalWorkspaceQuery+" WHERE wm.user_id=$1 AND w.id=$2::uuid FOR SHARE OF wm", userID, target).Scan(workspaceScanArgs(&result)...)
		if errors.Is(err, pgx.ErrNoRows) {
			return result, workspace.ErrNotFound
		}
	} else {
		result, err = findPreferredWorkspace(ctx, tx, userID, saved)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `INSERT INTO workspaces(name,slug) VALUES ('我的空间',gen_random_uuid()::text)
                RETURNING id::text, name, revision::text`).Scan(&result.ID, &result.Name, &result.Revision)
			if err != nil {
				return result, mapCanonicalError(err)
			}
			if _, err = tx.Exec(ctx, `INSERT INTO workspace_members(workspace_id,user_id,role) VALUES ($1,$2,'owner')`, result.ID, userID); err != nil {
				return result, mapCanonicalError(err)
			}
			result.Role, result.CanConfirmFees, result.MemberCount = "owner", true, 1
		}
	}
	if err != nil {
		return result, err
	}
	if result.ID != saved {
		err = s.preferences.SavePreference(ctx, tx, userID, result.ID)
	}
	return result, err
}

func (s *CanonicalStore) ListWorkspaces(userID, cursor string, limit int) (workspace.WorkspacePage, error) {
	if limit < 1 || limit > 100 || strings.TrimSpace(userID) == "" {
		return workspace.WorkspacePage{}, workspace.ErrInvalid
	}
	decodedCursor, valid := decodeCursor(cursor)
	if !valid || !cursorMatches(decodedCursor, "workspaces", userID, "", "") {
		return workspace.WorkspacePage{}, workspace.ErrInvalid
	}
	ctx := context.Background()
	rows, err := s.query(ctx, canonicalWorkspaceQuery+" WHERE wm.user_id = $1::uuid AND w.id::text > $2 ORDER BY w.id LIMIT $3", userID, decodedCursor.Value, limit+1)
	if err != nil {
		return workspace.WorkspacePage{}, err
	}
	defer rows.Close()
	page := workspace.WorkspacePage{Items: make([]workspace.Workspace, 0)}
	for rows.Next() {
		var item workspace.Workspace
		if err := rows.Scan(workspaceScanArgs(&item)...); err != nil {
			return workspace.WorkspacePage{}, err
		}
		page.Items = append(page.Items, item)
	}
	if err := rows.Err(); err != nil {
		return workspace.WorkspacePage{}, err
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		next := encodeCursor("workspaces", userID, "", "", page.Items[len(page.Items)-1].ID)
		page.PageInfo.NextCursor = &next
	}
	return page, nil
}

func (s *CanonicalStore) CreateWorkspace(userID, name, key string) (workspace.WorkspaceCreation, error) {
	name, err := canonicalWorkspaceName(name)
	if err != nil || strings.TrimSpace(userID) == "" || !validKey(key) {
		return workspace.WorkspaceCreation{}, workspace.ErrInvalid
	}
	ctx := context.Background()
	var result workspace.WorkspaceCreation
	err = database.WithinPgxTx(ctx, s.db, func(tx pgx.Tx) error {
		saved, err := s.preferences.LockPreference(ctx, tx, userID)
		if err != nil {
			return err
		}
		var existingName string
		if err := tx.QueryRow(ctx, `SELECT w.id::text, w.name FROM workspace_creation_receipts r JOIN workspaces w ON w.id = r.workspace_id WHERE r.user_id = $1::uuid AND r.idempotency_key = $2`, userID, key).Scan(&result.WorkspaceID, &existingName); err == nil {
			if existingName != name {
				return workspace.ErrConflict
			}
			result.Name = existingName
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO workspaces (name, slug) VALUES ($1, gen_random_uuid()::text) RETURNING id::text`, name).Scan(&result.WorkspaceID); err != nil {
			return mapCanonicalError(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1::uuid, $2::uuid, 'owner')`, result.WorkspaceID, userID); err != nil {
			return mapCanonicalError(err)
		}
		tag, err := tx.Exec(ctx, `INSERT INTO workspace_creation_receipts (user_id, idempotency_key, name, workspace_id) VALUES ($1::uuid, $2, $3, $4::uuid) ON CONFLICT (user_id, idempotency_key) DO NOTHING`, userID, key, name, result.WorkspaceID)
		if err != nil {
			return mapCanonicalError(err)
		}
		if tag.RowsAffected() == 0 {
			var existingWorkspaceID, existingName string
			if err := tx.QueryRow(ctx, `SELECT workspace_id::text, name FROM workspace_creation_receipts WHERE user_id = $1::uuid AND idempotency_key = $2`, userID, key).Scan(&existingWorkspaceID, &existingName); err != nil {
				return err
			}
			if existingName != name {
				if _, err := tx.Exec(ctx, `DELETE FROM workspaces WHERE id = $1::uuid`, result.WorkspaceID); err != nil {
					return err
				}
				return workspace.ErrConflict
			}
			if _, err := tx.Exec(ctx, `DELETE FROM workspaces WHERE id = $1::uuid`, result.WorkspaceID); err != nil {
				return err
			}
			result.WorkspaceID, result.Name = existingWorkspaceID, existingName
			return nil
		}
		result.Name = name
		return s.syncMembershipPreference(ctx, tx, userID, saved)
	})
	return result, err
}

func (s *CanonicalStore) GetWorkspace(userID, workspaceID string) (workspace.Workspace, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(workspaceID) == "" {
		return workspace.Workspace{}, workspace.ErrInvalid
	}
	var result workspace.Workspace
	err := s.db.QueryRow(context.Background(), canonicalWorkspaceQuery+" WHERE wm.user_id = $1::uuid AND w.id::text = $2", userID, workspaceID).Scan(workspaceScanArgs(&result)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return workspace.Workspace{}, workspace.ErrNotFound
	}
	if err != nil {
		return workspace.Workspace{}, err
	}
	return result, nil
}

// Restriction implements workspace.Access for canonical user operations. The
// Admin restriction endpoint writes the same columns, making this check the
// single runtime gate for paid and generated work.
func (s *CanonicalStore) Restriction(ctx context.Context, workspaceID string, restricted *bool) error {
	if restricted == nil || strings.TrimSpace(workspaceID) == "" {
		return workspace.ErrNotFound
	}
	if err := s.db.QueryRow(ctx, `SELECT restricted_at IS NOT NULL FROM workspaces WHERE id = $1::uuid`, workspaceID).Scan(restricted); errors.Is(err, pgx.ErrNoRows) {
		return workspace.ErrNotFound
	} else if err != nil {
		return err
	}
	return nil
}

func (s *CanonicalStore) RenameWorkspace(userID, workspaceID, name, expectedRevision string) (workspace.Workspace, error) {
	name, err := canonicalWorkspaceName(name)
	if err != nil || strings.TrimSpace(userID) == "" || strings.TrimSpace(workspaceID) == "" || !validRevision(expectedRevision) {
		return workspace.Workspace{}, workspace.ErrInvalid
	}
	ctx := context.Background()
	var result workspace.Workspace
	err = database.WithinPgxTx(ctx, s.db, func(tx pgx.Tx) error {
		var role, revision string
		if err := tx.QueryRow(ctx, `SELECT wm.role, w.revision::text FROM workspaces w JOIN workspace_members wm ON wm.workspace_id = w.id WHERE w.id::text = $1 AND wm.user_id = $2::uuid FOR UPDATE`, workspaceID, userID).Scan(&role, &revision); errors.Is(err, pgx.ErrNoRows) {
			return workspace.ErrNotFound
		} else if err != nil {
			return err
		}
		if role != "owner" && role != "admin" {
			return workspace.ErrForbidden
		}
		if revision != expectedRevision {
			return workspace.ErrConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE workspaces SET name = $1, revision = revision + 1 WHERE id::text = $2`, name, workspaceID); err != nil {
			return mapCanonicalError(err)
		}
		return tx.QueryRow(ctx, canonicalWorkspaceQuery+" WHERE wm.user_id = $1::uuid AND w.id::text = $2", userID, workspaceID).Scan(workspaceScanArgs(&result)...)
	})
	return result, err
}

func (s *CanonicalStore) ListTeamMembers(userID, workspaceID, search, cursor string, limit int) (workspace.TeamMembersPage, error) {
	if limit < 1 || limit > 100 || utf8.RuneCountInString(search) > 100 {
		return workspace.TeamMembersPage{}, workspace.ErrInvalid
	}
	decodedCursor, valid := decodeCursor(cursor)
	search = strings.TrimSpace(search)
	if !valid || !cursorMatches(decodedCursor, "members", userID, workspaceID, search) {
		return workspace.TeamMembersPage{}, workspace.ErrInvalid
	}
	ctx := context.Background()
	if err := s.requireMember(userID, workspaceID); err != nil {
		return workspace.TeamMembersPage{}, err
	}
	rows, err := s.query(ctx, `SELECT u.id::text, u.email, u.nickname, wm.role, wm.revision::text, wm.created_at
		FROM workspace_members wm JOIN users u ON u.id = wm.user_id
		WHERE wm.workspace_id::text = $1 AND u.id::text > $2 AND (u.email ILIKE '%' || $3 || '%' OR u.nickname ILIKE '%' || $3 || '%')
		ORDER BY u.id LIMIT $4`, workspaceID, decodedCursor.Value, search, limit+1)
	if err != nil {
		return workspace.TeamMembersPage{}, err
	}
	defer rows.Close()
	page := workspace.TeamMembersPage{Items: make([]workspace.TeamMember, 0)}
	for rows.Next() {
		var item workspace.TeamMember
		if err := rows.Scan(&item.UserID, &item.Email, &item.Nickname, &item.Role, &item.Revision, &item.JoinedAt); err != nil {
			return workspace.TeamMembersPage{}, err
		}
		page.Items = append(page.Items, item)
	}
	if err := rows.Err(); err != nil {
		return workspace.TeamMembersPage{}, err
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		next := encodeCursor("members", userID, workspaceID, search, page.Items[len(page.Items)-1].UserID)
		page.PageInfo.NextCursor = &next
	}
	return page, nil
}

func (s *CanonicalStore) UpdateTeamMember(userID, workspaceID, targetID, role, expectedRevision string) (workspace.TeamMember, error) {
	if !workspace.ValidRole(role) || role == "viewer" || !validRevision(expectedRevision) {
		return workspace.TeamMember{}, workspace.ErrInvalid
	}
	ctx := context.Background()
	var result workspace.TeamMember
	err := database.WithinPgxTx(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockWorkspace(ctx, tx, workspaceID); err != nil {
			return err
		}
		actorRole, err := memberRole(ctx, tx, workspaceID, userID)
		if err != nil {
			return err
		}
		current, err := memberDetails(ctx, tx, workspaceID, targetID)
		if err != nil {
			return err
		}
		if !workspace.CanGrantRole(actorRole, role) || !workspace.CanGrantRole(actorRole, current.Role) {
			return workspace.ErrForbidden
		}
		if current.Revision != expectedRevision {
			return workspace.ErrConflict
		}
		if current.Role == role {
			result = current
			return nil
		}
		if current.Role == "owner" && role != "owner" {
			var owners int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM workspace_members WHERE workspace_id = $1::uuid AND role = 'owner'`, workspaceID).Scan(&owners); err != nil {
				return err
			}
			if owners <= 1 {
				return workspace.ErrLastOwner
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE workspace_members SET role = $1, revision = revision + 1 WHERE workspace_id = $2::uuid AND user_id = $3::uuid AND revision = $4::bigint`, role, workspaceID, targetID, expectedRevision)
		if err != nil {
			return mapCanonicalError(err)
		}
		if tag.RowsAffected() != 1 {
			return workspace.ErrConflict
		}
		return tx.QueryRow(ctx, `SELECT u.id::text, u.email, u.nickname, wm.role, wm.revision::text, wm.created_at FROM workspace_members wm JOIN users u ON u.id = wm.user_id WHERE wm.workspace_id = $1::uuid AND wm.user_id = $2::uuid`, workspaceID, targetID).Scan(&result.UserID, &result.Email, &result.Nickname, &result.Role, &result.Revision, &result.JoinedAt)
	})
	return result, err
}

func (s *CanonicalStore) RemoveTeamMember(userID, workspaceID, targetID, expectedRevision string) error {
	if !validRevision(expectedRevision) {
		return workspace.ErrInvalid
	}
	ctx := context.Background()
	return database.WithinPgxTx(ctx, s.db, func(tx pgx.Tx) error {
		saved, err := s.preferences.LockPreference(ctx, tx, targetID)
		if err != nil {
			return err
		}
		if err := lockWorkspace(ctx, tx, workspaceID); err != nil {
			return err
		}
		actorRole, err := memberRole(ctx, tx, workspaceID, userID)
		if err != nil {
			return err
		}
		current, err := memberDetails(ctx, tx, workspaceID, targetID)
		if err != nil {
			return err
		}
		if !workspace.CanGrantRole(actorRole, current.Role) {
			return workspace.ErrForbidden
		}
		if current.Revision != expectedRevision {
			return workspace.ErrConflict
		}
		if current.Role == "owner" {
			var owners int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM workspace_members WHERE workspace_id = $1::uuid AND role = 'owner'`, workspaceID).Scan(&owners); err != nil {
				return err
			}
			if owners <= 1 {
				return workspace.ErrLastOwner
			}
		}
		tag, err := tx.Exec(ctx, `DELETE FROM workspace_members WHERE workspace_id = $1::uuid AND user_id = $2::uuid AND revision = $3::bigint`, workspaceID, targetID, expectedRevision)
		if err != nil {
			return mapCanonicalError(err)
		}
		if tag.RowsAffected() != 1 {
			return workspace.ErrConflict
		}
		if saved == workspaceID {
			return s.syncMembershipPreference(ctx, tx, targetID, saved)
		}
		return nil
	})
}

func (s *CanonicalStore) ListTeamInvitations(userID, workspaceID, cursor string, limit int) (workspace.TeamInvitationsPage, error) {
	if limit < 1 || limit > 100 {
		return workspace.TeamInvitationsPage{}, workspace.ErrInvalid
	}
	decodedCursor, valid := decodeCursor(cursor)
	if !valid || !cursorMatches(decodedCursor, "invitations", userID, workspaceID, "") {
		return workspace.TeamInvitationsPage{}, workspace.ErrInvalid
	}
	ctx := context.Background()
	role, err := s.memberRole(ctx, workspaceID, userID)
	if err != nil {
		return workspace.TeamInvitationsPage{}, err
	}
	if role != "owner" && role != "admin" {
		return workspace.TeamInvitationsPage{}, workspace.ErrForbidden
	}
	rows, err := s.query(ctx, `SELECT id::text, email, role, expires_at FROM workspace_invitations WHERE workspace_id = $1::uuid AND id::text > $2 AND accepted_at IS NULL AND revoked_at IS NULL ORDER BY id LIMIT $3`, workspaceID, decodedCursor.Value, limit+1)
	if err != nil {
		return workspace.TeamInvitationsPage{}, err
	}
	defer rows.Close()
	page := workspace.TeamInvitationsPage{Items: make([]workspace.TeamInvitation, 0)}
	for rows.Next() {
		var item workspace.TeamInvitation
		if err := rows.Scan(&item.ID, &item.Email, &item.Role, &item.ExpiresAt); err != nil {
			return workspace.TeamInvitationsPage{}, err
		}
		item.Status = "pending"
		if !item.ExpiresAt.After(time.Now()) {
			item.Status = "expired"
		}
		page.Items = append(page.Items, item)
	}
	if err := rows.Err(); err != nil {
		return workspace.TeamInvitationsPage{}, err
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		next := encodeCursor("invitations", userID, workspaceID, "", page.Items[len(page.Items)-1].ID)
		page.PageInfo.NextCursor = &next
	}
	return page, nil
}

func (s *CanonicalStore) IssueTeamInvitation(userID, workspaceID, email, role, key string) (workspace.RegistrationInvitation, error) {
	if !workspace.ValidRole(role) || role == "viewer" || !validKey(key) {
		return workspace.RegistrationInvitation{}, workspace.ErrInvalid
	}
	email = strings.ToLower(strings.TrimSpace(email))
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > 254 {
		return workspace.RegistrationInvitation{}, workspace.ErrInvalid
	}
	ctx := context.Background()
	var result workspace.RegistrationInvitation
	err = database.WithinPgxTx(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockWorkspace(ctx, tx, workspaceID); err != nil {
			return err
		}
		actorRole, err := memberRole(ctx, tx, workspaceID, userID)
		if err != nil {
			return err
		}
		if !workspace.CanGrantRole(actorRole, role) {
			return workspace.ErrForbidden
		}
		var existingEmail, existingRole string
		if err := tx.QueryRow(ctx, `SELECT email, role FROM workspace_invitations WHERE workspace_id = $1::uuid AND issuer_id = $2::uuid AND idempotency_key = $3`, workspaceID, userID, key).Scan(&existingEmail, &existingRole); err == nil {
			if existingEmail != email || existingRole != role {
				return workspace.ErrConflict
			}
			return tx.QueryRow(ctx, `SELECT id::text, expires_at FROM workspace_invitations WHERE workspace_id = $1::uuid AND issuer_id = $2::uuid AND idempotency_key = $3`, workspaceID, userID, key).Scan(&result.ID, &result.ExpiresAt)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var member bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_members wm JOIN users u ON u.id = wm.user_id WHERE wm.workspace_id = $1::uuid AND lower(u.email) = $2)`, workspaceID, email).Scan(&member); err != nil {
			return err
		}
		if member {
			return workspace.ErrConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE workspace_invitations SET revoked_at = now() WHERE workspace_id = $1::uuid AND lower(email) = $2 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at <= now()`, workspaceID, email); err != nil {
			return err
		}
		var pending bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_invitations WHERE workspace_id = $1::uuid AND lower(email) = $2 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > now())`, workspaceID, email).Scan(&pending); err != nil {
			return err
		}
		if pending {
			return workspace.ErrConflict
		}
		token := randomCanonicalID() + randomCanonicalID()
		expires := time.Now().UTC().Add(7 * 24 * time.Hour)
		err = tx.QueryRow(ctx, `INSERT INTO workspace_invitations (workspace_id, email, role, token_hash, expires_at, issuer_id, idempotency_key) VALUES ($1::uuid, $2, $3, $4, $5, $6::uuid, $7) ON CONFLICT (workspace_id, issuer_id, idempotency_key) WHERE idempotency_key IS NOT NULL DO NOTHING RETURNING id::text, expires_at`, workspaceID, email, role, hashCanonicalToken(token), expires, userID, key).Scan(&result.ID, &result.ExpiresAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return tx.QueryRow(ctx, `SELECT id::text, expires_at FROM workspace_invitations WHERE workspace_id = $1::uuid AND issuer_id = $2::uuid AND idempotency_key = $3`, workspaceID, userID, key).Scan(&result.ID, &result.ExpiresAt)
		}
		if err != nil {
			return mapCanonicalError(err)
		}
		if s.inviteDelivery != nil {
			if err := s.inviteDelivery(ctx, tx, result.ID, email, token, workspaceID, role, result.ExpiresAt); err != nil {
				return err
			}
		}
		return nil
	})
	return result, err
}

func (s *CanonicalStore) RevokeTeamInvitation(userID, workspaceID, invitationID string) error {
	ctx := context.Background()
	role, err := s.memberRole(ctx, workspaceID, userID)
	if err != nil {
		return err
	}
	if role != "owner" && role != "admin" {
		return workspace.ErrForbidden
	}
	result, err := s.db.Exec(ctx, `UPDATE workspace_invitations SET revoked_at = now() WHERE id::text = $1 AND workspace_id::text = $2 AND accepted_at IS NULL AND revoked_at IS NULL`, invitationID, workspaceID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return workspace.ErrNotFound
	}
	return nil
}

func (s *CanonicalStore) PreviewTeamInvitation(token string) (workspace.WorkspaceInvitationPreview, error) {
	if len(token) < 32 || len(token) > 128 {
		return workspace.WorkspaceInvitationPreview{}, workspace.ErrInvalid
	}
	var result workspace.WorkspaceInvitationPreview
	err := s.db.QueryRow(context.Background(), `SELECT i.workspace_id::text, w.name, i.email, i.role, i.expires_at FROM workspace_invitations i JOIN workspaces w ON w.id = i.workspace_id WHERE i.token_hash = $1 AND i.accepted_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > now()`, hashCanonicalToken(token)).Scan(&result.WorkspaceID, &result.WorkspaceName, &result.Email, &result.Role, &result.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return workspace.WorkspaceInvitationPreview{}, workspace.ErrInvalid
	}
	return result, err
}

func (s *CanonicalStore) AcceptTeamInvitation(userID, token, key string) (workspace.WorkspaceEntry, error) {
	if len(token) < 32 || len(token) > 128 || !validKey(key) {
		return workspace.WorkspaceEntry{}, workspace.ErrInvalid
	}
	ctx := context.Background()
	var result workspace.WorkspaceEntry
	err := database.WithinPgxTx(ctx, s.db, func(tx pgx.Tx) error {
		saved, err := s.preferences.LockPreference(ctx, tx, userID)
		if err != nil {
			return err
		}
		tokenHash := hashCanonicalToken(token)
		var receiptHash, receiptWorkspace string
		if err := tx.QueryRow(ctx, `SELECT token_hash, workspace_id::text FROM workspace_invitation_accept_receipts WHERE user_id = $1::uuid AND idempotency_key = $2`, userID, key).Scan(&receiptHash, &receiptWorkspace); err == nil {
			if receiptHash != tokenHash {
				return workspace.ErrConflict
			}
			result.WorkspaceID = receiptWorkspace
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var invitationID, workspaceID, targetEmail, role, issuerID string
		if err := tx.QueryRow(ctx, `SELECT i.id::text, i.workspace_id::text, i.email, i.role, i.issuer_id::text FROM workspace_invitations i WHERE i.token_hash = $1 AND i.accepted_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > now() FOR UPDATE`, tokenHash).Scan(&invitationID, &workspaceID, &targetEmail, &role, &issuerID); errors.Is(err, pgx.ErrNoRows) {
			if receiptErr := tx.QueryRow(ctx, `SELECT token_hash, workspace_id::text FROM workspace_invitation_accept_receipts WHERE user_id = $1::uuid AND idempotency_key = $2`, userID, key).Scan(&receiptHash, &receiptWorkspace); receiptErr == nil {
				if receiptHash != tokenHash {
					return workspace.ErrConflict
				}
				result.WorkspaceID = receiptWorkspace
				return nil
			} else if !errors.Is(receiptErr, pgx.ErrNoRows) {
				return receiptErr
			}
			return workspace.ErrInvalid
		} else if err != nil {
			return err
		}
		if err := lockWorkspace(ctx, tx, workspaceID); err != nil {
			return err
		}
		var email string
		var verified bool
		if err := tx.QueryRow(ctx, `SELECT email, email_verified_at IS NOT NULL FROM users WHERE id = $1::uuid`, userID).Scan(&email, &verified); err != nil {
			return mapCanonicalError(err)
		}
		if !verified {
			return workspace.ErrForbidden
		}
		if strings.ToLower(email) != strings.ToLower(targetEmail) {
			return workspace.ErrForbidden
		}
		var issuerRole string
		if err := tx.QueryRow(ctx, `SELECT role FROM workspace_members WHERE workspace_id = $1::uuid AND user_id = $2::uuid`, workspaceID, issuerID).Scan(&issuerRole); errors.Is(err, pgx.ErrNoRows) {
			return workspace.ErrForbidden
		} else if err != nil {
			return err
		}
		if !workspace.CanGrantRole(issuerRole, role) {
			return workspace.ErrForbidden
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workspace_members WHERE workspace_id = $1::uuid AND user_id = $2::uuid)`, workspaceID, userID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return workspace.ErrConflict
		}
		if _, err := tx.Exec(ctx, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1::uuid, $2::uuid, $3)`, workspaceID, userID, role); err != nil {
			return mapCanonicalError(err)
		}
		if tag, err := tx.Exec(ctx, `UPDATE workspace_invitations SET accepted_at = now() WHERE id = $1::uuid AND accepted_at IS NULL`, invitationID); err != nil {
			return err
		} else if tag.RowsAffected() != 1 {
			return workspace.ErrConflict
		}
		if tag, err := tx.Exec(ctx, `INSERT INTO workspace_invitation_accept_receipts (user_id, idempotency_key, token_hash, workspace_id) VALUES ($1::uuid, $2, $3, $4::uuid) ON CONFLICT (user_id, idempotency_key) DO NOTHING`, userID, key, tokenHash, workspaceID); err != nil {
			return err
		} else if tag.RowsAffected() == 0 {
			if err := tx.QueryRow(ctx, `SELECT token_hash, workspace_id::text FROM workspace_invitation_accept_receipts WHERE user_id = $1::uuid AND idempotency_key = $2`, userID, key).Scan(&receiptHash, &receiptWorkspace); err != nil {
				return err
			}
			if receiptHash != tokenHash {
				return workspace.ErrConflict
			}
			workspaceID = receiptWorkspace
		}
		result.WorkspaceID = workspaceID
		return s.syncMembershipPreference(ctx, tx, userID, saved)
	})
	return result, err
}

const canonicalWorkspaceQuery = `SELECT w.id::text, w.name, wm.role, w.revision::text,
		(wm.role IN ('owner', 'admin', 'member')), (SELECT count(*) FROM workspace_members cm WHERE cm.workspace_id = w.id)::int, w.restricted_at IS NOT NULL
	FROM workspaces w JOIN workspace_members wm ON wm.workspace_id = w.id`

func workspaceScanArgs(item *workspace.Workspace) []any {
	return []any{&item.ID, &item.Name, &item.Role, &item.Revision, &item.CanConfirmFees, &item.MemberCount, &item.Restricted}
}

func (s *CanonicalStore) requireMember(userID, workspaceID string) error {
	_, err := s.memberRole(context.Background(), workspaceID, userID)
	return err
}

func (s *CanonicalStore) memberRole(ctx context.Context, workspaceID, userID string) (string, error) {
	var role string
	err := s.db.QueryRow(ctx, `SELECT role FROM workspace_members WHERE workspace_id::text = $1 AND user_id = $2::uuid`, workspaceID, userID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", workspace.ErrNotFound
	}
	return role, err
}

func memberRole(ctx context.Context, tx pgx.Tx, workspaceID, userID string) (string, error) {
	var role string
	err := tx.QueryRow(ctx, `SELECT role FROM workspace_members WHERE workspace_id::text = $1 AND user_id = $2::uuid`, workspaceID, userID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", workspace.ErrNotFound
	}
	return role, err
}

func lockWorkspace(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	var id string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM workspaces WHERE id = $1::uuid FOR UPDATE`, workspaceID).Scan(&id); errors.Is(err, pgx.ErrNoRows) {
		return workspace.ErrNotFound
	} else {
		return err
	}
}

func memberDetails(ctx context.Context, tx pgx.Tx, workspaceID, userID string) (workspace.TeamMember, error) {
	var result workspace.TeamMember
	err := tx.QueryRow(ctx, `SELECT u.id::text, u.email, u.nickname, wm.role, wm.revision::text, wm.created_at FROM workspace_members wm JOIN users u ON u.id = wm.user_id WHERE wm.workspace_id = $1::uuid AND wm.user_id = $2::uuid FOR UPDATE OF wm`, workspaceID, userID).Scan(&result.UserID, &result.Email, &result.Nickname, &result.Role, &result.Revision, &result.JoinedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return workspace.TeamMember{}, workspace.ErrNotFound
	}
	return result, err
}

func canonicalWorkspaceName(value string) (string, error) {
	value = strings.TrimSpace(value)
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) < 1 || utf8.RuneCountInString(value) > 80 || strings.ContainsFunc(value, unicode.IsControl) {
		return "", workspace.ErrInvalid
	}
	return value, nil
}

func validKey(value string) bool {
	return strings.TrimSpace(value) != "" && len(value) <= 128 && !strings.ContainsFunc(value, unicode.IsControl)
}

func validRevision(value string) bool {
	if value == "" {
		return false
	}
	_, err := strconv.ParseInt(value, 10, 64)
	return err == nil
}

type canonicalCursor struct {
	Scope       string `json:"scope"`
	UserID      string `json:"userId"`
	WorkspaceID string `json:"workspaceId"`
	Search      string `json:"search"`
	Value       string `json:"value"`
}

func encodeCursor(scope, userID, workspaceID, search, value string) string {
	raw, _ := json.Marshal(canonicalCursor{Scope: scope, UserID: userID, WorkspaceID: workspaceID, Search: search, Value: value})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(value string) (canonicalCursor, bool) {
	if value == "" {
		return canonicalCursor{}, true
	}
	decoded, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return canonicalCursor{}, false
	}
	var cursor canonicalCursor
	if json.Unmarshal(decoded, &cursor) != nil || cursor.Scope == "" || cursor.Value == "" {
		return canonicalCursor{}, false
	}
	return cursor, true
}

func cursorMatches(cursor canonicalCursor, scope, userID, workspaceID, search string) bool {
	return cursor.Scope == "" || (cursor.Scope == scope && cursor.UserID == userID && cursor.WorkspaceID == workspaceID && cursor.Search == search)
}

func mapCanonicalError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, sql.ErrNoRows) {
		return workspace.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return workspace.ErrConflict
	}
	return err
}

func hashCanonicalToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func randomCanonicalID() string {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		panic("secure random unavailable")
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
