package infra

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
	"saasforge.local/backend/internal/database"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
)

type PgxDB interface {
	database.PgxBeginner
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type OAuthConfig struct {
	AllowedRedirects map[string]struct{}
}

type PgxAuthService struct {
	db    PgxDB
	oauth OAuthConfig
}

func NewPgxAuthService(db PgxDB) (*PgxAuthService, error) {
	return NewPgxAuthServiceWithConfig(db, OAuthConfig{})
}

func NewPgxAuthServiceWithConfig(db PgxDB, oauth OAuthConfig) (*PgxAuthService, error) {
	if db == nil {
		return nil, errors.New("identity database is required")
	}
	allowed := make(map[string]struct{}, len(oauth.AllowedRedirects))
	for redirect := range oauth.AllowedRedirects {
		if redirect = strings.TrimSpace(redirect); redirect != "" {
			allowed[redirect] = struct{}{}
		}
	}
	oauth.AllowedRedirects = allowed
	return &PgxAuthService{db: db, oauth: oauth}, nil
}

var _ identityusecase.AuthPort = (*PgxAuthService)(nil)
var _ identityusecase.RegistrationPort = (*PgxAuthService)(nil)
var _ identityusecase.RegistrationWithKeyPort = (*PgxAuthService)(nil)
var _ identityusecase.InvitedRegistrationPort = (*PgxAuthService)(nil)
var _ identityusecase.SessionPort = (*PgxAuthService)(nil)
var _ identityusecase.SecurityPort = (*PgxAuthService)(nil)
var _ identityusecase.EmailPort = (*PgxAuthService)(nil)
var _ identityusecase.ProfilePort = (*PgxAuthService)(nil)
var _ identityusecase.OAuthStatePort = (*PgxAuthService)(nil)
var _ identityusecase.SessionAuthenticator = (*PgxAuthService)(nil)
var _ PgxDB = (*pgxpool.Pool)(nil)

func (s *PgxAuthService) Register(email, password string) (identityusecase.User, error) {
	email = normalizeEmail(email)
	if email == "" || password == "" {
		return identityusecase.User{}, identityusecase.ErrInvalidCredentials
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return identityusecase.User{}, err
	}
	var user identityusecase.User
	var verified pgtype.Timestamptz
	err = s.db.QueryRow(context.Background(), `
		INSERT INTO users (email, password_hash)
		VALUES ($1, $2)
		RETURNING id::text, email, password_hash, email_verified_at`, email, string(hash)).Scan(&user.ID, &user.Email, &user.PasswordHash, &verified)
	if err != nil {
		return identityusecase.User{}, err
	}
	user.Verified = verified.Valid
	return user, nil
}

// RegisterWithKey creates a pending user and its verification notification in
// one transaction. A retry with the same key returns the original user after
// checking that the email and password payload match the first request.
func (s *PgxAuthService) RegisterWithKey(email, password, key, _ string) (identityusecase.User, error) {
	email = normalizeEmail(email)
	key = strings.TrimSpace(key)
	if email == "" || password == "" || key == "" {
		return identityusecase.User{}, identityusecase.ErrInvalidCredentials
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return identityusecase.User{}, err
	}
	var user identityusecase.User
	err = database.WithinPgxTx(context.Background(), s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, key); err != nil {
			return err
		}
		var receiptEmail, receiptHash, receiptUserID string
		err := tx.QueryRow(context.Background(), `SELECT email, password_hash, user_id::text FROM registration_receipts WHERE idempotency_key = $1 FOR UPDATE`, key).Scan(&receiptEmail, &receiptHash, &receiptUserID)
		if err == nil {
			if receiptEmail != email || bcrypt.CompareHashAndPassword([]byte(receiptHash), []byte(password)) != nil {
				return identityusecase.ErrConflict
			}
			var verified pgtype.Timestamptz
			if err := tx.QueryRow(context.Background(), `SELECT id::text, email, password_hash, email_verified_at FROM users WHERE id = $1::uuid`, receiptUserID).Scan(&user.ID, &user.Email, &user.PasswordHash, &verified); err != nil {
				return err
			}
			user.Verified = verified.Valid
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var verified pgtype.Timestamptz
		if err := tx.QueryRow(context.Background(), `INSERT INTO users (email, password_hash) VALUES ($1, $2) RETURNING id::text, email, password_hash, email_verified_at`, email, string(hash)).Scan(&user.ID, &user.Email, &user.PasswordHash, &verified); err != nil {
			return err
		}
		user.Verified = verified.Valid
		rawToken := randomID() + randomID()
		if _, err := tx.Exec(context.Background(), `INSERT INTO auth_tokens (user_id, email, kind, token_hash, expires_at, metadata) VALUES ($1::uuid, $2, 'verify_email', $3, $4, $5)`, user.ID, email, hashToken(rawToken), time.Now().Add(24*time.Hour), []byte(`{"registration":true}`)); err != nil {
			return err
		}
		payload, err := json.Marshal(map[string]string{"token": rawToken, "purpose": "verify_email"})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(context.Background(), `INSERT INTO notification_outbox (kind, locale, recipient, payload) VALUES ('identity.email_verification', 'zh-CN', $1, $2)`, email, payload); err != nil {
			return err
		}
		_, err = tx.Exec(context.Background(), `INSERT INTO registration_receipts (idempotency_key, email, user_id, password_hash) VALUES ($1, $2, $3::uuid, $4)`, key, email, user.ID, string(hash))
		return err
	})
	return user, err
}

