package filevault

import (
	"testing"
	"time"
)

func TestAIOutputIsWorkspaceScopedAndExpires(t *testing.T) {
	now := time.Unix(100, 0)
	output := NewAIOutput("w1", "run-1", "v1", "result.json", now, time.Hour)
	if !OwnsWorkspaceKey("w1", output.ObjectKey) || !output.Retained(now.Add(30*time.Minute)) || output.Retained(now.Add(2*time.Hour)) {
		t.Fatalf("invalid output retention: %#v", output)
	}
}
