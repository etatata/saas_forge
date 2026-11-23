package filevault

import (
	"strings"
	"testing"
	"time"
)

func TestSignedURLContainsExpiryAndSignature(t *testing.T) {
	url := SignedURL("https://r2.example", ObjectKey("w1", "ai-output", "v1", "result.json"), "secret", time.Unix(100, 0), time.Minute)
	if !strings.Contains(url, "expires=160") || !strings.Contains(url, "signature=") {
		t.Fatalf("invalid signed url: %s", url)
	}
}

func TestWorkspaceSignedURLRejectsOtherWorkspace(t *testing.T) {
	if _, err := WorkspaceSignedURL("https://r2.example", "w1", ObjectKey("w2", "ai-output", "v1", "result.json"), "secret", time.Unix(100, 0), time.Minute); err != ErrUnauthorizedObject {
		t.Fatalf("expected authorization error, got %v", err)
	}
}