func (s *PgxAuthService) RegisterInvited(email, password, token, key, _ string) (identityusecase.RegistrationResult, error) {
	email = normalizeEmail(email)
	key = strings.TrimSpace(key)
	if email == "" || password == "" || token == "" || key == "" {
		return identityusecase.RegistrationResult{}, identityusecase.ErrInvalidCredentials
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return identityusecase.RegistrationResult{}, err
	}
	tokenHash := hashToken(token)
	var result identityusecase.RegistrationResult
	err = database.WithinPgxTx(context.Background(), s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, key); err != nil {
			return err
		}
		var receiptEmail, receiptHash, receiptToken, rawResult string
		if err := tx.QueryRow(context.Background(), `SELECT email, password_hash, token_hash, result::text FROM registration_receipts WHERE idempotency_key = $1 FOR UPDATE`, key).Scan(&receiptEmail, &receiptHash, &receiptToken, &rawResult); err == nil {
			if receiptEmail != email || receiptToken != tokenHash || bcrypt.CompareHashAndPassword([]byte(receiptHash), []byte(password)) != nil {
				return identityusecase.ErrConflict
			}
			return json.Unmarshal([]byte(rawResult), &result)
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		var invitationID, workspaceID, role string
		if err := tx.QueryRow(context.Background(), `SELECT id::text, workspace_id::text, role FROM workspace_invitations WHERE email = $1 AND token_hash = $2 AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at > now() FOR UPDATE`, email, tokenHash).Scan(&invitationID, &workspaceID, &role); errors.Is(err, pgx.ErrNoRows) {
			return identityusecase.ErrInvalidCredentials
		} else if err != nil {
			return err
		}
		var user identityusecase.User
		var verified pgtype.Timestamptz
		if err := tx.QueryRow(context.Background(), `INSERT INTO users (email, password_hash, email_verified_at) VALUES ($1, $2, now()) RETURNING id::text, email, password_hash, email_verified_at`, email, string(hash)).Scan(&user.ID, &user.Email, &user.PasswordHash, &verified); err != nil {
			return err
		}
		if _, err := tx.Exec(context.Background(), `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1::uuid, $2::uuid, $3)`, workspaceID, user.ID, role); err != nil {
			return err
		}
		if _, err := tx.Exec(context.Background(), `UPDATE users SET default_workspace_id = $1::uuid WHERE id = $2::uuid`, workspaceID, user.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(context.Background(), `UPDATE workspace_invitations SET accepted_at = now() WHERE id = $1::uuid`, invitationID); err != nil {
			return err
		}
		result = identityusecase.RegistrationResult{UserID: user.ID, WorkspaceID: workspaceID, InitialAllowance: "not_configured"}
		raw, err := json.Marshal(result)
		if err != nil {
			return err
		}
		_, err = tx.Exec(context.Background(), `INSERT INTO registration_receipts (idempotency_key, email, user_id, password_hash, token_hash, result) VALUES ($1, $2, $3::uuid, $4, $5, $6)`, key, email, user.ID, string(hash), tokenHash, raw)
		return err
	})
	return result, err
}

