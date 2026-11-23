package filevault

import (
	"fmt"
	"strings"
)

func ObjectKey(workspaceID, purpose, version, name string) string {
	return fmt.Sprintf("workspaces/%s/%s/%s/%s", workspaceID, purpose, version, name)
}

func BackupKey(kind, date, name string) string {
	return fmt.Sprintf("backups/%s/%s/%s", kind, date, name)
}

func OwnsWorkspaceKey(workspaceID, objectKey string) bool {
	return strings.HasPrefix(objectKey, fmt.Sprintf("workspaces/%s/", workspaceID))
}
