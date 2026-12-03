package identity

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
	"saasforge.local/backend/internal/kernel"
	"saasforge.local/backend/internal/workspace"
)

const passwordCost = 12

var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("unmatched-account-placeholder"), passwordCost)

func New(cfg Config) (*Service, error) {
	if cfg.Store == nil || cfg.Transact == nil {
		return nil, fmt.Errorf("identity store, transaction capability and 32-byte key are required")
	}
	return newIdentityService(cfg)
}

func newIdentityService(cfg Config) (*Service, error) {
	if len(cfg.Key) != 32 {
		return nil, fmt.Errorf("32-byte identity key required")
	}
	if !validOrigin(cfg.UserOrigin) || !validOrigin(cfg.AdminOrigin) || cfg.UserOrigin == cfg.AdminOrigin {
		return nil, fmt.Errorf("distinct valid frontend origins are required")
	}
	if cfg.Now == nil {
		cfg.Now = kernel.NowUTC
	}
	cfg.Key = append([]byte(nil), cfg.Key...)
	block, err := aes.NewCipher(cfg.Key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	for _, permission := range cfg.AllowedPermissions {
		if permission == "" || permission == "*" || allowed[permission] {
			return nil, ErrInvalid
		}
		allowed[permission] = true
	}
	service := &Service{cfg: cfg, cipher: aead, allowedPermissions: allowed}
	if service.cfg.Workspace == nil {
		service.cfg.Workspace = func(session Session, cap Store) *workspace.Service {
			return service.withStore(cap).NewWorkspaceService(session)
		}
	}
	return service, nil
}
func validOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	host := u.Hostname()
	return u.Scheme == "http" && (host == "localhost" || strings.HasSuffix(host, ".localhost") || host == "127.0.0.1" || host == "::1")
}
func normalizedEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	a, err := mail.ParseAddress(email)
	if err != nil || a.Address != email || len(email) > 254 {
		return "", ErrInvalid
	}
	return email, nil
}
func passwordHash(password string) (string, error) {
	if len(password) < 12 || len(password) > 72 {
		return "", ErrInvalid
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), passwordCost)
	return string(hash), err
}
func newToken() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("secure random unavailable")
	}
	return base64.RawURLEncoding.EncodeToString(b[:])
}
func digest(token string) string { h := sha256.Sum256([]byte(token)); return hex.EncodeToString(h[:]) }

func validateDomain(domain Domain) error {
	if domain != User && domain != Admin {
		return ErrUnauthenticated
	}
	return nil
}
func (s *Service) Origin(domain Domain) string {
	if domain == User {
		return s.cfg.UserOrigin
	}
	if domain == Admin {
		return s.cfg.AdminOrigin
	}
	return ""
}
func CookieName(domain Domain) string {
	if domain == Admin {
		return "saasforge_admin_session"
	}
	return "saasforge_session"
}
func CSRFName(domain Domain) string {
	return "saasforge_csrf"
}
func (s *Service) CSRFToken(domain Domain) string {
	body := newToken() + "." + strconv.FormatInt(s.cfg.Now().Add(30*time.Minute).Unix(), 10)
	return body + "." + s.signature(string(domain)+":"+body)
}
func (s *Service) signature(body string) string {
	h := hmac.New(sha256.New, s.cfg.Key)
	h.Write([]byte(body))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}
func (s *Service) ValidCSRF(domain Domain, token string) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 3 || len(token) > 256 {
		return false
	}
	expiry, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || expiry <= s.cfg.Now().Unix() || expiry > s.cfg.Now().Add(30*time.Minute).Unix() {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(parts[2]), []byte(s.signature(string(domain)+":"+parts[0]+"."+parts[1]))) == 1
}