func (s *PgxAuthService) Login(email, password string, now time.Time) (identityusecase.Session, error) {
	var session identityusecase.Session
	err := database.WithinPgxTx(context.Background(), s.db, func(tx pgx.Tx) error {
		var user identityusecase.User
		var status string
		err := tx.QueryRow(context.Background(), `SELECT id::text, email, password_hash, email_verified_at IS NOT NULL, status FROM users WHERE email = $1`, normalizeEmail(email)).Scan(&user.ID, &user.Email, &user.PasswordHash, &user.Verified, &status)
		if errors.Is(err, pgx.ErrNoRows) || err != nil {
			return identityusecase.ErrInvalidCredentials
		}
		if status == "active" && !user.Verified && bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) == nil {
			return identityusecase.ErrEmailVerificationRequired
		}
		if status != "active" || user.PasswordHash == "" || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
			return identityusecase.ErrInvalidCredentials
		}
		session, err = createSession(context.Background(), tx, user.ID, now)
		if err != nil {
			return err
		}
		return appendLoginAudit(context.Background(), tx, user.ID)
	})
	return session, err
}

func (s *PgxAuthService) AuthenticateSession(ctx context.Context, token string) (identityusecase.AuthenticatedSession, error) {
	if len(token) < 16 || len(token) > 128 {
		return identityusecase.AuthenticatedSession{}, identityusecase.ErrInvalidCredentials
	}
	var session identityusecase.AuthenticatedSession
	err := s.db.QueryRow(ctx, `
		SELECT s.user_id::text, u.email, s.expires_at
		FROM sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.revoked_at IS NULL AND s.expires_at > now()
		  AND u.status = 'active' AND u.email_verified_at IS NOT NULL AND s.security_version = u.security_version`, hashToken(token)).Scan(&session.UserID, &session.Email, &session.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return identityusecase.AuthenticatedSession{}, identityusecase.ErrInvalidCredentials
	}
	if err != nil {
		return identityusecase.AuthenticatedSession{}, err
	}
	return session, nil
}

type profileRowReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func readProfile(ctx context.Context, reader profileRowReader, userID string) (identityusecase.Profile, error) {
	var profile identityusecase.Profile
	err := reader.QueryRow(ctx, `
		SELECT id::text, email, nickname, ui_locale, profile_revision::text, avatar_version::text
		FROM users
		WHERE id = $1::uuid`, userID).Scan(
		&profile.UserID, &profile.Email, &profile.Nickname, &profile.UILocale,
		&profile.Revision, &profile.AvatarVersion,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return identityusecase.Profile{}, identityusecase.ErrProfileNotFound
	}
	if err != nil {
		return identityusecase.Profile{}, err
	}
	return profile, nil
}

func validProfileRevision(value string) bool {
	number, err := strconv.ParseInt(value, 10, 64)
	return err == nil && number >= 0 && strconv.FormatInt(number, 10) == value
}

func validateProfileInput(input identityusecase.ProfileInput) error {
	if !validProfileRevision(input.ExpectedRevision) || !utf8.ValidString(input.Nickname) || utf8.RuneCountInString(input.Nickname) > 80 || strings.ContainsFunc(input.Nickname, unicode.IsControl) || input.UILocale != "zh-CN" {
		return identityusecase.ErrProfileInvalid
	}
	return nil
}

func (s *PgxAuthService) GetProfile(ctx context.Context, token string) (identityusecase.Profile, error) {
	session, err := s.AuthenticateSession(ctx, token)
	if err != nil {
		return identityusecase.Profile{}, err
	}
	return readProfile(ctx, s.db, session.UserID)
}

