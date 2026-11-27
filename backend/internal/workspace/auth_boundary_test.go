package workspace

import (
	"context"
	"saasforge.local/backend/internal/kernel"
	"errors"
	"testing"
)

func TestActorReferencesAloneCannotAuthorizeWorkspaceAccess(t *testing.T) {
	service := New(nil, Hooks{})
	_, err := service.GetWorkspace(context.Background(), kernel.Actor{Domain: kernel.Merchant, UserID: kernel.NewID()}, kernel.NewID())
	if !errors.Is(err, kernel.ErrUnauthenticated) {
		t.Fatalf("actor references became authorization: %v", err)
	}
}
