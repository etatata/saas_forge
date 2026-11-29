package infra

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	identityfacts "saasforge.local/backend/internal/identity/facts"
	"saasforge.local/backend/internal/kernel"
	"saasforge.local/backend/internal/workspace"
)

const adminFreshnessWindow = 5 * time.Minute

type adminPageCursor struct {
	CreatedAt time.Time `json:"createdAt"`
	ID        string    `json:"id"`
}

func encodeAdminCursor(at time.Time, id string) string {
	raw, _ := json.Marshal(adminPageCursor{CreatedAt: at.UTC(), ID: id})
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeAdminCursor(raw string) (adminPageCursor, error) {
	if strings.TrimSpace(raw) == "" {
		return adminPageCursor{}, nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return adminPageCursor{}, kernel.ErrInvalid
	}
	var cursor adminPageCursor
	if err := json.Unmarshal(decoded, &cursor); err != nil || cursor.ID == "" || cursor.CreatedAt.IsZero() {
		return adminPageCursor{}, kernel.ErrInvalid
	}
	return cursor, nil
}

func validAdminUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for index, char := range value {
		if index == 8 || index == 13 || index == 18 || index == 23 {
			if char != '-' {
				return false
			}
			continue
		}
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f') || (char >= 'A' && char <= 'F')) {
			return false
		}
	}
	return true
}

func adminMaskEmail(email string) string {
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return "***"
	}
	return email[:1] + "***" + email[at:]
}

func checkAdminPermission(ctx context.Context, tx interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, actor, permission string) error {
	if !validAdminUUID(actor) || strings.TrimSpace(permission) == "" {
		return kernel.ErrForbidden
	}
	var raw []byte
	var enabled bool
	if err := tx.QueryRow(ctx, `SELECT permissions, enabled FROM admin_users WHERE id = $1::uuid FOR SHARE`, actor).Scan(&raw, &enabled); errors.Is(err, pgx.ErrNoRows) {
		return kernel.ErrForbidden
	} else if err != nil {
		return err
	}
	if !enabled {
		return kernel.ErrForbidden
	}
	var permissions []string
	if err := json.Unmarshal(raw, &permissions); err != nil {
		return err
	}
	for _, candidate := range permissions {
		if candidate == permission {
			return nil
		}
	}
	return kernel.ErrForbidden
}

