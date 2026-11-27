package workspace

import (
	"context"
	"errors"
	"testing"

	"saasforge.local/backend/internal/kernel"
)

type executionMemberMemory struct {
	Access
	role string
	err  error
}

func (m executionMemberMemory) NameAndRole(_ context.Context, uid, wid string, lock bool) (string, string, error) {
	if uid != "actor" || wid != "space" || !lock {
		return "", "", kernel.ErrInvalid
	}
	return "Workspace", m.role, m.err
}

func TestExecutionMemberUsesLockedCurrentWorkspaceRole(t *testing.T) {
	for _, tt := range []struct {
		role    string
		allowed bool
	}{{"owner", true}, {"admin", true}, {"member", true}, {"", false}, {"platform_admin", false}} {
		t.Run(tt.role, func(t *testing.T) {
			allowed, err := LockExecutionMember(context.Background(), executionMemberMemory{role: tt.role}, "actor", "space")
			if err != nil || allowed != tt.allowed {
				t.Fatalf("role=%q allowed=%v err=%v", tt.role, allowed, err)
			}
		})
	}
}

func TestExecutionMemberDoesNotHideMissingMembershipOrStorageErrors(t *testing.T) {
	for _, want := range []error{ErrNotFound, errors.New("membership storage unavailable")} {
		allowed, err := LockExecutionMember(context.Background(), executionMemberMemory{role: "owner", err: want}, "actor", "space")
		if allowed || !errors.Is(err, want) {
			t.Fatalf("allowed=%v err=%v want=%v", allowed, err, want)
		}
	}
}
