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
