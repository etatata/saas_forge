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

type Readiness struct {
	Namespace       string
	CurrentRevision int64
	TargetRevision  int64
	Ready           bool
	Failure         string
}

type SnapshotBuilder func(namespace string, payload map[string]any) (any, error)

type RuntimeRegistry struct {
	mu       sync.RWMutex
	build    SnapshotBuilder
	values   map[string]Snapshot
	targets  map[string]int64
	failures map[string]string
}

func NewRuntimeRegistry(build SnapshotBuilder) *RuntimeRegistry {
	return &RuntimeRegistry{build: build, values: map[string]Snapshot{}, targets: map[string]int64{}, failures: map[string]string{}}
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
		r.mu.Lock()
		r.failures[namespace] = "snapshot_build_failed"
		r.mu.Unlock()
		return errors.Join(ErrSnapshotBuild, err)
	}
	r.mu.Lock()
	r.values[namespace] = Snapshot{Namespace: namespace, Revision: revision, TargetRevision: revision, Value: value}
	delete(r.failures, namespace)
	r.mu.Unlock()
	return nil
}

func (r *RuntimeRegistry) Readiness(namespace string) Readiness {
	if r == nil {
		return Readiness{Namespace: namespace, Failure: "registry_unavailable"}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	current := r.values[namespace].Revision
	target := r.targets[namespace]
	failure := r.failures[namespace]
	return Readiness{Namespace: namespace, CurrentRevision: current, TargetRevision: target, Ready: current > 0 && current == target && failure == "", Failure: failure}
}

func (r *RuntimeRegistry) Metrics(namespace string) map[string]any {
	status := r.Readiness(namespace)
	metrics := map[string]any{
		"namespace":       namespace,
		"config_revision": status.CurrentRevision,
		"target_revision": status.TargetRevision,
		"ready":           status.Ready,
	}
	if status.Failure != "" {
		metrics["failure_category"] = status.Failure
	}
	return metrics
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
