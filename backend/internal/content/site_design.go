package content

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

type SiteDesignStatus string

const (
	SiteDesignDraft             SiteDesignStatus = "draft"
	SiteDesignPendingValidation SiteDesignStatus = "pending_validation"
	SiteDesignPublished         SiteDesignStatus = "published"
	SiteDesignRevoked           SiteDesignStatus = "revoked"
	SiteDesignRolledBack        SiteDesignStatus = "rolled_back"
)

type SiteDesignScope struct{ Environment, ScopeType, ScopeID, Locale string }
type SiteDesignConfig struct {
	ID string
	SiteDesignScope
	ThemeKey         string
	TemplateKey      string
	Status           SiteDesignStatus
	Version          int64
	EffectiveAt      *time.Time
	ActorID          string
	Reason           string
	IdempotencyKey   string
	PreviewRevokedAt *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}
type PublicSiteDesign struct {
	Locale, ThemeKey, TemplateKey string
	Version                       int64
}
type SiteDesignAudit struct {
	Action                 string
	Config                 SiteDesignConfig
	Result, IdempotencyKey string
	At                     time.Time
}
type SiteDesignPreview struct {
	Token     string
	Scope     SiteDesignScope
	Version   int64
	ExpiresAt time.Time
	Revoked   bool
}

var validLocales = map[string]bool{"zh-CN": true, "en-US": true}
var validScopes = map[string]bool{"global": true, "workspace": true}
var validThemes = map[string]bool{"saasforge-default": true, "saasforge-midnight": true}
var validTemplates = map[string]bool{"default": true}

func ValidateSiteDesign(config SiteDesignConfig) error {
	if config.Environment == "" || !validScopes[config.ScopeType] || config.ScopeID == "" || !validLocales[config.Locale] {
		return errors.New("site design scope is invalid")
	}
	if !validThemes[config.ThemeKey] {
		return fmt.Errorf("unknown theme key: %s", config.ThemeKey)
	}
	if !validTemplates[config.TemplateKey] {
		return fmt.Errorf("unknown template key: %s", config.TemplateKey)
	}
	if config.Version < 1 || config.IdempotencyKey == "" {
		return errors.New("site design version and idempotency key are required")
	}
	return nil
}

type SiteDesignService struct {
	mu         sync.RWMutex
	configs    map[string][]SiteDesignConfig
	idempotent map[string]SiteDesignConfig
	audits     []SiteDesignAudit
}

func NewSiteDesignService() *SiteDesignService {
	return &SiteDesignService{configs: map[string][]SiteDesignConfig{}, idempotent: map[string]SiteDesignConfig{}}
}
func scopeKey(scope SiteDesignScope) string {
	return strings.Join([]string{scope.Environment, scope.ScopeType, scope.ScopeID, scope.Locale}, ":")
}

