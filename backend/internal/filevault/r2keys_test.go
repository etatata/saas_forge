package filevault

import "testing"

func TestObjectKeySeparatesWorkspaceAndPurpose(t *testing.T) {
	if got := ObjectKey("w1", "ai-output", "v1", "result.json"); got != "workspaces/w1/ai-output/v1/result.json" {
		t.Fatal(got)
	}
	if got := BackupKey("wal", "2026-11-24", "0001"); got != "backups/wal/2026-11-24/0001" {
		t.Fatal(got)
	}
}

func TestWorkspaceOwnershipRejectsOtherWorkspace(t *testing.T) {
	if !OwnsWorkspaceKey("w1", ObjectKey("w1", "project", "v1", "file")) {
		t.Fatal("owner should be accepted")
	}
	if OwnsWorkspaceKey("w1", ObjectKey("w2", "project", "v1", "file")) {
		t.Fatal("other workspace should be rejected")
	}
}
