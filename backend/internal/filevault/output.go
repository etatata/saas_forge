package filevault

import "time"

type OutputObject struct {
	WorkspaceID string
	RunID       string
	ObjectKey   string
	ExpiresAt   time.Time
}

func NewAIOutput(workspaceID, runID, version, name string, now time.Time, retention time.Duration) OutputObject {
	return OutputObject{WorkspaceID: workspaceID, RunID: runID, ObjectKey: ObjectKey(workspaceID, "ai-output/"+runID, version, name), ExpiresAt: now.Add(retention)}
}

func (o OutputObject) Retained(now time.Time) bool { return now.Before(o.ExpiresAt) }
