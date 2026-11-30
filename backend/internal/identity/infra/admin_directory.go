package infra

import (
	"context"
	"github.com/jackc/pgx/v5"
	"saasforge.local/backend/internal/identity"
	"time"
)

const directoryColumns = `a.id::text, a.email, ` + adminAccountState + `, a.permissions, a.created_at,
 (SELECT max(c.expires_at) FROM admin_auth_challenges c WHERE c.admin_user_id=a.id AND c.purpose='activate_admin' AND c.consumed_at IS NULL AND a.activation_required AND a.enabled),
 (SELECT max(l.occurred_at) FROM identity_audit l WHERE l.actor_id=a.id AND l.action='login' AND l.details->>'identityDomain'='admin')`

func scanDirectoryAccount(row pgx.CollectableRow) (identity.AdminAccount, error) {
	var a identity.AdminAccount
	err := row.Scan(&a.ID, &a.Email, &a.Status, &a.Permissions, &a.CreatedAt, &a.ActivationExpiresAt, &a.LastLoginAt)
	return a, err
}

func (s adminAuthStore) ListAdminAccounts(ctx context.Context, at time.Time, last string, limit int) ([]identity.AdminAccount, error) {
	rows, err := s.db.Query(ctx, `SELECT `+directoryColumns+` FROM admin_users a
 WHERE ($1::uuid IS NULL OR (a.created_at,a.id)<($2,$1::uuid))
 ORDER BY a.created_at DESC,a.id DESC LIMIT $3`, nullableID(last), at, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanDirectoryAccount)
}

func (s adminAuthStore) ReadAdminAccount(ctx context.Context, id string) (identity.AdminAccount, error) {
	rows, err := s.db.Query(ctx, `SELECT `+directoryColumns+` FROM admin_users a WHERE a.id=$1`, id)
	if err != nil {
		return identity.AdminAccount{}, err
	}
	account, err := pgx.CollectExactlyOneRow(rows, scanDirectoryAccount)
	return account, adminAuthRecord(err)
}

func (s adminAuthStore) ReadAdminAudit(ctx context.Context, id string) ([]identity.AdminAuditEntry, error) {
	rows, err := s.db.Query(ctx, `SELECT l.id::text,l.action,a.email,l.target_id::text,COALESCE(l.details->>'targetDomain','admin'),
 COALESCE(l.details->>'reason',''),l.details->'permissionsBefore',l.details->'permissionsAfter',l.occurred_at
 FROM identity_audit l LEFT JOIN admin_users a ON a.id=l.actor_id
 WHERE (l.actor_id=$1 OR l.target_id=$1) AND l.details->>'identityDomain'='admin'
 ORDER BY l.occurred_at DESC,l.id DESC LIMIT 20`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (identity.AdminAuditEntry, error) {
		var entry identity.AdminAuditEntry
		err := row.Scan(&entry.ID, &entry.Action, &entry.ActorEmail, &entry.TargetID, &entry.TargetDomain, &entry.Reason, &entry.PermissionsBefore, &entry.PermissionsAfter, &entry.OccurredAt)
		return entry, err
	})
}
