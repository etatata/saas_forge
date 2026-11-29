package usecase

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidCredentials        = errors.New("invalid credentials")
	ErrEmailVerificationRequired = errors.New("email verification required")
	ErrTokenExpired              = errors.New("token expired")
	ErrTokenConsumed             = errors.New("token consumed")
	ErrConflict                  = errors.New("conflict")
)

type User struct {
	ID, Email, PasswordHash string
	Verified                bool
}
type Token struct {
	Hash, Email, Kind string
	ExpiresAt         time.Time
	Consumed          bool
}
type Session struct {
	ID, UserID string
	ExpiresAt  time.Time
	Revoked    bool
}

type OAuthIdentity struct{ Provider, Subject, UserID string }

type AuthService struct {
	mu            sync.Mutex
	users         map[string]User
	tokens        map[string]Token
	sessions      map[string]Session
	oauth         map[string]OAuthState
	identities    map[string]OAuthIdentity
	registrations map[string]registrationReceipt
	workspaces    map[string]Workspace
}

type registrationReceipt struct {
	Email string
	User  User
}

// Workspace is the minimal onboarding record kept by the in-memory identity
// service. Persistent implementations use the canonical workspace tables.
type Workspace struct {
	ID, UserID, Role string
}

func NewAuthService() *AuthService {
	return &AuthService{users: map[string]User{}, tokens: map[string]Token{}, sessions: map[string]Session{}, oauth: map[string]OAuthState{}, identities: map[string]OAuthIdentity{}, registrations: map[string]registrationReceipt{}, workspaces: map[string]Workspace{}}
}

func (s *AuthService) Register(email, password string) (User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.registerLocked(email, password)
}

func (s *AuthService) RegisterWithKey(email, password, key, _ string) (User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	key = strings.TrimSpace(key)
	if email == "" || password == "" || key == "" {
		return User{}, ErrInvalidCredentials
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if receipt, exists := s.registrations[key]; exists {
		if receipt.Email != email || bcrypt.CompareHashAndPassword([]byte(receipt.User.PasswordHash), []byte(password)) != nil {
			return User{}, ErrConflict
		}
		return receipt.User, nil
	}
	user, err := s.registerLocked(email, password)
	if err != nil {
		return User{}, err
	}
	s.registrations[key] = registrationReceipt{Email: email, User: user}
	return user, nil
}

func (s *AuthService) registerLocked(email, password string) (User, error) {
	if _, exists := s.users[email]; exists {
		return User{}, errors.New("email already registered")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, err
	}
	user := User{ID: randomID(), Email: email, PasswordHash: string(hash)}
	s.users[email] = user
	return user, nil
}

func (s *AuthService) Login(email, password string, now time.Time) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.users[strings.ToLower(strings.TrimSpace(email))]
	if !ok || !user.Verified {
		if ok && !user.Verified {
			return Session{}, ErrEmailVerificationRequired
		}
		return Session{}, ErrInvalidCredentials
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return Session{}, ErrInvalidCredentials
	}
	session := Session{ID: randomID(), UserID: user.ID, ExpiresAt: now.Add(30 * 24 * time.Hour)}
	s.sessions[session.ID] = session
	return session, nil
}

func (s *AuthService) Logout(sessionID string) error {
	s.RevokeSession(sessionID)
	return nil
}

func (s *AuthService) Reauthenticate(sessionID, password string, _ time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[sessionID]
	if !ok || session.Revoked || time.Now().After(session.ExpiresAt) {
		return ErrInvalidCredentials
	}
	for _, user := range s.users {
		if user.ID == session.UserID && bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) == nil {
			return nil
		}
	}
	return ErrInvalidCredentials
}

func (s *AuthService) ChangePassword(sessionID, currentPassword, newPassword string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[sessionID]
	if !ok || session.Revoked || now.After(session.ExpiresAt) {
		return ErrInvalidCredentials
	}
	email := ""
	for candidate, user := range s.users {
		if user.ID == session.UserID {
			if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(currentPassword)) != nil {
				return ErrInvalidCredentials
			}
			email = candidate
			break
		}
	}
	if email == "" || len([]byte(newPassword)) < 12 || len([]byte(newPassword)) > 72 {
		return ErrInvalidCredentials
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	user := s.users[email]
	user.PasswordHash = string(hash)
	s.users[email] = user
	for id, candidate := range s.sessions {
		if candidate.UserID == session.UserID {
			candidate.Revoked = true
			s.sessions[id] = candidate
		}
	}
	return nil
}

func (s *AuthService) RequestEmail(email, purpose string, now time.Time) error {
	var kind string
	switch purpose {
	case "verify_email", "reset_password":
		kind = purpose
	default:
		return ErrInvalidCredentials
	}
	_, err := s.issueAccountToken(email, kind, now, 30*time.Minute)
	return err
}

