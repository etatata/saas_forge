package workspacestore

import (
	"context"
	"database/sql"
	"saasforge.local/backend/internal/workspace"
	"strconv"
	"strings"
	"time"
)

func scanWorkspace(row interface{ Scan(...any) error }) (Workspace, error) {
	var w Workspace
	err := row.Scan(&w.ID, &w.Name, &w.Role, &w.Revision, &w.MemberCount, &w.Restricted)
	return w, mapError(err)
}

func scanTeamMember(row interface{ Scan(...any) error }) (TeamMember, error) {
	var m TeamMember
	err := row.Scan(&m.UserID, &m.Email, &m.Nickname, &m.Role, &m.Revision, &m.JoinedAt)
	m.JoinedAt = m.JoinedAt.UTC()
	return m, mapError(err)
}

const teamMemberColumns = "u.id::text,u.email,u.nickname,m.role,m.revision::text,m.created_at"

func (s *Store) ListSpaces(ctx context.Context, uid, last string, limit int) ([]Workspace, error) {
	query := `SELECT w.id::text,w.name,m.role,w.revision::text,(SELECT count(*) FROM workspace_memberships cm WHERE cm.workspace_id=w.id),w.restricted_at IS NOT NULL
 FROM workspace_memberships m JOIN workspaces w ON w.id=m.workspace_id WHERE m.user_id=$1`
	args := []any{uid, limit + 1}
	if last != "" {
		query += " AND w.id > $3::uuid"
		args = append(args, last)
	}
	rows, err := s.q.QueryContext(ctx, query+" ORDER BY w.id LIMIT $2", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page := WorkspacePage{Items: []Workspace{}}
	for rows.Next() {
		w, err := scanWorkspace(rows)
		if err != nil {
			return nil, err
		}
		page.Items = append(page.Items, w)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return page.Items, nil
}
func (s *Store) ListMembers(ctx context.Context, wid, search, last string, limit int) ([]TeamMember, error) {
	query := "SELECT " + teamMemberColumns + " FROM workspace_memberships m JOIN identity_workspace_accounts u ON u.id=m.user_id WHERE m.workspace_id::text=$1 AND (u.email ILIKE $2 OR u.nickname ILIKE $2)"
	args := []any{wid, "%" + search + "%", limit + 1}
	if last != "" {
		query += " AND u.id > $4::uuid"
		args = append(args, last)
	}
	rows, err := s.q.QueryContext(ctx, query+" ORDER BY u.id LIMIT $3", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page := TeamMembersPage{Items: []TeamMember{}}
	for rows.Next() {
		m, err := scanTeamMember(rows)
		if err != nil {
			return nil, err
		}
		page.Items = append(page.Items, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return page.Items, nil
}
func (s *Store) ListInvitations(ctx context.Context, wid, last string, limit int) ([]TeamInvitation, []string, error) {
	query := `SELECT i.id::text,i.email,i.requested_role,i.expires_at,i.issuer_user_id::text FROM workspace_invitations i WHERE i.target_workspace_id::text=$1 AND i.invitation_kind='workspace' AND i.accepted_at IS NULL AND i.revoked_at IS NULL`
	args := []any{wid, limit + 1}
	if last != "" {
		query += " AND i.id>$3::uuid"
		args = append(args, last)
	}
	rows, err := s.q.QueryContext(ctx, query+" ORDER BY i.id LIMIT $2", args...)
	if err != nil {
		return nil, nil, err
	}
	page := TeamInvitationsPage{Items: []TeamInvitation{}}
	issuers := []string{}
	for rows.Next() {
		var inv TeamInvitation
		var issuer string
		if err := rows.Scan(&inv.ID, &inv.Email, &inv.Role, &inv.ExpiresAt, &issuer); err != nil {
			rows.Close()
			return nil, nil, err
		}
		inv.ExpiresAt = inv.ExpiresAt.UTC()

		page.Items = append(page.Items, inv)
		issuers = append(issuers, issuer)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, nil, err
	}
	return page.Items, issuers, nil
}
func (s *Store) ListAdminSpaces(ctx context.Context, query string, queryIsID bool, at time.Time, last string, limit int) ([]AdminWorkspaceSummary, error) {
	where, args := []string{}, []any{limit + 1}
	if queryIsID {
		args = append(args, query)
		where = append(where, "w.id=$2::uuid")
	} else if query != "" {
		args = append(args, "%"+strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(query)+"%")
		where = append(where, `w.name ILIKE $2 ESCAPE '\'`)
	}
	if last != "" {
		args = append(args, at, last)
		where = append(where, "(w.created_at,w.id)<($"+strconv.Itoa(len(args)-1)+",$"+strconv.Itoa(len(args))+"::uuid)")
	}
	sqlText := "SELECT " + adminWorkspaceColumns + " FROM workspaces w"
	if len(where) > 0 {
		sqlText += " WHERE " + strings.Join(where, " AND ")
	}
	rows, err := s.q.QueryContext(ctx, sqlText+" ORDER BY w.created_at DESC,w.id DESC LIMIT $1", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	page := AdminWorkspacePage{Items: []AdminWorkspaceSummary{}}
	for rows.Next() {
		var w AdminWorkspaceSummary
		if err := rows.Scan(&w.ID, &w.Name, &w.CreatedAt, &w.MemberCount, &w.Restricted); err != nil {
			return nil, err
		}
		w.CreatedAt = w.CreatedAt.UTC()
		page.Items = append(page.Items, w)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return page.Items, nil
}
func (s *Store) AdminMembers(ctx context.Context, id string) ([]workspace.AdminMemberRecord, error) {
	members := []workspace.AdminMemberRecord{}
	rows, err := s.q.QueryContext(ctx, "SELECT u.id::text,u.email,m.role,u.status,m.created_at FROM workspace_memberships m JOIN identity_workspace_accounts u ON u.id=m.user_id WHERE m.workspace_id=$1 ORDER BY m.created_at,u.id LIMIT 100", id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m workspace.AdminMemberRecord

		if err := rows.Scan(&m.UserID, &m.Email, &m.Role, &m.Status, &m.JoinedAt); err != nil {
			rows.Close()
			return nil, err
		}
		m.JoinedAt = m.JoinedAt.UTC()
		members = append(members, m)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	return members, nil
}
func closeRows(rows *sql.Rows) error {
	err := rows.Err()
	if e := rows.Close(); err == nil {
		err = e
	}
	return err
}

const adminWorkspaceColumns = `w.id::text,w.name,w.created_at,(SELECT count(*) FROM workspace_memberships m WHERE m.workspace_id=w.id),w.restricted_at IS NOT NULL`
