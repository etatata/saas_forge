package usecase

import "testing"

func TestWorkspaceRolesEnforcePermissions(t *testing.T) {
	if !Can(WorkspaceMember{Role: Member}, "ai.run") {
		t.Fatal("member should run AI")
	}
	if Can(WorkspaceMember{Role: Member}, "workspace.delete") {
		t.Fatal("member should not delete workspace")
	}
	if Can(WorkspaceMember{Role: Viewer}, "ai.run") {
		t.Fatal("viewer should not run AI")
	}
}

func TestAuthorizeRejectsCrossWorkspaceResource(t *testing.T) {
	member := WorkspaceMember{WorkspaceID: "w1", Role: Member}
	if Authorize(member, "w2", "workspace.read") {
		t.Fatal("cross-workspace resource should be rejected")
	}
	if !Authorize(member, "w1", "workspace.read") {
		t.Fatal("same-workspace resource should be allowed")
	}
}