func (s *AuthService) ConsumeEmail(token, purpose, newPassword string, now time.Time) error {
	switch purpose {
	case "verify_email":
		return s.VerifyEmail(token, now)
	case "reset_password":
		return s.ResetPassword(token, newPassword, now)
	default:
		return ErrInvalidCredentials
	}
}

func (s *AuthService) RequestMagicLink(email string, now time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	token := randomID() + randomID()
	s.tokens[hashToken(token)] = Token{Hash: hashToken(token), Email: strings.ToLower(strings.TrimSpace(email)), Kind: "magic_link", ExpiresAt: now.Add(15 * time.Minute)}
	return token, nil
}

func (s *AuthService) RequestEmailVerification(email string, now time.Time) (string, error) {
	return s.issueAccountToken(email, "verify_email", now, 24*time.Hour)
}

func (s *AuthService) VerifyEmail(raw string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	token, ok := s.tokens[hashToken(raw)]
	if !ok || token.Consumed {
		return ErrTokenConsumed
	}
	if now.After(token.ExpiresAt) {
		return ErrTokenExpired
	}
	if token.Kind != "verify_email" {
		return ErrInvalidCredentials
	}
	user, ok := s.users[token.Email]
	if !ok {
		return ErrInvalidCredentials
	}
	user.Verified = true
	s.users[token.Email] = user
	if _, exists := s.workspaces[user.ID]; !exists {
		s.workspaces[user.ID] = Workspace{ID: randomID(), UserID: user.ID, Role: "owner"}
	}
	token.Consumed = true
	s.tokens[token.Hash] = token
	return nil
}

func (s *AuthService) WorkspaceForUser(userID string) (Workspace, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	workspace, ok := s.workspaces[userID]
	return workspace, ok
}

func (s *AuthService) RequestPasswordReset(email string, now time.Time) (string, error) {
	return s.issueAccountToken(email, "reset_password", now, 30*time.Minute)
}

func (s *AuthService) ResetPassword(raw, password string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	token, ok := s.tokens[hashToken(raw)]
	if !ok || token.Consumed {
		return ErrTokenConsumed
	}
	if now.After(token.ExpiresAt) {
		return ErrTokenExpired
	}
	if token.Kind != "reset_password" {
		return ErrInvalidCredentials
	}
	user, ok := s.users[token.Email]
	if !ok {
		return ErrInvalidCredentials
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	user.PasswordHash = string(hash)
	s.users[token.Email] = user
	token.Consumed = true
	s.tokens[token.Hash] = token
	return nil
}

func (s *AuthService) issueAccountToken(email, kind string, now time.Time, lifetime time.Duration) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.users[email]; !ok {
		return "", ErrInvalidCredentials
	}
	raw := randomID() + randomID()
	s.tokens[hashToken(raw)] = Token{Hash: hashToken(raw), Email: email, Kind: kind, ExpiresAt: now.Add(lifetime)}
	return raw, nil
}

func (s *AuthService) ConsumeMagicLink(raw string, now time.Time) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	token, ok := s.tokens[hashToken(raw)]
	if !ok || token.Consumed {
		return Session{}, ErrTokenConsumed
	}
	if now.After(token.ExpiresAt) {
		return Session{}, ErrTokenExpired
	}
	user, ok := s.users[token.Email]
	if !ok {
		return Session{}, ErrInvalidCredentials
	}
	if !user.Verified {
		return Session{}, ErrEmailVerificationRequired
	}
	token.Consumed = true
	s.tokens[token.Hash] = token
	session := Session{ID: randomID(), UserID: user.ID, ExpiresAt: now.Add(30 * 24 * time.Hour)}
	s.sessions[session.ID] = session
	return session, nil
}

func (s *AuthService) RevokeSession(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[id]
	if ok {
		session.Revoked = true
		s.sessions[id] = session
	}
}

func (s *AuthService) ValidateSession(id string, now time.Time) (Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[id]
	return session, ok && !session.Revoked && now.Before(session.ExpiresAt)
}

func (s *AuthService) AuthenticateSession(_ context.Context, id string) (AuthenticatedSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[id]
	if !ok || session.Revoked || !time.Now().Before(session.ExpiresAt) {
		return AuthenticatedSession{}, ErrInvalidCredentials
	}
	var email string
	for candidate := range s.users {
		user := s.users[candidate]
		if user.ID == session.UserID {
			if !user.Verified {
				return AuthenticatedSession{}, ErrEmailVerificationRequired
			}
			email = user.Email
			break
		}
	}
	return AuthenticatedSession{UserID: session.UserID, Email: email, ExpiresAt: session.ExpiresAt}, nil
}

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
