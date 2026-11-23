package usecase

import (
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
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrTokenExpired       = errors.New("token expired")
	ErrTokenConsumed      = errors.New("token consumed")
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

type AuthService struct {
	mu       sync.Mutex
	users    map[string]User
	tokens   map[string]Token
	sessions map[string]Session
	oauth    map[string]OAuthState
}

func NewAuthService() *AuthService {
	return &AuthService{users: map[string]User{}, tokens: map[string]Token{}, sessions: map[string]Session{}, oauth: map[string]OAuthState{}}
}

func (s *AuthService) Register(email, password string) (User, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	s.mu.Lock()
	defer s.mu.Unlock()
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
	if !ok || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return Session{}, ErrInvalidCredentials
	}
	session := Session{ID: randomID(), UserID: user.ID, ExpiresAt: now.Add(30 * 24 * time.Hour)}
	s.sessions[session.ID] = session
	return session, nil
}

func (s *AuthService) RequestMagicLink(email string, now time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	token := randomID() + randomID()
	s.tokens[hashToken(token)] = Token{Hash: hashToken(token), Email: strings.ToLower(strings.TrimSpace(email)), Kind: "magic_link", ExpiresAt: now.Add(15 * time.Minute)}
	return token, nil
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
