package identity

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"
)

var (
	ErrOAuthConfig = errors.New("invalid OAuth provider configuration")
	ErrOAuthState  = errors.New("invalid or expired OAuth state")
)

type OAuthConfig struct {
	Provider              string
	Enabled               bool
	ClientID              string
	ClientSecretRef       string
	Issuer                string
	AuthorizationEndpoint string
	TokenEndpoint         string
	UserInfoEndpoint      string
	Scope                 string
	RedirectAllowlist     []string
}

func (c OAuthConfig) Validate() error {
	if c.Provider != "google" || c.ClientID == "" || c.ClientSecretRef == "" || c.Issuer == "" || len(c.RedirectAllowlist) == 0 {
		return ErrOAuthConfig
	}
	for _, redirect := range c.RedirectAllowlist {
		u, err := url.Parse(redirect)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
			return ErrOAuthConfig
		}
	}
	return nil
}

type OAuthRegistry struct {
	mu       sync.RWMutex
	revision int64
	config   OAuthConfig
	states   map[string]oauthState
}
type oauthState struct {
	provider, redirect, verifier string
	revision                     int64
	expires                      time.Time
	consumed                     bool
}

func (r *OAuthRegistry) Replace(revision int64, config OAuthConfig) error {
	if r == nil || revision < 1 || config.Validate() != nil {
		return ErrOAuthConfig
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if revision < r.revision {
		return ErrOAuthConfig
	}
	r.revision, r.config = revision, config
	if r.states == nil {
		r.states = map[string]oauthState{}
	}
	return nil
}

func (r *OAuthRegistry) Begin(provider, redirect, verifier string, now time.Time, lifetime time.Duration) (string, int64, error) {
	if r == nil || provider == "" || redirect == "" || verifier == "" || lifetime <= 0 || lifetime > 10*time.Minute {
		return "", 0, ErrOAuthState
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.revision < 1 || !r.config.Enabled || provider != r.config.Provider || !allowedRedirect(r.config.RedirectAllowlist, redirect) {
		return "", 0, ErrOAuthState
	}
	stateBytes := make([]byte, 24)
	if _, err := rand.Read(stateBytes); err != nil {
		return "", 0, ErrOAuthState
	}
	state := base64.RawURLEncoding.EncodeToString(stateBytes)
	if r.states == nil {
		r.states = map[string]oauthState{}
	}
	r.states[state] = oauthState{provider: provider, redirect: redirect, verifier: verifier, revision: r.revision, expires: now.Add(lifetime)}
	return state, r.revision, nil
}

func (r *OAuthRegistry) Consume(state, provider, redirect, verifier string, revision int64, now time.Time) error {
	if r == nil || state == "" {
		return ErrOAuthState
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	record, ok := r.states[state]
	if !ok || record.consumed || !now.Before(record.expires) || record.provider != provider || record.redirect != redirect || record.verifier != verifier || record.revision != revision {
		return ErrOAuthState
	}
	record.consumed = true
	r.states[state] = record
	return nil
}

func allowedRedirect(allowlist []string, redirect string) bool {
	for _, allowed := range allowlist {
		if strings.TrimSpace(allowed) == redirect {
			return true
		}
	}
	return false
}
