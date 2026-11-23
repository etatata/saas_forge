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
	s.tokens[hash] = Token{Hash: hash, Email: provider, Kind: "oauth_state", ExpiresAt: now.Add(10 * time.Minute)}
	return raw, nil
}

func ValidatePKCE(codeVerifier, codeChallenge string) bool {
	sum := sha256.Sum256([]byte(codeVerifier))
	return strings.TrimRight(base64.RawURLEncoding.EncodeToString(sum[:]), "=") == strings.TrimRight(codeChallenge, "=")
}
