package platformconfig

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrRevisionConflict = errors.New("configuration revision conflict")
	ErrVersionNotFound  = errors.New("configuration version not found")
	ErrIdempotency      = errors.New("configuration idempotency key is required")
)

type Version struct {
	Namespace      string
	Revision       int64
	SchemaVersion  int
	State          string
	Payload        map[string]any
	ActorID        string
	Reason         string
	IdempotencyKey string
	CreatedAt      time.Time
	PublishedAt    *time.Time
	Source         string
}

// ImportIfAbsent creates and publishes one compatibility snapshot from
// bootstrap environment values. Once a namespace has a published version,
// environment values are ignored.
func (r *Repository) ImportIfAbsent(namespace string, payload map[string]any) (Version, bool, error) {
	if r == nil {
		return Version{}, false, ErrVersionNotFound
	}
	r.mu.Lock()
	if revision := r.current[namespace]; revision > 0 {
		for _, item := range r.versions[namespace] {
			if item.version.Revision == revision {
				return r.publicVersion(item.version), false, nil
			}
		}
	}
	r.mu.Unlock()
	draft, err := r.SaveDraft(namespace, payload, "bootstrap", "initial environment import", "environment-import")
	if err != nil {
		return Version{}, false, err
	}
	r.mu.Lock()
	for i := range r.versions[namespace] {
		if r.versions[namespace][i].version.Revision == draft.Revision {
			r.versions[namespace][i].version.Source = "environment-import"
			break
		}
	}
	r.mu.Unlock()
	published, err := r.Publish(namespace, draft.Revision, 0, "bootstrap", "initial environment import", "environment-import-publish")
	if err != nil {
		return Version{}, false, err
	}
	published.Source = "environment-import"
	return published, true, nil
}

type AuditEvent struct {
	Namespace, Action, ActorID, Reason, Result, IdempotencyKey string
	Revision                                                   int64
	CreatedAt                                                  time.Time
}

type Repository struct {
	mu       sync.RWMutex
	registry *Registry
	versions map[string][]storedVersion
	current  map[string]int64
	audits   map[string][]AuditEvent
}

type storedVersion struct{ version Version }

func NewRepository(registry *Registry) *Repository {
	if registry == nil {
		registry = NewRegistry()
	}
	return &Repository{registry: registry, versions: map[string][]storedVersion{}, current: map[string]int64{}, audits: map[string][]AuditEvent{}}
}

func (r *Repository) SaveDraft(namespace string, payload map[string]any, actorID, reason, idempotencyKey string) (Version, error) {
	if r == nil || idempotencyKey == "" {
		return Version{}, ErrIdempotency
	}
	if err := r.registry.Validate(namespace, payload); err != nil {
		return Version{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, item := range r.versions[namespace] {
		if item.version.State == "draft" && item.version.IdempotencyKey == idempotencyKey {
			return r.publicVersion(item.version), nil
		}
	}
	revision := r.nextRevisionLocked(namespace)
	version := Version{Namespace: namespace, Revision: revision, SchemaVersion: r.mustSchemaVersion(namespace), State: "draft", Payload: cloneMap(payload), ActorID: actorID, Reason: reason, IdempotencyKey: idempotencyKey, CreatedAt: time.Now().UTC()}
	r.versions[namespace] = append(r.versions[namespace], storedVersion{version: version})
	return r.publicVersion(version), nil
}

func (r *Repository) Publish(namespace string, draftRevision, expectedRevision int64, actorID, reason, idempotencyKey string) (Version, error) {
	if r == nil || idempotencyKey == "" {
		return Version{}, ErrIdempotency
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, item := range r.versions[namespace] {
		if item.version.State == "published" && item.version.IdempotencyKey == idempotencyKey {
			return r.publicVersion(item.version), nil
		}
	}
	if r.current[namespace] != expectedRevision {
		return Version{}, fmt.Errorf("%w: expected %d current %d", ErrRevisionConflict, expectedRevision, r.current[namespace])
	}
	for i := range r.versions[namespace] {
		if r.versions[namespace][i].version.Revision != draftRevision || r.versions[namespace][i].version.State != "draft" {
			continue
		}
		publishedAt := time.Now().UTC()
		version := r.versions[namespace][i].version
		version.State, version.ActorID, version.Reason, version.IdempotencyKey, version.PublishedAt = "published", actorID, reason, idempotencyKey, &publishedAt
		r.versions[namespace][i].version = version
		r.current[namespace] = version.Revision
		r.appendAuditLocked(AuditEvent{Namespace: namespace, Revision: version.Revision, ActorID: actorID, Action: "publish", Reason: reason, Result: "published", IdempotencyKey: idempotencyKey, CreatedAt: publishedAt})
		return r.publicVersion(version), nil
	}
	return Version{}, ErrVersionNotFound
}

func (r *Repository) Rollback(namespace string, targetRevision, expectedRevision int64, actorID, reason, idempotencyKey string) (Version, error) {
	if r == nil || idempotencyKey == "" {
		return Version{}, ErrIdempotency
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, item := range r.versions[namespace] {
		if item.version.State == "published" && item.version.IdempotencyKey == idempotencyKey {
			return r.publicVersion(item.version), nil
		}
	}
	if r.current[namespace] != expectedRevision {
		return Version{}, ErrRevisionConflict
	}
	var target Version
	for _, item := range r.versions[namespace] {
		if item.version.Revision == targetRevision && (item.version.State == "published" || item.version.State == "rolled_back") {
			target = item.version
			break
		}
	}
	if target.Revision == 0 {
		return Version{}, ErrVersionNotFound
	}
	newRevision := r.nextRevisionLocked(namespace)
	when := time.Now().UTC()
	version := Version{Namespace: namespace, Revision: newRevision, SchemaVersion: target.SchemaVersion, State: "published", Payload: cloneMap(target.Payload), ActorID: actorID, Reason: reason, IdempotencyKey: idempotencyKey, CreatedAt: when, PublishedAt: &when}
	r.versions[namespace] = append(r.versions[namespace], storedVersion{version: version})
	r.current[namespace] = newRevision
	r.appendAuditLocked(AuditEvent{Namespace: namespace, Revision: newRevision, ActorID: actorID, Action: "rollback", Reason: reason, Result: "published", IdempotencyKey: idempotencyKey, CreatedAt: when})
	return r.publicVersion(version), nil
}

func (r *Repository) Current(namespace string) (Version, bool) {
	if r == nil {
		return Version{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, item := range r.versions[namespace] {
		if item.version.Revision == r.current[namespace] {
			return r.publicVersion(item.version), true
		}
	}
	return Version{}, false
}

func (r *Repository) Audit(namespace string) []AuditEvent {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]AuditEvent(nil), r.audits[namespace]...)
}

func (r *Repository) history(namespace string) []Version {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]Version, 0, len(r.versions[namespace]))
	for _, item := range r.versions[namespace] {
		result = append(result, r.publicVersion(item.version))
	}
	return result
}

func (r *Repository) nextRevisionLocked(namespace string) int64 {
	max := r.current[namespace]
	for _, item := range r.versions[namespace] {
		if item.version.Revision > max {
			max = item.version.Revision
		}
	}
	return max + 1
}
func (r *Repository) mustSchemaVersion(namespace string) int {
	version, _ := r.registry.SchemaVersion(namespace)
	return version
}
func (r *Repository) publicVersion(version Version) Version {
	version.Payload, _ = r.registry.Redact(version.Namespace, version.Payload)
	return version
}
func (r *Repository) appendAuditLocked(event AuditEvent) {
	r.audits[event.Namespace] = append(r.audits[event.Namespace], event)
}
