package platformconfig

import (
	"errors"
	"sync"
)

var ErrSnapshotBuild = errors.New("configuration snapshot build failed")

type Snapshot struct {
	Namespace      string
	Revision       int64
	TargetRevision int64
	Value          any
}

type SnapshotBuilder func(namespace string, payload map[string]any) (any, error)

type RuntimeRegistry struct {
	mu      sync.RWMutex
	build   SnapshotBuilder
	values  map[string]Snapshot
	targets map[string]int64
}

func NewRuntimeRegistry(build SnapshotBuilder) *RuntimeRegistry {
	return &RuntimeRegistry{build: build, values: map[string]Snapshot{}, targets: map[string]int64{}}
}

func (r *RuntimeRegistry) Replace(namespace string, revision int64, payload map[string]any) error {
	if r == nil || r.build == nil || namespace == "" || revision < 1 {
		return ErrSnapshotBuild
	}
	r.mu.Lock()
	r.targets[namespace] = revision
	r.mu.Unlock()
	value, err := r.build(namespace, cloneMap(payload))
	if err != nil {
		return errors.Join(ErrSnapshotBuild, err)
	}
	r.mu.Lock()
	r.values[namespace] = Snapshot{Namespace: namespace, Revision: revision, TargetRevision: revision, Value: value}
	r.mu.Unlock()
	return nil
}

func (r *RuntimeRegistry) Get(namespace string) (Snapshot, bool) {
	if r == nil {
		return Snapshot{}, false
	}
	r.mu.RLock()
	snapshot, ok := r.values[namespace]
	if target, exists := r.targets[namespace]; exists && target > snapshot.Revision {
		snapshot.TargetRevision = target
	}
	r.mu.RUnlock()
	return snapshot, ok
}

func cloneMap(values map[string]any) map[string]any {
	result := make(map[string]any, len(values))
	for key, value := range values {
		result[key] = value
	}
	return result
}
