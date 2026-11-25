package platformruntime

import (
	"context"
	"testing"
)

func TestRunWorkerRequiresDatabaseRuntime(t *testing.T) {
	if err := RunWorker(context.Background(), nil, nil); err == nil {
		t.Fatal("worker should reject a missing runtime")
	}
}

func TestDefaultWorkerHandlersAreRegisteredForEveryStableKind(t *testing.T) {
	handlers := (&Runtime{}).defaultWorkerHandlers()
	for name, handler := range map[string]any{
		"ai": handlers.AI, "email": handlers.Email, "payment": handlers.Payment,
		"subscription": handlers.Subscription, "r2": handlers.R2,
	} {
		if handler == nil {
			t.Fatalf("worker handler %s is nil", name)
		}
	}
}
