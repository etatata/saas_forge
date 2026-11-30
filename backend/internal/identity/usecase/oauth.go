package usecase

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"
)

type OAuthState struct {
	Provider     string
	RedirectURI  string
	CodeVerifier string
	ExpiresAt    time.Time
	Consumed     bool
}

type OAuthAuthorizationPort interface {
	URL(redirectURI, verifier, state string) (string, error)
}

func (s *AuthService) BeginOAuth(provider, redirectURI, codeVerifier string, now time.Time) (string, error) {
	if provider != "google" && provider != "github" {
		return "", errors.New("unsupported oauth provider")
	}
	if redirectURI == "" || codeVerifier == "" {
		return "", errors.New("oauth state parameters are required")
	}
	raw := randomID() + randomID()
	hash := hashToken(raw)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.oauth[hash] = OAuthState{Provider: provider, RedirectURI: redirectURI, CodeVerifier: codeVerifier, ExpiresAt: now.Add(10 * time.Minute)}
	return raw, nil
}

func (s *AuthService) CompleteOAuth(raw, provider, redirectURI, codeVerifier, email string, now time.Time) (Session, error) {
	return s.CompleteOAuthIdentity(raw, provider, redirectURI, codeVerifier, email, email, now)
}

func (s *AuthService) CompleteOAuthIdentity(raw, provider, redirectURI, codeVerifier, subject, email string, now time.Time) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.oauth[hashToken(raw)]
	if !ok || state.Consumed {
		return Session{}, ErrTokenConsumed
	}
	if now.After(state.ExpiresAt) {
		return Session{}, ErrTokenExpired
	}
	if state.Provider != provider || state.RedirectURI != redirectURI || state.CodeVerifier != codeVerifier {
		return Session{}, ErrInvalidCredentials
	}
	state.Consumed = true
	s.oauth[hashToken(raw)] = state
	email = strings.ToLower(strings.TrimSpace(email))
	user, ok := s.users[email]
	if !ok {
		user = User{ID: randomID(), Email: email, Verified: true}
		s.users[email] = user
	}
	if strings.TrimSpace(subject) == "" {
		return Session{}, ErrInvalidCredentials
	}
	s.identities[provider+":"+subject] = OAuthIdentity{Provider: provider, Subject: subject, UserID: user.ID}
	session := Session{ID: randomID(), UserID: user.ID, ExpiresAt: now.Add(30 * 24 * time.Hour)}
	s.sessions[session.ID] = session
	return session, nil
}

func ValidatePKCE(codeVerifier, codeChallenge string) bool {
	sum := sha256.Sum256([]byte(codeVerifier))
	return strings.TrimRight(base64.RawURLEncoding.EncodeToString(sum[:]), "=") == strings.TrimRight(codeChallenge, "=")
}