// AdminSessionFresh verifies the canonical admin session's five-minute MFA
// window. Signed cookie validation remains the HTTP boundary concern. The
// signed-cookie deployment can use the actor's latest durable admin session,
// while token-backed sessions are matched exactly when their raw token is
// available.
func (s *PgxAuthService) AdminSessionFresh(ctx context.Context, token, actor string) (bool, error) {
	if s == nil || s.db == nil || strings.TrimSpace(token) == "" || !validAdminUUID(actor) {
		return false, kernel.ErrForbidden
	}
	var fresh bool
	err := s.db.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1
			FROM admin_sessions s
			JOIN admin_users a ON a.id = s.admin_user_id
			WHERE (s.token_hash = $1 OR s.admin_user_id = $2::uuid)
			  AND s.admin_user_id = $2::uuid
			  AND s.revoked_at IS NULL
			  AND s.expires_at > now()
			  AND a.enabled
			  AND s.reauthenticated_at > now() - $3::interval
		)`, hashToken(token), actor, fmt.Sprintf("%d seconds", int(adminFreshnessWindow/time.Second))).Scan(&fresh)
	return fresh, err
}

func (s *PgxAuthService) ListUsers(ctx context.Context, actor, query, cursor string, limit int) (identityfacts.UserPage, error) {
	if limit < 1 || limit > 100 {
		return identityfacts.UserPage{}, kernel.ErrInvalid
	}
	if err := s.checkPermission(ctx, actor, "user.read"); err != nil {
		return identityfacts.UserPage{}, err
	}
	position, err := decodeAdminCursor(cursor)
	if err != nil {
		return identityfacts.UserPage{}, err
	}
	query = strings.TrimSpace(query)
	rows, err := s.db.Query(ctx, `
		SELECT u.id::text, u.email, u.status, u.email_verified_at IS NOT NULL,
		       u.created_at,
		       (SELECT count(*)::int FROM workspace_members wm WHERE wm.user_id = u.id)
		FROM users u
		WHERE ($1 = '' OR lower(u.email) = lower($1) OR u.id::text = $1)
		  AND ($2::timestamptz IS NULL OR (u.created_at, u.id) < ($2::timestamptz, $3::uuid))
		ORDER BY u.created_at DESC, u.id DESC
		LIMIT $4`, query, nullableTime(position.CreatedAt), nullableID(position.ID), limit+1)
	if err != nil {
		return identityfacts.UserPage{}, err
	}
	defer rows.Close()
	page := identityfacts.UserPage{Items: []identityfacts.UserSummary{}}
	for rows.Next() {
		var item identityfacts.UserSummary
		var email string
		if err := rows.Scan(&item.ID, &email, &item.Status, &item.EmailVerified, &item.CreatedAt, &item.WorkspaceCount); err != nil {
			return identityfacts.UserPage{}, err
		}
		item.MaskedEmail = adminMaskEmail(email)
		item.CreatedAt = item.CreatedAt.UTC()
		page.Items = append(page.Items, item)
	}
	if err := rows.Err(); err != nil {
		return identityfacts.UserPage{}, err
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		tail := page.Items[len(page.Items)-1]
		next := encodeAdminCursor(tail.CreatedAt, tail.ID)
		page.PageInfo.NextCursor = &next
	}
	return page, nil
}

func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}

func nullableID(value string) any {
	if !validAdminUUID(value) {
		return nil
	}
	return value
}

func (s *PgxAuthService) GetUser(ctx context.Context, actor, id string) (identityfacts.UserDetail, error) {
	if !validAdminUUID(id) {
		return identityfacts.UserDetail{}, kernel.ErrNotFound
	}
	if err := s.checkPermission(ctx, actor, "user.read"); err != nil {
		return identityfacts.UserDetail{}, err
	}
	var detail identityfacts.UserDetail
	detail.Memberships = []identityfacts.UserMembership{}
	detail.Invitations = []identityfacts.UserInvitationRecord{}
	detail.RecentLogins = []time.Time{}
	err := s.db.QueryRow(ctx, `
		SELECT u.id::text, u.email, u.status, u.email_verified_at IS NOT NULL,
		       u.created_at,
		       (SELECT count(*)::int FROM workspace_members wm WHERE wm.user_id = u.id)
		FROM users u WHERE u.id = $1::uuid`, id).Scan(
		&detail.User.ID, new(string), &detail.User.Status, &detail.User.EmailVerified,
		&detail.User.CreatedAt, &detail.User.WorkspaceCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return identityfacts.UserDetail{}, kernel.ErrNotFound
	}
	if err != nil {
		return identityfacts.UserDetail{}, err
	}
	var email string
	if err := s.db.QueryRow(ctx, `SELECT email FROM users WHERE id = $1::uuid`, id).Scan(&email); err != nil {
		return identityfacts.UserDetail{}, err
	}
	detail.User.MaskedEmail = adminMaskEmail(email)
	detail.User.CreatedAt = detail.User.CreatedAt.UTC()
	rows, err := s.db.Query(ctx, `
		SELECT wm.workspace_id::text, w.name, wm.role, wm.created_at, w.restricted_at IS NOT NULL
		FROM workspace_members wm JOIN workspaces w ON w.id = wm.workspace_id
		WHERE wm.user_id = $1::uuid ORDER BY wm.created_at, wm.workspace_id LIMIT 100`, id)
	if err != nil {
		return identityfacts.UserDetail{}, err
	}
	for rows.Next() {
		var item identityfacts.UserMembership
		if err := rows.Scan(&item.WorkspaceID, &item.WorkspaceName, &item.Role, &item.JoinedAt, &item.WorkspaceRestricted); err != nil {
			rows.Close()
			return identityfacts.UserDetail{}, err
		}
		item.JoinedAt = item.JoinedAt.UTC()
		detail.Memberships = append(detail.Memberships, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return identityfacts.UserDetail{}, err
	}
	rows.Close()
	rows, err = s.db.Query(ctx, `
		SELECT i.id::text, 'workspace', i.role, w.name, i.created_at, i.expires_at,
		       i.accepted_at, i.revoked_at, i.delivered_at, false
		FROM workspace_invitations i LEFT JOIN workspaces w ON w.id = i.workspace_id
		WHERE lower(i.email) = lower((SELECT email FROM users WHERE id = $1::uuid))
		ORDER BY i.created_at DESC, i.id DESC LIMIT 20`, id)
	if err != nil {
		return identityfacts.UserDetail{}, err
	}
	for rows.Next() {
		var item identityfacts.UserInvitationRecord
		if err := rows.Scan(&item.ID, &item.Kind, &item.Role, &item.WorkspaceName, &item.CreatedAt, &item.ExpiresAt, &item.AcceptedAt, &item.RevokedAt, &item.DeliveredAt, &item.DeliveryFailed); err != nil {
			rows.Close()
			return identityfacts.UserDetail{}, err
		}
		item.Status = invitationStatus(item.AcceptedAt, item.RevokedAt, item.ExpiresAt, time.Now())
		item.CreatedAt, item.ExpiresAt = item.CreatedAt.UTC(), item.ExpiresAt.UTC()
		item.AcceptedAt, item.RevokedAt, item.DeliveredAt = utcTime(item.AcceptedAt), utcTime(item.RevokedAt), utcTime(item.DeliveredAt)
		detail.Invitations = append(detail.Invitations, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return identityfacts.UserDetail{}, err
	}
	rows.Close()
	rows, err = s.db.Query(ctx, `SELECT created_at FROM audit_events WHERE actor_user_id = $1::uuid AND action = 'login' ORDER BY created_at DESC LIMIT 20`, id)
	if err != nil {
		return identityfacts.UserDetail{}, err
	}
	for rows.Next() {
		var at time.Time
		if err := rows.Scan(&at); err != nil {
			rows.Close()
			return identityfacts.UserDetail{}, err
		}
		detail.RecentLogins = append(detail.RecentLogins, at.UTC())
	}
	return detail, rows.Err()
}

func invitationStatus(accepted, revoked *time.Time, expires, now time.Time) string {
	switch {
	case accepted != nil:
		return "accepted"
	case revoked != nil:
		return "revoked"
	case !expires.After(now):
		return "expired"
	default:
		return "pending"
	}
}

func utcTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	result := value.UTC()
	return &result
}

func (s *PgxAuthService) SetUserStatus(ctx context.Context, actor, id string, disabled bool, reason string) (identityfacts.UserSummary, error) {
	if !validAdminUUID(id) || strings.TrimSpace(reason) == "" {
		return identityfacts.UserSummary{}, kernel.ErrInvalid
	}
	if len([]rune(reason)) > 500 {
		return identityfacts.UserSummary{}, kernel.ErrInvalid
	}
	var result identityfacts.UserSummary
	next := "active"
	action := "user_restore"
	if disabled {
		next, action = "disabled", "user_disable"
	}
	err := withinAdminTx(ctx, s.db, func(tx pgx.Tx) error {
		if err := checkAdminPermission(ctx, tx, actor, "user.manage"); err != nil {
			return err
		}
		var current string
		if err := tx.QueryRow(ctx, `SELECT status FROM users WHERE id = $1::uuid FOR UPDATE`, id).Scan(&current); errors.Is(err, pgx.ErrNoRows) {
			return kernel.ErrNotFound
		} else if err != nil {
			return err
		}
		if current == next {
			return kernel.ErrConflict
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET status = $1, updated_at = now() WHERE id = $2::uuid`, next, id); err != nil {
			return err
		}
		if disabled {
			if _, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at = now() WHERE user_id = $1::uuid AND revoked_at IS NULL`, id); err != nil {
				return err
			}
		}
		if err := insertAdminAudit(ctx, tx, actor, id, action, reason, "user"); err != nil {
			return err
		}
		return readUserSummary(ctx, tx, id, &result)
	})
	return result, err
}

func (s *PgxAuthService) checkPermission(ctx context.Context, actor, permission string) error {
	return checkAdminPermission(ctx, s.db, actor, permission)
}

func withinAdminTx(ctx context.Context, db PgxDB, fn func(pgx.Tx) error) error {
	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()
	if err = fn(tx); err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	return tx.Commit(ctx)
}

func readUserSummary(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id string, result *identityfacts.UserSummary) error {
	var email string
	err := q.QueryRow(ctx, `SELECT u.id::text, u.email, u.status, u.email_verified_at IS NOT NULL, u.created_at, (SELECT count(*)::int FROM workspace_members wm WHERE wm.user_id = u.id) FROM users u WHERE u.id = $1::uuid`, id).Scan(&result.ID, &email, &result.Status, &result.EmailVerified, &result.CreatedAt, &result.WorkspaceCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return kernel.ErrNotFound
	}
	result.MaskedEmail = adminMaskEmail(email)
	result.CreatedAt = result.CreatedAt.UTC()
	return err
}

func insertAdminAudit(ctx context.Context, tx interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, actor, resourceID, action, reason, domain string) error {
	metadata, _ := json.Marshal(map[string]any{"adminActorId": actor, "targetDomain": domain, "reason": reason})
	_, err := tx.Exec(ctx, `INSERT INTO audit_events (admin_actor_id, action, resource_type, resource_id, metadata) VALUES ($1::uuid, $2, $3, $4, $5::jsonb)`, actor, action, domain, resourceID, metadata)
	return err
}

func (s *PgxAuthService) ListAdminWorkspaces(ctx context.Context, actor, query, cursor string, limit int) (workspace.AdminWorkspacePage, error) {
	if limit < 1 || limit > 100 {
		return workspace.AdminWorkspacePage{}, kernel.ErrInvalid
	}
	if err := s.checkPermission(ctx, actor, "user.read"); err != nil {
		return workspace.AdminWorkspacePage{}, err
	}
	position, err := decodeAdminCursor(cursor)
	if err != nil {
		return workspace.AdminWorkspacePage{}, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT w.id::text, w.name, w.created_at,
		       count(wm.user_id)::int, w.restricted_at IS NOT NULL
		FROM workspaces w LEFT JOIN workspace_members wm ON wm.workspace_id = w.id
		WHERE ($1 = '' OR w.name ILIKE '%' || $1 || '%' OR w.id::text = $1)
		  AND ($2::timestamptz IS NULL OR (w.created_at, w.id) < ($2::timestamptz, $3::uuid))
		GROUP BY w.id
		ORDER BY w.created_at DESC, w.id DESC
		LIMIT $4`, strings.TrimSpace(query), nullableTime(position.CreatedAt), nullableID(position.ID), limit+1)
	if err != nil {
		return workspace.AdminWorkspacePage{}, err
	}
	defer rows.Close()
	page := workspace.AdminWorkspacePage{Items: []workspace.AdminWorkspaceSummary{}}
	for rows.Next() {
		var item workspace.AdminWorkspaceSummary
		if err := rows.Scan(&item.ID, &item.Name, &item.CreatedAt, &item.MemberCount, &item.Restricted); err != nil {
			return workspace.AdminWorkspacePage{}, err
		}
		item.CreatedAt = item.CreatedAt.UTC()
		page.Items = append(page.Items, item)
	}
	if err := rows.Err(); err != nil {
		return workspace.AdminWorkspacePage{}, err
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		tail := page.Items[len(page.Items)-1]
		next := encodeAdminCursor(tail.CreatedAt, tail.ID)
		page.PageInfo.NextCursor = &next
	}
	return page, nil
}

