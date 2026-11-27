package platformconfig

import (
	"context"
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