func (s *Service) verifyRecordMFA(u AccountRecord, code string) (int64, error) {
	if len(u.MFACiphertext) < s.cipher.NonceSize() {
		return -1, ErrUnauthenticated
	}
	nonce := u.MFACiphertext[:s.cipher.NonceSize()]
	secret, err := s.cipher.Open(nil, nonce, u.MFACiphertext[s.cipher.NonceSize():], []byte("admin-mfa:"+u.ID))
	if err != nil {
		return -1, ErrUnauthenticated
	}
	counter := s.cfg.Now().Unix() / 30
	for _, c := range []int64{counter, counter - 1, counter + 1} {
		if c <= u.TOTPCounter {
			continue
		}
		valid, err := totp.ValidateCustom(code, string(secret), time.Unix(c*30, 0), totp.ValidateOpts{Period: 30, Skew: 0, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
		if err == nil && valid {
			return c, nil
		}
	}
	return -1, ErrUnauthenticated
}

type attemptBudget struct{ account, source string }

func (s *Service) recordBudget(ctx context.Context, domain Domain, purpose, email, client string) (attemptBudget, error) {
	keys := attemptBudget{s.signature(purpose + ":" + string(domain) + ":account:" + email), s.signature(purpose + ":" + string(domain) + ":source:" + client)}
	now := s.cfg.Now().UTC()
	start := now.Add(-15 * time.Minute)
	for _, item := range []struct {
		key   string
		limit int
	}{{keys.source, 20}, {keys.account, 5}} {
		count, err := s.authStore().IncrementBudget(ctx, domain, item.key, now, start)
		if err != nil {
			return keys, err
		}
		if count > item.limit {
			return keys, ErrRateLimited
		}
	}
	return keys, nil
}
func (s *Service) sessionCredentials(ctx context.Context, session Session) (AccountRecord, error) {
	return s.verifySession(ctx, session, false)
}

func (s *Service) Login(ctx context.Context, domain Domain, email, password, code, client string) (Session, string, error) {
	err := validateDomain(domain)
	if err != nil {
		return Session{}, "", err
	}
	email, err = normalizedEmail(email)
	if err != nil {
		return Session{}, "", ErrUnauthenticated
	}
	bucket, err := s.recordBudget(ctx, domain, "credentials", email, client)
	if err != nil {
		return Session{}, "", err
	}
	var result Session
	raw := newToken()
	err = s.transactAuth(ctx, func(tx AuthStore) error {
		u, err := tx.ReadAccount(ctx, domain, "email", email, true)
		if err == ErrNotFound {
			bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
			return ErrUnauthenticated
		}
		if err != nil {
			return err
		}
		if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil || u.Status != "active" {
			return ErrUnauthenticated
		}
		if domain == Admin {
			counter, err := s.verifyRecordMFA(u, code)
			if err != nil {
				return err
			}
			if err := tx.SetTOTPCounter(ctx, u.ID, counter); err != nil {
				return err
			}
		}
		if u.VerifiedAt == nil {
			return ErrEmailUnverified
		}
		now := s.cfg.Now().UTC().Truncate(time.Microsecond)
		expiry := now.Add(12 * time.Hour)
		if err := tx.CreateSession(ctx, domain, digest(raw), u.ID, u.SecurityVersion, now, expiry); err != nil {
			return err
		}
		if err := tx.ClearBudget(ctx, domain, bucket.account, bucket.source); err != nil {
			return err
		}
		if err := tx.AppendAudit(ctx, AuditRecord{ID: NewID(), Domain: domain, ActorID: u.ID, Action: "login"}); err != nil {
			return err
		}
		result = Session{UserID: u.ID, IdentityDomain: domain, Email: u.Email, Permissions: u.Permissions, ExpiresAt: expiry, digest: digest(raw)}
		return nil
	})
	if err != nil {
		return Session{}, "", err
	}
	return result, raw, nil
}

func (s *Service) Authenticate(ctx context.Context, domain Domain, token string) (Session, error) {
	err := validateDomain(domain)
	if err != nil || len(token) < 32 || len(token) > 128 {
		return Session{}, ErrUnauthenticated
	}
	stored, err := s.authStore().ReadSession(ctx, domain, digest(token), s.cfg.Now())
	uid, version, expires, reauth := stored.UserID, stored.SecurityVersion, stored.ExpiresAt, stored.ReauthenticatedAt
	if err == ErrNotFound {
		return Session{}, ErrUnauthenticated
	}
	if err != nil {
		return Session{}, err
	}
	u, err := s.authStore().ReadAccount(ctx, domain, "id", uid, false)
	if err == ErrNotFound {
		return Session{}, ErrUnauthenticated
	}
	if err != nil {
		return Session{}, err
	}
	if u.Status != "active" || u.VerifiedAt == nil || version != u.SecurityVersion {
		return Session{}, ErrUnauthenticated
	}
	result := Session{UserID: u.ID, IdentityDomain: domain, Email: u.Email, Permissions: u.Permissions, ExpiresAt: expires.UTC(), digest: digest(token)}
	if reauth != nil {
		utc := reauth.UTC()
		result.ReauthenticatedAt = &utc
	}
	return result, nil
}
func (s *Service) Logout(ctx context.Context, domain Domain, token string) error {
	err := validateDomain(domain)
	if err != nil {
		return err
	}
	err = s.authStore().RevokeSession(ctx, domain, digest(token), s.cfg.Now())
	return err
}

func (s *Service) Reauthenticate(ctx context.Context, session Session, password, code string) error {
	if session.IdentityDomain == Admin {
		return s.ReauthenticateAdminMFA(ctx, session, code)
	}
	err := validateDomain(session.IdentityDomain)
	if err != nil {
		return err
	}
	currentUser, err := s.sessionCredentials(ctx, session)
	if err != nil {
		return err
	}
	budget, err := s.recordBudget(ctx, session.IdentityDomain, "credentials", currentUser.Email, "session:"+session.digest)
	if err != nil {
		return err
	}
	return s.transactAuth(ctx, func(tx AuthStore) error {
		u, err := tx.ReadAccount(ctx, session.IdentityDomain, "id", session.UserID, true)
		if err != nil {
			return err
		}
		if u.Status != "active" || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
			return ErrUnauthenticated
		}
		updated, err := tx.MarkReauthenticated(ctx, session.IdentityDomain, session.digest, u.ID, u.SecurityVersion, s.cfg.Now())
		if err != nil {
			return err
		}
		if !updated {
			return ErrUnauthenticated
		}
		if err := tx.ClearBudget(ctx, session.IdentityDomain, budget.account, budget.source); err != nil {
			return err
		}
		return tx.AppendAudit(ctx, AuditRecord{ID: NewID(), Domain: session.IdentityDomain, ActorID: u.ID, Action: "reauthenticate"})
	})
}

func (s *Service) ReauthenticateAdminMFA(ctx context.Context, session Session, code string) error {
	if session.IdentityDomain != Admin {
		return ErrInvalid
	}
	currentUser, err := s.sessionCredentials(ctx, session)
	if err != nil {
		return err
	}
	budget, err := s.recordBudget(ctx, Admin, "credentials", currentUser.Email, "session:"+session.digest)
	if err != nil {
		return err
	}
	return s.transactAuth(ctx, func(tx AuthStore) error {
		u, err := tx.ReadAccount(ctx, Admin, "id", session.UserID, true)
		if err != nil {
			return err
		}
		if u.Status != "active" {
			return ErrUnauthenticated
		}
		counter, err := s.verifyRecordMFA(u, code)
		if err != nil {
			return err
		}
		if err := tx.SetTOTPCounter(ctx, u.ID, counter); err != nil {
			return err
		}
		updated, err := tx.MarkReauthenticated(ctx, Admin, session.digest, u.ID, u.SecurityVersion, s.cfg.Now())
		if err != nil {
			return err
		}
		if !updated {
			return ErrUnauthenticated
		}
		if err := tx.ClearBudget(ctx, Admin, budget.account, budget.source); err != nil {
			return err
		}
		return tx.AppendAudit(ctx, AuditRecord{ID: NewID(), Domain: Admin, ActorID: u.ID, Action: "reauthenticate"})
	})
}

const reauthenticationWindow = 5 * time.Minute

func (s *Service) RequireFresh(ctx context.Context, session Session) error {
	err := validateDomain(session.IdentityDomain)
	if err != nil {
		return err
	}
	now := s.cfg.Now()
	fresh, err := s.authStore().SessionFresh(ctx, session.IdentityDomain, session.digest, session.UserID, now, now.Add(-reauthenticationWindow))
	if err != nil {
		return err
	}
	if !fresh {
		return ErrReauthentication
	}
	return nil
}
func (s *Service) ChangePassword(ctx context.Context, session Session, current, next string) error {
	err := validateDomain(session.IdentityDomain)
	if err != nil {
		return err
	}
	if session.IdentityDomain == Admin {
		if err := s.RequireFresh(ctx, session); err != nil {
			return err
		}
	}
	currentUser, err := s.sessionCredentials(ctx, session)
	if err != nil {
		return err
	}
	budget, err := s.recordBudget(ctx, session.IdentityDomain, "credentials", currentUser.Email, "session:"+session.digest)
	if err != nil {
		return err
	}
	hash, err := passwordHash(next)
	if err != nil {
		return err
	}
	return s.transactAuth(ctx, func(tx AuthStore) error {
		u, err := tx.ReadAccount(ctx, session.IdentityDomain, "id", session.UserID, true)
		if err != nil {
			return err
		}
		if u.Status != "active" || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(current)) != nil {
			return ErrUnauthenticated
		}
		valid, err := tx.SessionValid(ctx, session.IdentityDomain, session.digest, session.UserID, u.SecurityVersion, s.cfg.Now())
		if err != nil {
			return err
		}
		if !valid {
			return ErrUnauthenticated
		}
		if session.IdentityDomain == Admin {
			fresh, err := tx.SessionFresh(ctx, Admin, session.digest, u.ID, s.cfg.Now(), s.cfg.Now().Add(-5*time.Minute))
			if err != nil {
				return err
			}
			if !fresh {
				return ErrReauthentication
			}
		}
		if err := tx.SetPassword(ctx, session.IdentityDomain, u.ID, hash); err != nil {
			return err
		}
		if err := tx.RevokeUserSessions(ctx, session.IdentityDomain, u.ID, s.cfg.Now()); err != nil {
			return err
		}
		if err := tx.ClearBudget(ctx, session.IdentityDomain, budget.account, budget.source); err != nil {
			return err
		}
		return tx.AppendAudit(ctx, AuditRecord{ID: NewID(), Domain: session.IdentityDomain, ActorID: u.ID, Action: "password_change"})
	})
}
func (s *Service) ProvisionAdmin(ctx context.Context, email, password string, permissions []string) (Enrollment, error) {
	return s.provisionAdmin(ctx, email, password, permissions, nil)
}

