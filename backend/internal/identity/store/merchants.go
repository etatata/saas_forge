package store

import (
	"context"
	identity "saasforge.local/backend/internal/identity/facts"
	"strconv"
	"strings"
	"time"
)

const merchantUserColumns = `u.id::text,u.email,u.status,u.email_verified_at IS NOT NULL,u.created_at,(SELECT count(*) FROM workspace_membership_directory m WHERE m.user_id=u.id)`

func scanMerchantUser(row interface{ Scan(...any) error }) (identity.MerchantUserRecord, error) {
	var m identity.MerchantUserSummary
	var email string
	err := row.Scan(&m.ID, &email, &m.Status, &m.EmailVerified, &m.CreatedAt, &m.WorkspaceCount)
	m.CreatedAt = m.CreatedAt.UTC()
	return identity.MerchantUserRecord{User: m, Email: email}, err
}

func (s *Store) ListMerchantUsers(ctx context.Context, f identity.MerchantFilter) ([]identity.MerchantUserRecord, error) {
	where, args := []string{}, []any{f.Limit}
	if f.ID != "" {
		where = append(where, "u.id=$2::uuid")
		args = append(args, f.ID)
	} else if f.Email != "" {
		where = append(where, "u.email=$2")
		args = append(args, f.Email)
	}
	if f.Last != "" {
		args = append(args, f.Before, f.Last)
		where = append(where, "(u.created_at,u.id)<($"+strconv.Itoa(len(args)-1)+",$"+strconv.Itoa(len(args))+"::uuid)")
	}
	query := "SELECT " + merchantUserColumns + " FROM merchant_users u"
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	rows, err := s.q.QueryContext(ctx, query+" ORDER BY u.created_at DESC,u.id DESC LIMIT $1", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []identity.MerchantUserRecord{}
	for rows.Next() {
		m, err := scanMerchantUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
func (s *Store) ReadMerchantUser(ctx context.Context, id string) (identity.MerchantUserRecord, error) {
	m, err := scanMerchantUser(s.q.QueryRowContext(ctx, "SELECT "+merchantUserColumns+" FROM merchant_users u WHERE u.id=$1", id))
	return m, missing(err)
}
func (s *Store) ReadMerchantHistory(ctx context.Context, id, email string) (identity.MerchantUserDetail, error) {
	detail := identity.MerchantUserDetail{Memberships: []identity.MerchantMembership{}, Invitations: []identity.MerchantInvitationRecord{}, RecentLogins: []time.Time{}}
	rows, err := s.q.QueryContext(ctx, "SELECT workspace_id::text,workspace_name,role,created_at,restricted FROM workspace_membership_directory WHERE user_id=$1 ORDER BY created_at,workspace_id LIMIT 100", id)
	if err != nil {
		return detail, err
	}
	for rows.Next() {
		var m identity.MerchantMembership
		if err := rows.Scan(&m.WorkspaceID, &m.WorkspaceName, &m.Role, &m.JoinedAt, &m.WorkspaceRestricted); err != nil {
			rows.Close()
			return detail, err
		}
		m.JoinedAt = m.JoinedAt.UTC()
		detail.Memberships = append(detail.Memberships, m)
	}
	if err := closeRows(rows); err != nil {
		return detail, err
	}
	rows, err = s.q.QueryContext(ctx, `SELECT i.id::text,i.invitation_kind,i.requested_role,w.name,i.created_at,i.expires_at,i.accepted_at,i.revoked_at,i.delivered_at,i.delivery_failed
 FROM registration_invitations i LEFT JOIN workspace_public_spaces w ON w.id=COALESCE(i.target_workspace_id,i.accepted_workspace_id) WHERE i.email=$1 ORDER BY i.created_at DESC,i.id DESC LIMIT 20`, email)
	if err != nil {
		return detail, err
	}
	for rows.Next() {
		var r identity.MerchantInvitationRecord
		if err := rows.Scan(&r.ID, &r.Kind, &r.Role, &r.WorkspaceName, &r.CreatedAt, &r.ExpiresAt, &r.AcceptedAt, &r.RevokedAt, &r.DeliveredAt, &r.DeliveryFailed); err != nil {
			rows.Close()
			return detail, err
		}
		r.CreatedAt = r.CreatedAt.UTC()
		r.ExpiresAt = r.ExpiresAt.UTC()
		r.AcceptedAt = utcPointer(r.AcceptedAt)
		r.RevokedAt = utcPointer(r.RevokedAt)
		r.DeliveredAt = utcPointer(r.DeliveredAt)
		detail.Invitations = append(detail.Invitations, r)
	}
	if err := closeRows(rows); err != nil {
		return detail, err
	}
	rows, err = s.q.QueryContext(ctx, "SELECT occurred_at FROM identity_audit WHERE identity_domain='merchant' AND actor_id=$1 AND action='login' ORDER BY occurred_at DESC LIMIT 20", id)
	if err != nil {
		return detail, err
	}
	for rows.Next() {
		var at time.Time
		if err := rows.Scan(&at); err != nil {
			rows.Close()
			return detail, err
		}
		detail.RecentLogins = append(detail.RecentLogins, at.UTC())
	}
	return detail, closeRows(rows)
}