func (s *PgxAuthService) GetAdminWorkspace(ctx context.Context, actor, id string) (workspace.AdminWorkspaceDetail, error) {
	if !validAdminUUID(id) {
		return workspace.AdminWorkspaceDetail{}, kernel.ErrNotFound
	}
	if err := s.checkPermission(ctx, actor, "user.read"); err != nil {
		return workspace.AdminWorkspaceDetail{}, err
	}
	var detail workspace.AdminWorkspaceDetail
	detail.Members = []workspace.AdminWorkspaceMember{}
	detail.Usage = []workspace.UsageSummaryItem{}
	err := withinAdminTx(ctx, s.db, func(tx pgx.Tx) error { return readAdminWorkspace(ctx, tx, id, &detail) })
	return detail, err
}

func readAdminWorkspace(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}, id string, detail *workspace.AdminWorkspaceDetail) error {
	var restrictedAt *time.Time
	var reason, restrictedBy, restrictedEmail *string
	err := q.QueryRow(ctx, `
		SELECT w.id::text, w.name, w.created_at, count(wm.user_id)::int,
		       w.restricted_at, w.restriction_reason, w.restricted_by::text, a.email
		FROM workspaces w LEFT JOIN workspace_members wm ON wm.workspace_id = w.id
		LEFT JOIN admin_users a ON a.id = w.restricted_by
		WHERE w.id = $1::uuid GROUP BY w.id, a.email`, id).Scan(&detail.ID, &detail.Name, &detail.CreatedAt, &detail.MemberCount, &restrictedAt, &reason, &restrictedBy, &restrictedEmail)
	if errors.Is(err, pgx.ErrNoRows) {
		return kernel.ErrNotFound
	}
	if err != nil {
		return err
	}
	detail.CreatedAt = detail.CreatedAt.UTC()
	if restrictedAt != nil {
		detail.Restriction = &workspace.WorkspaceRestriction{RestrictedAt: restrictedAt.UTC(), Reason: stringValue(reason), RestrictedBy: stringValue(restrictedEmail)}
	}
	rows, err := q.Query(ctx, `
		SELECT u.id::text, u.email, wm.role, u.status, wm.created_at
		FROM workspace_members wm JOIN users u ON u.id = wm.user_id
		WHERE wm.workspace_id = $1::uuid ORDER BY wm.created_at, u.id LIMIT 100`, id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var item workspace.AdminWorkspaceMember
		var email string
		if err := rows.Scan(&item.UserID, &email, &item.Role, &item.Status, &item.JoinedAt); err != nil {
			rows.Close()
			return err
		}
		item.MaskedEmail = adminMaskEmail(email)
		item.JoinedAt = item.JoinedAt.UTC()
		detail.Members = append(detail.Members, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	detail.UsageSince = time.Now().UTC().Add(-30 * 24 * time.Hour).Truncate(time.Second)
	var balance, reserved int64
	if err := q.QueryRow(ctx, `SELECT COALESCE(balance, 0), (SELECT COALESCE(sum(amount), 0) FROM credit_reservations WHERE workspace_id = $1::uuid AND status = 'reserved') FROM credit_accounts WHERE workspace_id = $1::uuid`, id).Scan(&balance, &reserved); errors.Is(err, pgx.ErrNoRows) {
		balance, reserved = 0, 0
	} else if err != nil {
		return err
	}
	detail.Wallet = workspace.CreditsBalance{Available: strconv.FormatInt(balance, 10), Reserved: strconv.FormatInt(reserved, 10), RefundReserved: "0"}
	rows, err = q.Query(ctx, `SELECT reason, count(*)::int, COALESCE(sum(amount), 0) FROM credit_ledger WHERE workspace_id = $1::uuid AND created_at >= $2 GROUP BY reason ORDER BY reason LIMIT 100`, id, detail.UsageSince)
	if err != nil {
		return err
	}
	for rows.Next() {
		var item workspace.UsageSummaryItem
		var amount int64
		if err := rows.Scan(&item.Kind, &item.Entries, &amount); err != nil {
			rows.Close()
			return err
		}
		item.Amount = strconv.FormatInt(amount, 10)
		detail.Usage = append(detail.Usage, item)
	}
	return rows.Err()
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (s *PgxAuthService) SetWorkspaceRestriction(ctx context.Context, actor, id string, restricted bool, reason string) (workspace.AdminWorkspaceDetail, error) {
	if !validAdminUUID(id) || strings.TrimSpace(reason) == "" {
		return workspace.AdminWorkspaceDetail{}, kernel.ErrInvalid
	}
	if len([]rune(reason)) > 500 {
		return workspace.AdminWorkspaceDetail{}, kernel.ErrInvalid
	}
	var detail workspace.AdminWorkspaceDetail
	err := withinAdminTx(ctx, s.db, func(tx pgx.Tx) error {
		if err := checkAdminPermission(ctx, tx, actor, "user.manage"); err != nil {
			return err
		}
		var current bool
		if err := tx.QueryRow(ctx, `SELECT restricted_at IS NOT NULL FROM workspaces WHERE id = $1::uuid FOR UPDATE`, id).Scan(&current); errors.Is(err, pgx.ErrNoRows) {
			return kernel.ErrNotFound
		} else if err != nil {
			return err
		}
		if current == restricted {
			return kernel.ErrConflict
		}
		if restricted {
			if _, err := tx.Exec(ctx, `UPDATE workspaces SET restricted_at = now(), restriction_reason = $1, restricted_by = $2::uuid WHERE id = $3::uuid`, reason, actor, id); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE workspaces SET restricted_at = NULL, restriction_reason = NULL, restricted_by = NULL WHERE id = $1::uuid`, id); err != nil {
			return err
		}
		action := "workspace_unrestrict"
		if restricted {
			action = "workspace_restrict"
		}
		if err := insertAdminAudit(ctx, tx, actor, id, action, reason, "user"); err != nil {
			return err
		}
		return readAdminWorkspace(ctx, tx, id, &detail)
	})
	return detail, err
}
