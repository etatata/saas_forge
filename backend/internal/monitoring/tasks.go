package monitoring

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring/permissions"
	"dianying.local/backend/internal/workflow"
)

var ErrUnavailable = errors.New("monitoring unavailable")
var resourceID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// TaskSummary contains metadata only. Input bodies, provider evidence and costs
// require their own independently authorized read paths.
type TaskSummary struct {
	ID             string                                `json:"id"`
	WorkspaceID    string                                `json:"workspaceId"`
	ProjectID      string                                `json:"projectId"`
	RequestID      string                                `json:"requestId"`
	ParentTaskID   *string                               `json:"parentTaskId"`
	VariantKey     string                                `json:"variantKey"`
	Kind           string                                `json:"kind"`
	CountsAsVideo  bool                                  `json:"countsAsVideo"`
	SkillVersionID string                                `json:"skillVersionId"`
	WorkflowType   string                                `json:"workflowType"`
	Status         string                                `json:"status"`
	CreatedAt      time.Time                             `json:"createdAt"`
	UpdatedAt      time.Time                             `json:"updatedAt"`
	ActorID        string                                `json:"actorId,omitempty"`
	ExecutionPhase string                                `json:"executionPhase,omitempty"`
	FailureCause   string                                `json:"failureCause,omitempty"`
	ConfirmedAt    *time.Time                            `json:"confirmedAt,omitempty"`
	EndedAt        *time.Time                            `json:"endedAt,omitempty"`
	Timing         *TaskReportTiming                     `json:"timing,omitempty"`
	Specification  *workflow.TaskProductionSpecification `json:"specification,omitempty"`
	Finances       *TaskListFinances                     `json:"finances,omitempty"`
}
type TaskPage struct {
	Items    []TaskSummary `json:"items"`
	ReadAt   time.Time     `json:"readAt"`
	PageInfo struct {
		NextCursor *string `json:"nextCursor"`
	} `json:"pageInfo"`
}
type TaskPosition struct {
	CreatedAt time.Time
	ID        string
}
type TaskFilters = creation.TaskFilters

type TaskListRequest struct {
	WorkspaceID                    string
	FromDate, BeforeDate, TimeZone string
	Filters                        TaskFilters
	IncludeBatchParents            bool
	CostPurpose                    string `json:",omitempty"`
}

type TaskReader interface {
	WorkspaceExists(context.Context, string) (bool, error)
	ListTasks(context.Context, TaskListRequest, []TaskCreationWindow, *TaskPosition, int) ([]TaskSummary, time.Time, error)
	ReadTaskTimeline(context.Context, string, *creation.TaskTimelinePosition, int) (TaskTimeline, error)
	CountTaskOutcomes(context.Context, TaskCohort) (TaskOutcomeSummary, error)
}
type TaskTransactions func(context.Context, string, func(TaskReader) error) error
type Tasks struct {
	within  TaskTransactions
	actorID string
}

// NewTasks receives a transaction capability already bound to one real session.
// The capability must recheck the requested permission inside every transaction.
func NewTasks(within TaskTransactions, actorID string) *Tasks {
	return &Tasks{within: within, actorID: actorID}
}

type taskCursor struct {
	WorkspaceID string    `json:"workspace"`
	ActorID     string    `json:"actor"`
	Selection   string    `json:"selection,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	ID          string    `json:"id"`
}

func (s *Tasks) ListWorkspace(ctx context.Context, wid, cursor string, limit int) (TaskPage, error) {
	return s.List(ctx, TaskListRequest{WorkspaceID: wid, IncludeBatchParents: true}, cursor, limit)
}

func (s *Tasks) List(ctx context.Context, request TaskListRequest, cursor string, limit int) (TaskPage, error) {
	out := TaskPage{Items: []TaskSummary{}}
	if s == nil || s.within == nil {
		return out, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	err := s.within(ctx, permissions.VideoTaskRead, func(reader TaskReader) error {
		wid := request.WorkspaceID
		if !resourceID.MatchString(wid) && (wid != "" || request.IncludeBatchParents) {
			if request.IncludeBatchParents {
				return kernel.ErrNotFound
			}
			return kernel.ErrInvalid
		}
		if limit < 1 || limit > 100 || len(cursor) > 1024 || !request.Filters.Valid() {
			return kernel.ErrInvalid
		}
		if request.CostPurpose != "" && (request.IncludeBatchParents || !validTaskReportCostPurpose(request.CostPurpose)) {
			return kernel.ErrInvalid
		}
		selection := ""
		var windows []TaskCreationWindow
		if request.FromDate != "" || request.BeforeDate != "" || request.TimeZone != "" {
			var err error
			windows, err = taskDateWindows(request.FromDate, request.BeforeDate, request.TimeZone)
			if err != nil {
				return err
			}
		}
		// Leave cursors issued by the original unfiltered workspace route readable.
		if !request.IncludeBatchParents || len(windows) != 0 || request.Filters != (TaskFilters{}) {
			raw, err := json.Marshal(request)
			if err != nil {
				return kernel.ErrInvalid
			}
			digest := sha256.Sum256(raw)
			selection = hex.EncodeToString(digest[:])
		}
		var after *TaskPosition
		if cursor != "" {
			var c taskCursor
			raw, err := base64.RawURLEncoding.DecodeString(cursor)
			if err != nil || json.Unmarshal(raw, &c) != nil || c.WorkspaceID != wid || c.ActorID != s.actorID ||
				c.Selection != selection || c.CreatedAt.IsZero() || !resourceID.MatchString(c.ID) {
				return kernel.ErrInvalid
			}
			after = &TaskPosition{CreatedAt: c.CreatedAt, ID: c.ID}
		}
		if wid != "" {
			found, err := reader.WorkspaceExists(ctx, wid)
			if err != nil {
				return err
			}
			if !found {
				return kernel.ErrNotFound
			}
		}
		items, readAt, err := reader.ListTasks(ctx, request, windows, after, limit+1)
		if err != nil {
			return err
		}
		if items != nil {
			out.Items = items
		}
		out.ReadAt = readAt
		for i := range out.Items {
			out.Items[i].CountsAsVideo = out.Items[i].Kind == "single" || out.Items[i].Kind == "variant"
		}
		if len(out.Items) > limit {
			out.Items = out.Items[:limit]
			tail := out.Items[limit-1]
			raw, _ := json.Marshal(taskCursor{WorkspaceID: wid, ActorID: s.actorID, Selection: selection, CreatedAt: tail.CreatedAt, ID: tail.ID})
			next := base64.RawURLEncoding.EncodeToString(raw)
			out.PageInfo.NextCursor = &next
		}
		if request.CostPurpose != "" {
			finances, ok := reader.(TaskListFinanceReader)
			if !ok {
				return ErrUnavailable
			}
			if err := finances.ReadListFinances(ctx, out.Items, out.ReadAt, request.CostPurpose); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return TaskPage{Items: []TaskSummary{}}, err
	}
	return out, nil
}
