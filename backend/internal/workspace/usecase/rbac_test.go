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