func (s *SiteDesignService) SaveDraft(config SiteDesignConfig) (SiteDesignConfig, error) {
	if err := ValidateSiteDesign(config); err != nil {
		return SiteDesignConfig{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	config.Status, config.UpdatedAt = SiteDesignDraft, time.Now().UTC()
	config.CreatedAt = config.UpdatedAt
	key := scopeKey(config.SiteDesignScope)
	s.configs[key] = append(s.configs[key], config)
	s.audits = append(s.audits, SiteDesignAudit{Action: "draft", Config: config, Result: "saved", IdempotencyKey: config.IdempotencyKey, At: config.UpdatedAt})
	return config, nil
}

func (s *SiteDesignService) Validate(config SiteDesignConfig) (SiteDesignConfig, error) {
	if err := ValidateSiteDesign(config); err != nil {
		return SiteDesignConfig{}, err
	}
	config.Status = SiteDesignPendingValidation
	return config, nil
}

func (s *SiteDesignService) Publish(config SiteDesignConfig) (SiteDesignConfig, error) {
	if err := ValidateSiteDesign(config); err != nil {
		return SiteDesignConfig{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := scopeKey(config.SiteDesignScope)
	if previous, ok := s.idempotent[key+":"+config.IdempotencyKey]; ok {
		return previous, nil
	}
	for i := range s.configs[key] {
		if s.configs[key][i].Status == SiteDesignPublished {
			s.configs[key][i].Status = SiteDesignRevoked
		}
	}
	now := time.Now().UTC()
	config.Status, config.EffectiveAt, config.UpdatedAt = SiteDesignPublished, &now, now
	s.configs[key] = append(s.configs[key], config)
	s.idempotent[key+":"+config.IdempotencyKey] = config
	s.audits = append(s.audits, SiteDesignAudit{Action: "publish", Config: config, Result: "published", IdempotencyKey: config.IdempotencyKey, At: now})
	return config, nil
}

func (s *SiteDesignService) Revoke(scope SiteDesignScope, actor, reason, idempotencyKey string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := scopeKey(scope)
	items := s.configs[key]
	found := false
	for i := range items {
		if items[i].Status == SiteDesignPublished {
			items[i].Status, found = SiteDesignRevoked, true
		}
	}
	if !found {
		return errors.New("published site design not found")
	}
	s.configs[key] = items
	item := items[len(items)-1]
	item.ActorID, item.Reason, item.IdempotencyKey = actor, reason, idempotencyKey
	s.audits = append(s.audits, SiteDesignAudit{Action: "revoke", Config: item, Result: "revoked", IdempotencyKey: idempotencyKey, At: time.Now().UTC()})
	return nil
}

func (s *SiteDesignService) Rollback(scope SiteDesignScope, version int64, actor, reason, idempotencyKey string) (SiteDesignConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := scopeKey(scope)
	for _, item := range s.configs[key] {
		if item.Version == version && (item.Status == SiteDesignPublished || item.Status == SiteDesignRevoked || item.Status == SiteDesignRolledBack) {
			now := time.Now().UTC()
			item.ID, item.ActorID, item.Reason, item.Status, item.EffectiveAt, item.UpdatedAt, item.IdempotencyKey = "", actor, reason, SiteDesignRolledBack, &now, now, idempotencyKey
			item.Version = s.nextVersion(itemsForScope(s.configs[key]))
			s.configs[key] = append(s.configs[key], item)
			s.audits = append(s.audits, SiteDesignAudit{Action: "rollback", Config: item, Result: "rolled_back", IdempotencyKey: idempotencyKey, At: now})
			return item, nil
		}
	}
	return SiteDesignConfig{}, errors.New("rollback version not found")
}

func itemsForScope(items []SiteDesignConfig) []SiteDesignConfig { return items }
func sNext(items []SiteDesignConfig) int64 {
	var max int64
	for _, item := range items {
		if item.Version > max {
			max = item.Version
		}
	}
	return max + 1
}
func (s *SiteDesignService) nextVersion(items []SiteDesignConfig) int64 { return sNext(items) }

func (s *SiteDesignService) Public(scope SiteDesignScope) (PublicSiteDesign, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, item := range s.configs[scopeKey(scope)] {
		if item.Status == SiteDesignPublished {
			return PublicSiteDesign{scope.Locale, item.ThemeKey, item.TemplateKey, item.Version}, true
		}
	}
	return PublicSiteDesign{}, false
}
func (s *SiteDesignService) Audits() []SiteDesignAudit {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]SiteDesignAudit(nil), s.audits...)
}

func IssuePreviewToken(scope SiteDesignScope, version int64, ttl time.Duration, secret []byte, now time.Time) (SiteDesignPreview, error) {
	if err := ValidateSiteDesign(SiteDesignConfig{SiteDesignScope: scope, ThemeKey: "saasforge-default", TemplateKey: "default", Version: version, IdempotencyKey: "preview"}); err != nil {
		return SiteDesignPreview{}, err
	}
	expires := now.Add(ttl)
	payload, _ := json.Marshal(struct {
		SiteDesignScope
		Version   int64
		ExpiresAt int64
	}{scope, version, expires.Unix()})
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(encoded))
	token := encoded + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return SiteDesignPreview{Token: token, Scope: scope, Version: version, ExpiresAt: expires}, nil
}

func VerifyPreviewToken(token string, expected SiteDesignScope, secret []byte, now time.Time) (SiteDesignPreview, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return SiteDesignPreview{}, errors.New("preview token is malformed")
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(parts[0]))
	expectedMAC, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !hmac.Equal(mac.Sum(nil), expectedMAC) {
		return SiteDesignPreview{}, errors.New("preview token signature is invalid")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return SiteDesignPreview{}, errors.New("preview token payload is invalid")
	}
	var claims struct {
		SiteDesignScope
		Version   int64
		ExpiresAt int64
	}
	if err := json.Unmarshal(raw, &claims); err != nil || claims.ExpiresAt < now.Unix() || claims.SiteDesignScope != expected {
		return SiteDesignPreview{}, errors.New("preview token scope or expiry is invalid")
	}
	return SiteDesignPreview{Token: token, Scope: expected, Version: claims.Version, ExpiresAt: time.Unix(claims.ExpiresAt, 0)}, nil
}

func (s *SiteDesignService) IssuePreview(scope SiteDesignScope, version int64, actor, idempotencyKey string, ttl time.Duration, secret []byte) (SiteDesignPreview, error) {
	preview, err := IssuePreviewToken(scope, version, ttl, secret, time.Now().UTC())
	if err != nil {
		return SiteDesignPreview{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audits = append(s.audits, SiteDesignAudit{Action: "preview", Config: SiteDesignConfig{SiteDesignScope: scope, Version: version, ActorID: actor, IdempotencyKey: idempotencyKey}, Result: "issued", IdempotencyKey: idempotencyKey, At: time.Now().UTC()})
	return preview, nil
}