func (s *PgxAuthService) UpdateProfile(ctx context.Context, token string, input identityusecase.ProfileInput) (identityusecase.Profile, error) {
	input.Nickname = strings.TrimSpace(input.Nickname)
	if err := validateProfileInput(input); err != nil {
		return identityusecase.Profile{}, err
	}
	expectedRevision, _ := strconv.ParseInt(input.ExpectedRevision, 10, 64)
	var result identityusecase.Profile
	err := database.WithinPgxTx(ctx, s.db, func(tx pgx.Tx) error {
		var userID string
		err := tx.QueryRow(ctx, `
			SELECT s.user_id::text
			FROM sessions s
			JOIN users u ON u.id = s.user_id
			WHERE s.token_hash = $1
			  AND s.revoked_at IS NULL
			  AND s.expires_at > now()
			  AND u.status = 'active'
			  AND u.email_verified_at IS NOT NULL
			  AND s.security_version = u.security_version
			FOR UPDATE`, hashToken(token)).Scan(&userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return identityusecase.ErrInvalidCredentials
		}
		if err != nil {
			return err
		}
		current, err := readProfile(ctx, tx, userID)
		if err != nil {
			return err
		}
		if current.Revision != input.ExpectedRevision {
			return identityusecase.ErrConflict
		}
		if _, err := tx.Exec(ctx, `
			UPDATE users
			SET nickname = $1, ui_locale = $2, profile_revision = profile_revision + 1, updated_at = now()
			WHERE id = $3::uuid AND profile_revision = $4`, input.Nickname, input.UILocale, userID, expectedRevision); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO audit_events (actor_user_id, action, resource_type, resource_id, metadata)
			VALUES ($1::uuid, 'profile_updated', 'user', $1::uuid, '{}'::jsonb)`, userID); err != nil {
			return err
		}
		result, err = readProfile(ctx, tx, userID)
		return err
	})
	return result, err
}

func (s *PgxAuthService) UploadAvatar(ctx context.Context, token, _ string, _ io.Reader) (identityusecase.Profile, error) {
	if _, err := s.AuthenticateSession(ctx, token); err != nil {
		return identityusecase.Profile{}, err
	}
	return identityusecase.Profile{}, identityusecase.ErrProfileAvatarUnavailable
}

func (s *PgxAuthService) ReadAvatar(ctx context.Context, token, _ string) ([]byte, error) {
	if _, err := s.AuthenticateSession(ctx, token); err != nil {
		return nil, err
	}
	return nil, identityusecase.ErrProfileAvatarUnavailable
}

// CheckAdminPermission reads the current permission set for a signed admin
// actor. The Admin API already verifies the signed session cookie before this
// callback runs, while this query prevents a stale permission set from
// authorizing platform configuration operations.
func (s *PgxAuthService) CheckAdminPermission(ctx context.Context, actor, permission string) (bool, error) {
	if s == nil || s.db == nil || strings.TrimSpace(actor) == "" || strings.TrimSpace(permission) == "" {
		return false, errors.New("admin permission check requires actor and permission")
	}
	var raw []byte
	var enabled bool
	err := s.db.QueryRow(ctx, `SELECT permissions, enabled FROM admin_users WHERE id = $1::uuid`, actor).Scan(&raw, &enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !enabled {
		return false, nil
	}
	var permissions []string
	if err := json.Unmarshal(raw, &permissions); err != nil {
		return false, err
	}
	for _, candidate := range permissions {
		if candidate == permission {
			return true, nil
		}
	}
	return false, nil
}

func (s *PgxAuthService) RequestMagicLink(email string, now time.Time) (string, error) {
	return s.issueToken(context.Background(), normalizeEmail(email), "magic_link", now.Add(15*time.Minute), nil)
}

func (s *PgxAuthService) ConsumeMagicLink(raw string, now time.Time) (identityusecase.Session, error) {
	var session identityusecase.Session
	err := database.WithinPgxTx(context.Background(), s.db, func(tx pgx.Tx) error {
		var email string
		err := tx.QueryRow(context.Background(), `
			UPDATE auth_tokens SET consumed_at = now()
			WHERE token_hash = $1 AND kind = 'magic_link' AND consumed_at IS NULL AND expires_at > $2
			RETURNING email`, hashToken(raw), now).Scan(&email)
		if errors.Is(err, pgx.ErrNoRows) || err != nil {
			return identityusecase.ErrTokenConsumed
		}
		var userID string
		var verified bool
		if err := tx.QueryRow(context.Background(), `SELECT id::text, email_verified_at IS NOT NULL FROM users WHERE email = $1`, normalizeEmail(email)).Scan(&userID, &verified); err != nil {
			return identityusecase.ErrInvalidCredentials
		}
		if !verified {
			return identityusecase.ErrEmailVerificationRequired
		}
		session, err = createSession(context.Background(), tx, userID, now)
		if err != nil {
			return err
		}
		return appendLoginAudit(context.Background(), tx, userID)
	})
	return session, err
}

func (s *PgxAuthService) Logout(token string) error {
	_, err := s.db.Exec(context.Background(), `UPDATE sessions SET revoked_at = now() WHERE token_hash = $1 AND revoked_at IS NULL`, hashToken(token))
	return err
}

func (s *PgxAuthService) Reauthenticate(token, password string, _ time.Time) error {
	var hash string
	err := s.db.QueryRow(context.Background(), `
		SELECT u.password_hash
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.revoked_at IS NULL AND s.expires_at > now()
		  AND u.status = 'active' AND s.security_version = u.security_version`, hashToken(token)).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) || err != nil || hash == "" || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return identityusecase.ErrInvalidCredentials
	}
	return nil
}

func (s *PgxAuthService) ChangePassword(token, currentPassword, newPassword string, now time.Time) error {
	if len([]byte(newPassword)) < 12 || len([]byte(newPassword)) > 72 {
		return identityusecase.ErrInvalidCredentials
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return database.WithinPgxTx(context.Background(), s.db, func(tx pgx.Tx) error {
		var userID, currentHash string
		if err := tx.QueryRow(context.Background(), `
			SELECT s.user_id::text, u.password_hash
			FROM sessions s JOIN users u ON u.id = s.user_id
			WHERE s.token_hash = $1 AND s.revoked_at IS NULL AND s.expires_at > $2
			  AND u.status = 'active' AND s.security_version = u.security_version
			FOR UPDATE`, hashToken(token), now).Scan(&userID, &currentHash); errors.Is(err, pgx.ErrNoRows) {
			return identityusecase.ErrInvalidCredentials
		} else if err != nil {
			return err
		}
		if bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(currentPassword)) != nil {
			return identityusecase.ErrInvalidCredentials
		}
		if _, err := tx.Exec(context.Background(), `UPDATE users SET password_hash = $1, updated_at = now() WHERE id = $2::uuid`, string(hash), userID); err != nil {
			return err
		}
		_, err = tx.Exec(context.Background(), `UPDATE sessions SET revoked_at = now() WHERE user_id = $1::uuid AND revoked_at IS NULL`, userID)
		return err
	})
}

func (s *PgxAuthService) RequestEmail(email, purpose string, now time.Time) error {
	if purpose != "verify_email" && purpose != "reset_password" {
		return identityusecase.ErrInvalidCredentials
	}
	email = normalizeEmail(email)
	var verified bool
	err := s.db.QueryRow(context.Background(), `SELECT email_verified_at IS NOT NULL FROM users WHERE email = $1`, email).Scan(&verified)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if (purpose == "verify_email" && verified) || (purpose == "reset_password" && !verified) {
		return nil
	}
	_, err = s.issueToken(context.Background(), email, purpose, now.Add(30*time.Minute), nil)
	return err
}

func (s *PgxAuthService) ConsumeEmail(token, purpose, newPassword string, now time.Time) error {
	if purpose != "verify_email" && purpose != "reset_password" {
		return identityusecase.ErrInvalidCredentials
	}
	var passwordHash []byte
	if purpose == "reset_password" {
		if len([]byte(newPassword)) < 12 || len([]byte(newPassword)) > 72 {
			return identityusecase.ErrInvalidCredentials
		}
		var err error
		passwordHash, err = bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
	}
	return database.WithinPgxTx(context.Background(), s.db, func(tx pgx.Tx) error {
		var userID string
		if err := tx.QueryRow(context.Background(), `
			UPDATE auth_tokens SET consumed_at = $1
			WHERE token_hash = $2 AND kind = $3 AND consumed_at IS NULL AND expires_at > $1
			RETURNING user_id::text`, now, hashToken(token), purpose).Scan(&userID); errors.Is(err, pgx.ErrNoRows) {
			return identityusecase.ErrTokenConsumed
		} else if err != nil {
			return err
		}
		if purpose == "verify_email" {
			if _, err := tx.Exec(context.Background(), `UPDATE users SET email_verified_at = COALESCE(email_verified_at, $1), updated_at = now() WHERE id = $2::uuid`, now, userID); err != nil {
				return err
			}
			return ensureDefaultWorkspace(context.Background(), tx, userID)
		}
		if _, err := tx.Exec(context.Background(), `UPDATE users SET password_hash = $1, updated_at = now() WHERE id = $2::uuid`, string(passwordHash), userID); err != nil {
			return err
		}
		_, err := tx.Exec(context.Background(), `UPDATE sessions SET revoked_at = $1 WHERE user_id = $2::uuid AND revoked_at IS NULL`, now, userID)
		return err
	})
}

func (s *PgxAuthService) BeginOAuth(provider, redirectURI, codeVerifier string, now time.Time) (string, error) {
	if provider != "google" && provider != "github" || strings.TrimSpace(redirectURI) == "" || strings.TrimSpace(codeVerifier) == "" {
		return "", errors.New("oauth state parameters are required")
	}
	if !s.redirectAllowed(redirectURI) {
		return "", errors.New("oauth redirect is not allowlisted")
	}
	raw := randomID() + randomID()
	metadata, err := json.Marshal(identityusecase.OAuthState{Provider: provider, RedirectURI: redirectURI, CodeVerifier: codeVerifier, ExpiresAt: now.Add(10 * time.Minute)})
	if err != nil {
		return "", err
	}
	if _, err := s.db.Exec(context.Background(), `INSERT INTO auth_tokens (email, kind, token_hash, expires_at, metadata) VALUES ($1, 'oauth_state', $2, $3, $4)`, "", hashToken(raw), now.Add(10*time.Minute), metadata); err != nil {
		return "", err
	}
	return raw, nil
}

func (s *PgxAuthService) redirectAllowed(redirectURI string) bool {
	if s == nil {
		return false
	}
	_, ok := s.oauth.AllowedRedirects[strings.TrimSpace(redirectURI)]
	return ok
}

func (s *PgxAuthService) CompleteOAuth(raw, provider, redirectURI, codeVerifier, email string, now time.Time) (identityusecase.Session, error) {
	return s.CompleteOAuthIdentity(raw, provider, redirectURI, codeVerifier, email, email, now)
}

func (s *PgxAuthService) CompleteOAuthIdentity(raw, provider, redirectURI, codeVerifier, subject, email string, now time.Time) (identityusecase.Session, error) {
	var session identityusecase.Session
	err := database.WithinPgxTx(context.Background(), s.db, func(tx pgx.Tx) error {
		var storedEmail string
		var rawMetadata []byte
		err := tx.QueryRow(context.Background(), `
			UPDATE auth_tokens SET consumed_at = now()
			WHERE token_hash = $1 AND kind = 'oauth_state' AND consumed_at IS NULL AND expires_at > $2
			RETURNING email, metadata`, hashToken(raw), now).Scan(&storedEmail, &rawMetadata)
		if errors.Is(err, pgx.ErrNoRows) || err != nil {
			return identityusecase.ErrTokenConsumed
		}
		var state identityusecase.OAuthState
		if err := json.Unmarshal(rawMetadata, &state); err != nil || state.Provider != provider || state.RedirectURI != redirectURI || state.CodeVerifier != codeVerifier {
			return identityusecase.ErrInvalidCredentials
		}
		subject = strings.TrimSpace(subject)
		email = normalizeEmail(email)
		if subject == "" {
			return identityusecase.ErrInvalidCredentials
		}
		if email == "" {
			email = normalizeEmail(storedEmail)
		}
		var userID string
		err = tx.QueryRow(context.Background(), `SELECT user_id::text FROM oauth_identities WHERE provider = $1 AND provider_subject = $2`, provider, subject).Scan(&userID)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(context.Background(), `SELECT id::text FROM users WHERE email = $1`, email).Scan(&userID)
			if errors.Is(err, pgx.ErrNoRows) {
				err = tx.QueryRow(context.Background(), `INSERT INTO users (email, email_verified_at) VALUES ($1, now()) RETURNING id::text`, email).Scan(&userID)
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(context.Background(), `INSERT INTO oauth_identities (user_id, provider, provider_subject, email) VALUES ($1::uuid, $2, $3, $4) ON CONFLICT (provider, provider_subject) DO NOTHING`, userID, provider, subject, email); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		session, err = createSession(context.Background(), tx, userID, now)
		if err != nil {
			return err
		}
		return appendLoginAudit(context.Background(), tx, userID)
	})
	return session, err
}

func (s *PgxAuthService) issueToken(ctx context.Context, email, kind string, expires time.Time, metadata []byte) (string, error) {
	if email == "" {
		return "", identityusecase.ErrInvalidCredentials
	}
	raw := randomID() + randomID()
	if metadata == nil {
		metadata = []byte(`{}`)
	}
	var err error
	if email == "" {
		_, err = s.db.Exec(ctx, `INSERT INTO auth_tokens (email, kind, token_hash, expires_at, metadata) VALUES ($1, $2, $3, $4, $5)`, email, kind, hashToken(raw), expires, metadata)
	} else {
		_, err = s.db.Exec(ctx, `
			INSERT INTO auth_tokens (user_id, email, kind, token_hash, expires_at, metadata)
			SELECT id, email, $2, $3, $4, $5 FROM users WHERE email = $1`, email, kind, hashToken(raw), expires, metadata)
	}
	return raw, err
}

func createSession(ctx context.Context, tx pgx.Tx, userID string, now time.Time) (identityusecase.Session, error) {
	raw := randomID()
	expires := now.Add(30 * 24 * time.Hour)
	tag, err := tx.Exec(ctx, `INSERT INTO sessions (user_id, token_hash, security_version, expires_at)
		SELECT id, $2, security_version, $3 FROM users WHERE id = $1::uuid AND status = 'active'`, userID, hashToken(raw), expires)
	if err != nil {
		return identityusecase.Session{}, fmt.Errorf("create session: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return identityusecase.Session{}, identityusecase.ErrInvalidCredentials
	}
	return identityusecase.Session{ID: raw, UserID: userID, ExpiresAt: expires}, nil
}

func appendLoginAudit(ctx context.Context, tx pgx.Tx, userID string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO audit_events (actor_user_id, action, resource_type, resource_id, metadata)
		VALUES ($1::uuid, 'login', 'user', $1::uuid, '{}'::jsonb)`, userID)
	return err
}

func ensureDefaultWorkspace(ctx context.Context, tx pgx.Tx, userID string) error {
	var workspaceID string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(default_workspace_id::text, '') FROM users WHERE id = $1::uuid FOR UPDATE`, userID).Scan(&workspaceID); err != nil {
		return err
	}
	if workspaceID != "" {
		return nil
	}
	if err := tx.QueryRow(ctx, `INSERT INTO workspaces (name, slug) VALUES ('我的空间', gen_random_uuid()::text) RETURNING id::text`).Scan(&workspaceID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1::uuid, $2::uuid, 'owner') ON CONFLICT (workspace_id, user_id) DO NOTHING`, workspaceID, userID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE users SET default_workspace_id = $1::uuid, updated_at = now() WHERE id = $2::uuid AND default_workspace_id IS NULL`, workspaceID, userID)
	return err
}

func normalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func randomID() string {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
