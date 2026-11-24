package filevault

import (
	"testing"
	"time"
)

func TestUploadIntentRejectsExpiryAndMetadataMismatch(t *testing.T) {
	now := time.Unix(100, 0)
	intent, err := NewUploadIntent("up-1", "w1", ObjectKey("w1", "project", "v1", "file.txt"), "text/plain", 4, now, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if err := intent.Complete(now.Add(30*time.Second), 3, "text/plain"); err == nil {
		t.Fatal("size mismatch should fail")
	}
	if err := intent.Complete(now.Add(2*time.Minute), 4, "text/plain"); err == nil {
		t.Fatal("expired intent should fail")
	}
	if err := intent.Complete(now.Add(30*time.Second), 4, "text/plain"); err != nil {
		t.Fatal(err)
	}
	if err := intent.Complete(now.Add(30*time.Second), 4, "text/plain"); err != nil {
		t.Fatal("duplicate completion should be idempotent")
	}
}
