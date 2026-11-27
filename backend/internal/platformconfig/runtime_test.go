package platformconfig

import (
	"errors"
	"testing"
)

func TestRuntimeRegistryKeepsPreviousSnapshotWhenBuildFails(t *testing.T) {
	builds := 0
	r := NewRuntimeRegistry(func(namespace string, payload map[string]any) (any, error) {
		builds++
		if payload["fail"] == true {
			return nil, errors.New("adapter unavailable")
		}
		return payload["value"], nil
	})
	if err := r.Replace("storage", 1, map[string]any{"value": "old"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Replace("storage", 2, map[string]any{"fail": true}); err == nil {
		t.Fatal("failed adapter build was accepted")
	}
	snapshot, ok := r.Get("storage")
	if !ok || snapshot.Revision != 1 || snapshot.Value != "old" || snapshot.TargetRevision != 2 {
		t.Fatalf("previous snapshot was not retained: %#v", snapshot)
	}
	if builds != 2 {
		t.Fatalf("builder calls = %d", builds)
	}
	status := r.Readiness("storage")
	if status.Ready || status.CurrentRevision != 1 || status.TargetRevision != 2 || status.Failure == "" {
		t.Fatalf("unexpected readiness: %#v", status)
	}
	metrics := r.Metrics("storage")
	if metrics["config_revision"] != int64(1) || metrics["target_revision"] != int64(2) || metrics["failure_category"] == "" {
		t.Fatalf("unexpected metrics: %#v", metrics)
	}
}