// ProvisionAdminPersisted persists enrollment before committing the account.
// The sink must durably save private material; errors roll back all database writes.
func (s *Service) ProvisionAdminPersisted(ctx context.Context, email, password string, permissions []string, persist func(Enrollment) error) (Enrollment, error) {
	if persist == nil {
		return Enrollment{}, ErrInvalid
	}
	return s.provisionAdmin(ctx, email, password, permissions, persist)
}
func (s *Service) provisionAdmin(ctx context.Context, email, password string, permissions []string, persist func(Enrollment) error) (Enrollment, error) {
	if s.cfg.OperatorRef == "" {
		return Enrollment{}, ErrForbidden
	}
	email, err := normalizedEmail(email)
	if err != nil {
		return Enrollment{}, err
	}
	hash, err := passwordHash(password)
	if err != nil {
		return Enrollment{}, err
	}
	if permissions == nil {
		permissions = []string{}
	}
	seen := map[string]bool{}
	for _, p := range permissions {
		if !s.allowedPermissions[p] || seen[p] {
			return Enrollment{}, ErrInvalid
		}
		seen[p] = true
	}
	uid := NewID()
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "SaaSForge Admin", AccountName: email})
	if err != nil {
		return Enrollment{}, err
	}
	nonce := make([]byte, s.cipher.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return Enrollment{}, err
	}
	encrypted := s.cipher.Seal(nonce, nonce, []byte(key.Secret()), []byte("admin-mfa:"+uid))
	err = s.transactAuth(ctx, func(tx AuthStore) error {
		if err := tx.InsertAdmin(ctx, AdminProvisionRecord{ID: uid, Email: email, PasswordHash: hash, MFACiphertext: encrypted, Permissions: permissions, Status: "active", CreatedAt: s.cfg.Now().UTC()}); err != nil {
			return err
		}
		if err := tx.AppendAudit(ctx, AuditRecord{ID: NewID(), Domain: Admin, ActorRef: s.cfg.OperatorRef, TargetID: uid, Action: "admin_provision"}); err != nil {
			return err
		}
		if err := s.queueEmailTx(ctx, tx, Admin, uid, "verify_email"); err != nil {
			return err
		}
		if persist != nil {
			return persist(Enrollment{UserID: uid, URI: key.URL()})
		}
		return nil
	})
	if err != nil {
		return Enrollment{}, err
	}
	enrollment := Enrollment{UserID: uid, URI: key.URL()}
	// A pending account is not treated as verified when the email transport is absent.
	return enrollment, nil
}
