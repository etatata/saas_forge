package platformconfig

import (
	"context"
	"sync"
	"testing"
)

func TestRefreshCoordinatorAppliesPublishedRevision(t *testing.T) {
	r := NewRuntimeRegistry(func(_ string, payload map[string]any) (any, error) { return payload["value"], nil })
	c := RefreshCoordinator{Registry: r, Load: func(_ context.Context, _ string, revision int64) (map[string]any, error) {
		return map[string]any{"value": revision}, nil
	}}
	if err := c.Notify(context.Background(), "mail", 3); err != nil {
		t.Fatal(err)
	}
	status := r.Readiness("mail")
	if !status.Ready || status.CurrentRevision != 3 {
		t.Fatalf("refresh not ready: %#v", status)
	}
}

func TestRevisionPollerRefreshesSnapshotsAcrossProcesses(t *testing.T) {
	var mu sync.RWMutex
	revision := int64(1)
	loader := CurrentSnapshotLoader(func(_ context.Context, _ string) (int64, map[string]any, error) {
		mu.RLock()
		defer mu.RUnlock()
		return revision, map[string]any{"value": revision}, nil
	})
	newRegistry := func() *RuntimeRegistry {
		return NewRuntimeRegistry(func(_ string, payload map[string]any) (any, error) { return payload["value"], nil })
	}
	first, second := newRegistry(), newRegistry()
	firstPoller := NewRevisionPoller(first, loader, []string{"mail"})
	secondPoller := NewRevisionPoller(second, loader, []string{"mail"})

	if err := firstPoller.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := secondPoller.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	revision = 2
	mu.Unlock()
	if err := firstPoller.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := secondPoller.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	for name, registry := range map[string]*RuntimeRegistry{"first": first, "second": second} {
		snapshot, ok := registry.Get("mail")
		if !ok || snapshot.Revision != 2 || snapshot.Value != int64(2) {
			t.Fatalf("%s process did not converge: %#v", name, snapshot)
		}
	}
}
