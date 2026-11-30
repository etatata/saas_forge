package infra

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"saasforge.local/backend/internal/database"
	"saasforge.local/backend/internal/identity"
)

type adminAuthQueries interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}
type adminAuthStore struct{ db adminAuthQueries }

func NewAdminAuthService(pool *pgxpool.Pool, cfg identity.Config) (identity.AdminAuthService, error) {
	if pool == nil {
		return nil, errors.New("admin authentication database required")
	}
	return identity.NewAdminAuth(cfg, adminAuthStore{pool}, func(ctx context.Context, fn func(identity.AdminAuthStore) error) error {
		return database.WithinPgxTx(ctx, pool, func(tx pgx.Tx) error { return fn(adminAuthStore{tx}) })
	})
}

func adminAuthRecord(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return identity.ErrNotFound
	}
	return err
}
func adminTokenDigest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

const adminAccountState = "CASE WHEN NOT enabled THEN 'disabled' WHEN activation_required THEN 'pending' ELSE 'active' END"

func (s adminAuthStore) ReadAccount(ctx context.Context, domain identity.Domain, field, value string, lock bool) (identity.AccountRecord, error) {
	var a identity.AccountRecord
	if domain != identity.Admin {
		return a, identity.ErrUnauthenticated
	}
	if field != "id" && field != "email" {
		return a, identity.ErrInvalid
	}
	query := "SELECT id::text,email,COALESCE(password_hash,'')," + adminAccountState + ",security_version,email_verified_at,mfa_ciphertext,last_totp_counter,permissions FROM admin_users WHERE " + field + "=$1"
	if lock {
		query += " FOR UPDATE"
	}
	err := s.db.QueryRow(ctx, query, value).Scan(&a.ID, &a.Email, &a.PasswordHash, &a.Status, &a.SecurityVersion, &a.VerifiedAt, &a.MFACiphertext, &a.TOTPCounter, &a.Permissions)
	return a, adminAuthRecord(err)
}
func (s adminAuthStore) InsertAdmin(ctx context.Context, a identity.AdminProvisionRecord) error {
	result, err := s.db.Exec(ctx, `INSERT INTO admin_users(id,email,password_hash,mfa_ciphertext,permissions,enabled,activation_required,created_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (email) DO NOTHING`, a.ID, a.Email, a.PasswordHash, a.MFACiphertext, a.Permissions, a.Status != "disabled", a.ActivationRequired, a.CreatedAt)
	if err == nil && result.RowsAffected() == 0 {
		return identity.ErrConflict
	}
	return err
}
func (s adminAuthStore) AppendAudit(ctx context.Context, a identity.AuditRecord) error {
	details := map[string]any{"identityDomain": a.Domain}
	if a.ActorRef != "" {
		details["operatorRef"] = a.ActorRef
	}
	for k, v := range a.Details {
		details[k] = v
	}
	data, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `INSERT INTO identity_audit(id,actor_id,target_id,workspace_id,action,details)
 VALUES ($1,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,NULLIF($4,'')::uuid,$5,$6)`, a.ID, a.ActorID, a.TargetID, a.WorkspaceID, a.Action, data)
	return err
}
func (s adminAuthStore) IncrementBudget(ctx context.Context, d identity.Domain, bucket string, now, start time.Time) (int, error) {
	if d != identity.Admin {
		return 0, identity.ErrUnauthenticated
	}
	var n int
	err := s.db.QueryRow(ctx, `INSERT INTO admin_auth_budgets(bucket,attempts,started_at) VALUES ($1,1,$2)
 ON CONFLICT(bucket) DO UPDATE SET attempts=CASE WHEN admin_auth_budgets.started_at<$3 THEN 1 ELSE admin_auth_budgets.attempts+1 END,
 started_at=CASE WHEN admin_auth_budgets.started_at<$3 THEN $2 ELSE admin_auth_budgets.started_at END RETURNING attempts`, bucket, now, start).Scan(&n)
	return n, err
}
func (s adminAuthStore) ClearBudget(ctx context.Context, d identity.Domain, account, source string) error {
	if d != identity.Admin {
		return identity.ErrUnauthenticated
	}
	_, err := s.db.Exec(ctx, `WITH cleared AS (DELETE FROM admin_auth_budgets WHERE bucket=$1) UPDATE admin_auth_budgets SET attempts=GREATEST(attempts-1,0) WHERE bucket=$2`, account, source)
	return err
}
func (s adminAuthStore) SetTOTPCounter(ctx context.Context, id string, counter int64) error {
	_, err := s.db.Exec(ctx, "UPDATE admin_users SET last_totp_counter=$2 WHERE id=$1", id, counter)
	return err
}
func (s adminAuthStore) SetMFA(ctx context.Context, id string, secret []byte, counter int64) error {
	_, err := s.db.Exec(ctx, "UPDATE admin_users SET mfa_ciphertext=$2,last_totp_counter=$3 WHERE id=$1", id, secret, counter)
	return err
}
func (s adminAuthStore) SetPassword(ctx context.Context, d identity.Domain, id, hash string) error {
	if d != identity.Admin {
		return identity.ErrUnauthenticated
	}
	_, err := s.db.Exec(ctx, "UPDATE admin_users SET password_hash=$2 WHERE id=$1", id, hash)
	return err
}
func (s adminAuthStore) CreateSession(ctx context.Context, d identity.Domain, token, id string, version int64, now, expiry time.Time) error {
	if d != identity.Admin {
		return identity.ErrUnauthenticated
	}
	_, err := s.db.Exec(ctx, `INSERT INTO admin_sessions(token_hash,admin_user_id,security_version,created_at,expires_at) VALUES ($1,$2,$3,$4,$5)`, token, id, version, now, expiry)
	return err
}
func (s adminAuthStore) ReadSession(ctx context.Context, d identity.Domain, token string, at time.Time) (identity.SessionRecord, error) {
	var r identity.SessionRecord
	if d != identity.Admin {
		return r, identity.ErrUnauthenticated
	}
	err := s.db.QueryRow(ctx, `SELECT admin_user_id::text,security_version,expires_at,reauthenticated_at FROM admin_sessions WHERE token_hash=$1 AND revoked_at IS NULL AND expires_at>$2`, token, at).Scan(&r.UserID, &r.SecurityVersion, &r.ExpiresAt, &r.ReauthenticatedAt)
	return r, adminAuthRecord(err)
}
func (s adminAuthStore) SessionValid(ctx context.Context, d identity.Domain, token, id string, version int64, now time.Time) (bool, error) {
	if d != identity.Admin {
		return false, identity.ErrUnauthenticated
	}
	var valid bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM admin_sessions WHERE token_hash=$1 AND admin_user_id=$2 AND security_version=$3 AND revoked_at IS NULL AND expires_at>$4)`, token, id, version, now).Scan(&valid)
	return valid, err
}
func (s adminAuthStore) MarkReauthenticated(ctx context.Context, d identity.Domain, token, id string, version int64, now time.Time) (bool, error) {
	if d != identity.Admin {
		return false, identity.ErrUnauthenticated
	}
	tag, err := s.db.Exec(ctx, `UPDATE admin_sessions SET reauthenticated_at=$4 WHERE token_hash=$1 AND admin_user_id=$2 AND security_version=$3 AND revoked_at IS NULL AND expires_at>$4`, token, id, version, now)
	return tag.RowsAffected() == 1, err
}
func (s adminAuthStore) SessionFresh(ctx context.Context, d identity.Domain, token, id string, now, since time.Time) (bool, error) {
	if d != identity.Admin {
		return false, identity.ErrUnauthenticated
	}
	var fresh bool
	err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM admin_sessions s JOIN admin_users a ON a.id=s.admin_user_id
 WHERE s.token_hash=$1 AND s.admin_user_id=$2 AND s.revoked_at IS NULL AND s.expires_at>$3 AND s.reauthenticated_at>$4
 AND s.security_version=a.security_version AND a.enabled AND NOT a.activation_required AND a.email_verified_at IS NOT NULL)`, token, id, now, since).Scan(&fresh)
	return fresh, err
}
func (s adminAuthStore) RevokeSession(ctx context.Context, d identity.Domain, token string, now time.Time) error {
	if d != identity.Admin {
		return identity.ErrUnauthenticated
	}
	_, err := s.db.Exec(ctx, "UPDATE admin_sessions SET revoked_at=$2 WHERE token_hash=$1 AND revoked_at IS NULL", token, now)
	return err
}
func (s adminAuthStore) RevokeUserSessions(ctx context.Context, d identity.Domain, id string, now time.Time) error {
	if d != identity.Admin {
		return identity.ErrUnauthenticated
	}
	_, err := s.db.Exec(ctx, "UPDATE admin_sessions SET revoked_at=$2 WHERE admin_user_id=$1 AND revoked_at IS NULL", id, now)
	return err
}

// The caller holds the account lock. An invitation can be reissued after an
// expired link or permanently failed delivery. In-flight retries keep their link.
func (s adminAuthStore) BeginAdminEnrollment(ctx context.Context, id string, now time.Time) (bool, error) {
	tag, err := s.db.Exec(ctx, `UPDATE admin_users a SET activation_required=true WHERE a.id=$1
 AND NOT EXISTS(SELECT 1 FROM admin_auth_challenges c
 JOIN admin_auth_mail m ON m.token_hash=c.token_hash
 WHERE c.admin_user_id=a.id AND c.purpose='activate_admin' AND c.consumed_at IS NULL
 AND c.expires_at>$2 AND m.state <> 'failed')`, id, now)
	return tag.RowsAffected() == 1, err
}
