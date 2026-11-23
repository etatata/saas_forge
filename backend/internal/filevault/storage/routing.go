package storage

import (
	"errors"
	"strings"
)

// LanguageRoute selects a primary backend for one interface language. A
// language may occur at most once in a routing version.
type LanguageRoute struct {
	Language  string `json:"language"`
	BackendID string `json:"backend_id"`
}

// RoutingVersion is the immutable decision captured by a new file write.
// Existing file_replicas retain their recorded backend and are never rerouted.
type RoutingVersion struct {
	Version        int64           `json:"version"`
	DefaultBackend string          `json:"default_backend_id"`
	BackupBackend  string          `json:"backup_backend_id,omitempty"`
	LanguageRoutes []LanguageRoute `json:"language_routes,omitempty"`
}

type Route struct {
	Version  int64
	Language string
	Primary  string
	Backup   string
}

func normalizeLanguage(language string) string {
	return strings.ToLower(strings.TrimSpace(language))
}

func (v RoutingVersion) Validate(backends map[string]Backend) error {
	if v.Version < 1 || v.DefaultBackend == "" || len(backends) == 0 {
		return ErrConfig
	}
	if !validRoutingBackend(backends, v.DefaultBackend) {
		return ErrConfig
	}
	if v.BackupBackend != "" {
		if v.BackupBackend == v.DefaultBackend {
			return ErrConfig
		}
		if !validRoutingBackend(backends, v.BackupBackend) {
			return ErrConfig
		}
	}
	seen := make(map[string]struct{}, len(v.LanguageRoutes))
	for _, rule := range v.LanguageRoutes {
		language := normalizeLanguage(rule.Language)
		if language == "" || rule.BackendID == "" {
			return ErrConfig
		}
		if _, duplicate := seen[language]; duplicate {
			return ErrConfig
		}
		seen[language] = struct{}{}
		if !validRoutingBackend(backends, rule.BackendID) {
			return ErrConfig
		}
	}
	return nil
}

func validRoutingBackend(backends map[string]Backend, id string) bool {
	backend, ok := backends[id]
	return ok && (backend.Provider == "aliyun_oss" || backend.Provider == "cloudflare_r2")
}

func (v RoutingVersion) Resolve(language string) (Route, error) {
	if v.Version < 1 || v.DefaultBackend == "" {
		return Route{}, ErrConfig
	}
	primary := v.DefaultBackend
	normalized := normalizeLanguage(language)
	for _, rule := range v.LanguageRoutes {
		if normalizeLanguage(rule.Language) == normalized {
			primary = rule.BackendID
			break
		}
	}
	backup := v.BackupBackend
	if backup == primary {
		backup = v.DefaultBackend
	}
	if backup == primary {
		backup = ""
	}
	return Route{Version: v.Version, Language: normalized, Primary: primary, Backup: backup}, nil
}

type RoutingProbe func(Route) error

// RoutingRegistry models the platformconfig publish and rollback boundary.
// The caller persists the accepted version and audit in its own transaction.
type RoutingRegistry struct {
	Current RoutingVersion
	History []RoutingVersion
}

func (r *RoutingRegistry) Publish(next RoutingVersion, backends map[string]Backend, probe RoutingProbe) error {
	if r == nil || next.Version < 1 || (r.Current.Version > 0 && next.Version <= r.Current.Version) || next.Validate(backends) != nil || probe == nil {
		return ErrConfig
	}
	seen := map[string]bool{}
	for _, language := range append([]string{""}, routeLanguages(next)...) {
		route, err := next.Resolve(language)
		if err != nil {
			return err
		}
		key := route.Primary + "\x00" + route.Backup
		if seen[key] {
			continue
		}
		seen[key] = true
		if err := probe(route); err != nil {
			return err
		}
	}
	if r.Current.Version > 0 {
		r.History = append(r.History, cloneRoutingVersion(r.Current))
	}
	r.Current = cloneRoutingVersion(next)
	return nil
}

func routeLanguages(v RoutingVersion) []string {
	out := make([]string, 0, len(v.LanguageRoutes))
	for _, rule := range v.LanguageRoutes {
		out = append(out, normalizeLanguage(rule.Language))
	}
	return out
}

func cloneRoutingVersion(v RoutingVersion) RoutingVersion {
	v.LanguageRoutes = append([]LanguageRoute(nil), v.LanguageRoutes...)
	return v
}

func (r *RoutingRegistry) Rollback() error {
	if r == nil || len(r.History) == 0 {
		return errors.New("no previous storage routing version")
	}
	last := len(r.History) - 1
	r.Current = cloneRoutingVersion(r.History[last])
	r.History = append([]RoutingVersion(nil), r.History[:last]...)
	return nil
}
