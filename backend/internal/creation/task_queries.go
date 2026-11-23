package creation

import (
	"context"
	"regexp"
	"time"
)

// TaskFilters matches immutable admission references and the selected task
// state. A nil field leaves that dimension unrestricted.
type TaskFilters struct {
	ActorID       *string `json:"actorId,omitempty"`
	TaskID        *string `json:"taskId,omitempty"`
	ProjectID     *string `json:"projectId,omitempty"`
	SkillID       *string `json:"skillId,omitempty"`
	Status        *string `json:"status,omitempty"`
	FailurePhase  *string `json:"failurePhase,omitempty"`
	FailureReason *string `json:"failureReason,omitempty"`
	FailureCause  *string `json:"failureCause,omitempty"`
}

var taskFailureReasonCode = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,63}$`)

func (f TaskFilters) Valid() bool {
	for _, id := range []*string{f.ActorID, f.TaskID, f.ProjectID, f.SkillID} {
		if id != nil && !validOutcomeIDs(*id) {
			return false
		}
	}
	if f.Status != nil {
		switch *f.Status {
		case "awaiting_input", "awaiting_confirmation", "queued", "running", "succeeded", "failed", "canceled", "user_not_continued", "unfinished":
		default:
			return false
		}
	}
	return (f.FailureCause == nil || ValidTaskFailureCause(*f.FailureCause)) &&
		(f.FailurePhase == nil || *f.FailurePhase == "preview" || *f.FailurePhase == "production") &&
		(f.FailureReason == nil || taskFailureReasonCode.MatchString(*f.FailureReason))
}

func ValidTaskFailureCause(cause string) bool {
	switch cause {
	case "input_authorization", "balance_budget", "parameter_capability", "rate_limit", "provider_service", "network_timeout",
		"content_review", "media_processing", "storage_persistence", "internal_execution", "user_canceled", "unknown":
		return true
	}
	return false
}

// TaskMetadata is the creation-owned, body-free task read contract. Consumers
// apply their own authorization and reporting rules in the calling transaction.
type TaskMetadata struct {
	ID, WorkspaceID, ProjectID, RequestID                  string
	ParentTaskID                                           *string
	VariantKey, Kind, SkillVersionID, WorkflowType, Status string
	CreatedAt, UpdatedAt                                   time.Time
	ActorID, ExecutionPhase, FailureCause                  string
	ConfirmedAt, EndedAt                                   *time.Time
	ScopeKind, ScopeRunID, ScopeRootID                     string
}
type TaskListPosition struct {
	CreatedAt time.Time
	ID        string
}
type TaskListQuery struct {
	WorkspaceID         string
	Windows             []TaskCreationWindow
	Filters             TaskFilters
	After               *TaskListPosition
	Limit               int
	IncludeBatchParents bool
}
type TaskListResult struct {
	Items  []TaskMetadata
	ReadAt time.Time
}

type TaskOutcomeCounts struct {
	ReadAt                                      time.Time
	Total, Succeeded, Failed, Canceled, Expired int64
	FirstRound, Recovery                        TaskOutcomeGroup
	FailureCauses                               []TaskFailureCause
	UserNotContinuedByStage                     []TaskWaitStageCount
	VersionMetrics                              TaskVersionCounts
	ProviderAttempts                            TaskProviderAttemptCounts
}

type TaskWaitStageCount struct {
	Stage string `json:"stage"`
	Tasks int64  `json:"tasks"`
}

type TaskVersionCounts struct {
	Total                       int64
	MachineReview, ManualReview TaskReviewCounts
	Acceptance                  TaskAcceptanceCounts
}

type TaskProviderAttemptCounts struct {
	Total, Succeeded, Failed, Unfinished int64
}

type TaskReviewCounts struct{ Passed, Rejected int64 }
type TaskAcceptanceCounts struct{ Accepted, NeedsRepair, Declined int64 }
type TaskOutcomeGroup struct {
	Total, Succeeded, Failed, Canceled, Expired int64
}
type TaskFailureCause struct {
	Phase, Code string
	Tasks       int64
}

type TaskOutcomeRow struct {
	ID, WorkspaceID, ProjectID, Outcome string
	CreatedAt                           time.Time
	OutcomeAt                           *time.Time
	Revision                            int64
}

type TaskCreationWindow struct{ From, Before time.Time }

type TaskTimingKey struct{ WorkspaceID, TaskID string }
type TaskTimingEvent struct {
	TaskTimingKey
	ScopeID, Status string
	Cycle           int64
	RecordedAt      time.Time
}

type TaskQueries interface {
	ListTasks(context.Context, TaskListQuery) (TaskListResult, error)
	CountTaskOutcomes(ctx context.Context, workspaceID string, windows []TaskCreationWindow, asOf, readAt *time.Time, filters TaskFilters) (TaskOutcomeCounts, error)
	TaskOutcomeRows(ctx context.Context, workspaceID string, windows []TaskCreationWindow, asOf *time.Time, readAt time.Time, limit int, filters TaskFilters) ([]TaskOutcomeRow, error)
	TaskTimingEvents(context.Context, []TaskTimingKey, time.Time, int) ([]TaskTimingEvent, error)
}
