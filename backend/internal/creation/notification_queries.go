package creation

import (
	"context"
	"time"
)

// TaskNotificationSource exposes only a committed owner's outcome and original
// request author. Locking the task keeps Current valid until transaction end.
type TaskNotificationSource struct {
	ControlKind                                                           string
	WorkspaceID, RecipientID, EventID, TaskID, ProjectID, ScopeID, Status string
	Revision, Cycle                                                       int64
	OccurredAt                                                            time.Time
	Current                                                               bool
}
type TaskNotificationQueries interface {
	LockTaskNotificationSource(context.Context, string, string) (TaskNotificationSource, error)
	NotificationHighWater(context.Context) (*TaskNotificationPosition, error)
	NextNotification(context.Context, *TaskNotificationPosition, TaskNotificationPosition) (TaskNotificationCandidate, bool, error)
}
type TaskNotificationPosition struct {
	OccurredAt time.Time
	EventID    string
}
type TaskNotificationCandidate struct {
	WorkspaceID, EventID string
	OccurredAt           time.Time
}
