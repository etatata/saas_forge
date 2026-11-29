package workspace

import (
	"context"
	"errors"
	"saasforge.local/backend/internal/kernel"
	"testing"
)

func TestActorReferencesAloneCannotAuthorizeWorkspaceAccess(t *testing.T) {
	service := New(nil, Hooks{})
	_, err := service.GetWorkspace(context.Background(), kernel.Actor{Domain: kernel.User, UserID: kernel.NewID()}, kernel.NewID())
	if !errors.Is(err, kernel.ErrUnauthenticated) {
		t.Fatalf("actor references became authorization: %v", err)
	}
}
