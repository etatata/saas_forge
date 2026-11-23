package monitoring

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"time"
	_ "time/tzdata"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring/permissions"
)

const maxReportItems = 10_000
const taskReportCriteria = "task-outcomes-v4"
const taskReportTimingCriteria = "job-provider-intervals-v2"
const MaxTaskTimingFacts = 100_000

var reportActionKey = regexp.MustCompile(`^[!-~]{1,128}$`)

// ErrReportActionRace asks the service to re-read a concurrently committed
// action after the original snapshot transaction rolls back.
var ErrReportActionRace = errors.New("report action committed concurrently")

type TaskReportRequest struct {
	WorkspaceID *string      `json:"workspaceId,omitempty"`
	FromDate    string       `json:"fromDate"`
	BeforeDate  string       `json:"beforeDate"`
	TimeZone    string       `json:"timeZone"`
	AsOf        *time.Time   `json:"asOf,omitempty"`
	CostPurpose *string      `json:"costPurpose,omitempty"`
	Filters     *TaskFilters `json:"filters,omitempty"`
}

type TaskReport struct {
	ID                    string               `json:"id"`
	WorkspaceID           *string              `json:"workspaceId,omitempty"`
	FromDate              string               `json:"fromDate"`
	BeforeDate            string               `json:"beforeDate"`
	TimeZone              string               `json:"timeZone"`
	CriteriaVersion       string               `json:"criteriaVersion"`
	TimingCriteriaVersion string               `json:"timingCriteriaVersion,omitempty"`
	CreationWindows       []TaskCreationWindow `json:"creationWindows"`
	Summary               TaskOutcomeSummary   `json:"summary"`
	Costs                 *TaskReportCosts     `json:"costs,omitempty"`
	CostVisibility        string               `json:"costVisibility,omitempty"`
	Filters               *TaskFilters         `json:"filters,omitempty"`
}

type TaskCreationWindow struct {
	From   time.Time `json:"from"`
	Before time.Time `json:"before"`
}

type TaskReportItem struct {
	ID              string                   `json:"id"`
	WorkspaceID     string                   `json:"workspaceId"`
	ProjectID       string                   `json:"projectId"`
	CreatedAt       time.Time                `json:"createdAt"`
	Outcome         string                   `json:"outcome"`
	OutcomeRevision int64                    `json:"outcomeRevision"`
	OutcomeAt       *time.Time               `json:"-"`
	Timing          *TaskReportTiming        `json:"timing,omitempty"`
	CostEvidence    []TaskReportCostEvidence `json:"costEvidence,omitempty"`
}

type TaskReportPage struct {
	Report     TaskReport       `json:"report"`
	Items      []TaskReportItem `json:"items"`
	NextOffset *int             `json:"nextOffset"`
}

type TaskReportStore interface {
	WorkspaceExists(context.Context, string) (bool, error)
	SourceReadAt(context.Context) (time.Time, error)
	TaskReportItems(context.Context, TaskCohort, []TaskCreationWindow, time.Time, int) ([]TaskReportItem, error)
	TaskReportSummary(context.Context, TaskCohort, []TaskCreationWindow, time.Time) (TaskOutcomeSummary, error)
	TaskReportTimingSource(context.Context, []TaskReportItem, time.Time, int) (TaskReportTimingSource, error)
	FindTaskReportAction(context.Context, string) (TaskReport, string, error)
	InsertTaskReport(context.Context, TaskReport, []TaskReportItem, string, string) error
	ReadTaskReport(context.Context, string, int, int) (TaskReport, []TaskReportItem, error)
	AuthorizeTaskReportCosts(context.Context) error
	TaskReportCostSource(context.Context, []TaskReportItem, time.Time, int) (TaskReportCostSource, error)
	AuditTaskReportCosts(context.Context, string, map[string]any) error
	AuthorizeTaskReportExport(context.Context, bool) error
	SaveTaskReportExport(context.Context, TaskReportExport) (TaskReportExport, error)
	FindTaskReportExport(context.Context, string, string) (TaskReportExport, error)
	AuditTaskReportExport(context.Context, string, map[string]any) error
}

type TaskReportTransaction func(context.Context, string, func(TaskReportStore) error) error
type TaskReports struct {
	within TaskReportTransaction
}

func NewTaskReports(within TaskReportTransaction) *TaskReports {
	return &TaskReports{within: within}
}

func (s *TaskReports) Create(ctx context.Context, actionKey string, request TaskReportRequest) (TaskReport, error) {
	if s == nil || s.within == nil {
		return TaskReport{}, ErrUnavailable
	}
	if !reportActionKey.MatchString(actionKey) {
		return TaskReport{}, kernel.ErrInvalid
	}
	if request.CostPurpose != nil && !validTaskReportCostPurpose(*request.CostPurpose) {
		return TaskReport{}, kernel.ErrInvalid
	}
	if request.AsOf != nil {
		at := request.AsOf.UTC()
		request.AsOf = &at
	}
	filter, windows, err := request.cohort()
	if err != nil {
		return TaskReport{}, err
	}
	requestJSON, err := json.Marshal(request)
	if err != nil {
		return TaskReport{}, kernel.ErrInvalid
	}
	digest := sha256.Sum256(requestJSON)
	requestDigest := hex.EncodeToString(digest[:])
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var out TaskReport
	err = s.within(ctx, permissions.VideoTaskRead, func(store TaskReportStore) error {
		if request.CostPurpose != nil {
			if err := store.AuthorizeTaskReportCosts(ctx); err != nil {
				return err
			}
		}
		prior, err := taskReportReceipt(ctx, store, actionKey, requestDigest)
		if err != nil {
			return err
		}
		if prior.ID != "" {
			out = prior
			return auditTaskReportCosts(ctx, store, out, "replay", 0, 0)
		}
		if filter.WorkspaceID != "" {
			exists, err := store.WorkspaceExists(ctx, filter.WorkspaceID)
			if err != nil {
				return err
			}
			if !exists {
				return kernel.ErrNotFound
			}
		}
		at, err := store.SourceReadAt(ctx)
		if err != nil {
			return err
		}
		asOf := at
		if filter.AsOf != nil {
			if filter.AsOf.After(at) {
				return kernel.ErrInvalid
			}
			asOf = filter.AsOf.UTC()
		}
		items, err := store.TaskReportItems(ctx, filter, windows, at, maxReportItems+1)
		if err != nil {
			return err
		}
		if len(items) > maxReportItems {
			return kernel.ErrInvalid
		}
		summary, err := store.TaskReportSummary(ctx, filter, windows, at)
		if err != nil {
			return err
		}
		if summary.Total != int64(len(items)) {
			return kernel.ErrConflict
		}
		summary.AsOf, summary.ReadAt = asOf, at
		for i := range items {
			switch items[i].Outcome {
			case "succeeded", "failed", "canceled", "user_not_continued":
			default:
				items[i].Outcome = "unfinished"
			}
		}
		summary.setRates()
		timingSource, err := store.TaskReportTimingSource(ctx, items, summary.AsOf, MaxTaskTimingFacts)
		if err != nil {
			return err
		}
		if err := SetTaskTimings(items, timingSource, summary.AsOf); err != nil {
			return err
		}
		out = TaskReport{
			ID: kernel.NewID(), WorkspaceID: request.WorkspaceID, FromDate: request.FromDate, BeforeDate: request.BeforeDate,
			TimeZone: request.TimeZone, CreationWindows: windows, CriteriaVersion: taskReportCriteria, TimingCriteriaVersion: taskReportTimingCriteria, Summary: summary,
			Filters: request.Filters,
		}
		if request.CostPurpose != nil {
			source, err := store.TaskReportCostSource(ctx, items, summary.AsOf, maxReportItems)
			if err != nil {
				return err
			}
			out.Costs, err = freezeTaskReportCosts(items, source, *request.CostPurpose)
			if err != nil {
				return err
			}
		}
		if err := store.InsertTaskReport(ctx, out, items, actionKey, requestDigest); err != nil {
			return err
		}
		return auditTaskReportCosts(ctx, store, out, "create", 0, 0)
	})
	if errors.Is(err, ErrReportActionRace) {
		err = s.within(ctx, permissions.VideoTaskRead, func(store TaskReportStore) error {
			var err error
			out, err = taskReportReceipt(ctx, store, actionKey, requestDigest)
			if err == nil && out.ID == "" {
				return kernel.ErrConflict
			}
			if err != nil || out.Costs == nil {
				return err
			}
			if err := store.AuthorizeTaskReportCosts(ctx); err != nil {
				return err
			}
			return auditTaskReportCosts(ctx, store, out, "replay", 0, 0)
		})
	}
	if err != nil {
		return TaskReport{}, err
	}
	return out, nil
}

func taskReportReceipt(ctx context.Context, store TaskReportStore, actionKey, requestDigest string) (TaskReport, error) {
	report, priorDigest, err := store.FindTaskReportAction(ctx, actionKey)
	if err == nil && report.ID != "" && priorDigest != requestDigest {
		return TaskReport{}, kernel.ErrConflict
	}
	return report, err
}

func (s *TaskReports) Read(ctx context.Context, id string, offset, limit int) (TaskReportPage, error) {
	if s == nil || s.within == nil {
		return TaskReportPage{}, ErrUnavailable
	}
	if !resourceID.MatchString(id) || offset < 0 || offset > maxReportItems || limit < 1 || limit > 100 {
		return TaskReportPage{}, kernel.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var page TaskReportPage
	err := s.within(ctx, permissions.VideoTaskRead, func(store TaskReportStore) error {
		var err error
		page.Report, page.Items, err = store.ReadTaskReport(ctx, id, offset, limit)
		if err != nil || page.Report.Costs == nil {
			return err
		}
		if err := store.AuthorizeTaskReportCosts(ctx); err != nil {
			if !errors.Is(err, kernel.ErrForbidden) {
				return err
			}
			page.Report.Costs = nil
			page.Report.CostVisibility = "forbidden"
			for i := range page.Items {
				page.Items[i].CostEvidence = nil
			}
			return nil
		}
		return auditTaskReportCosts(ctx, store, page.Report, "read", offset, len(page.Items))
	})
	if err != nil {
		return TaskReportPage{}, err
	}
	if next := offset + len(page.Items); len(page.Items) > 0 && int64(next) < page.Report.Summary.Total {
		page.NextOffset = &next
	}
	return page, nil
}

func (r TaskReportRequest) cohort() (TaskCohort, []TaskCreationWindow, error) {
	windows, err := taskDateWindows(r.FromDate, r.BeforeDate, r.TimeZone)
	if err != nil {
		return TaskCohort{}, nil, err
	}
	filter := TaskCohort{CreatedFrom: windows[0].From, CreatedBefore: windows[len(windows)-1].Before, AsOf: r.AsOf}
	if r.Filters != nil {
		filter.Filters = *r.Filters
	}
	if r.WorkspaceID != nil {
		if *r.WorkspaceID == "" {
			return TaskCohort{}, nil, kernel.ErrInvalid
		}
		filter.WorkspaceID = *r.WorkspaceID
	}
	if !filter.valid() {
		return TaskCohort{}, nil, kernel.ErrInvalid
	}
	return filter, windows, nil
}

func taskDateWindows(fromDate, beforeDate, timeZone string) ([]TaskCreationWindow, error) {
	if timeZone == "" || timeZone == "Local" || len(timeZone) > 100 {
		return nil, kernel.ErrInvalid
	}
	zone, err := time.LoadLocation(timeZone)
	if err != nil {
		return nil, kernel.ErrInvalid
	}
	from, err := time.Parse(time.DateOnly, fromDate)
	if err != nil || from.Year() < 1 {
		return nil, kernel.ErrInvalid
	}
	before, err := time.Parse(time.DateOnly, beforeDate)
	if err != nil || !before.After(from) || before.Sub(from) > 366*24*time.Hour {
		return nil, kernel.ErrInvalid
	}
	windows := reportDayWindows(from, before, zone)
	if len(windows) == 0 {
		return nil, kernel.ErrInvalid
	}
	return windows, nil
}

// Intersect each zone period with the requested local date interval. A clock
// rolled back across midnight can split one reported day into two UTC spans.
func reportDayWindows(from, before time.Time, zone *time.Location) []TaskCreationWindow {
	var windows []TaskCreationWindow
	stop := before.Add(36 * time.Hour)
	for instant := from.Add(-36 * time.Hour); instant.Before(stop); {
		inZone := instant.In(zone)
		_, offset := inZone.Zone()
		_, end := inZone.ZoneBounds()
		if !end.IsZero() && !end.After(instant) {
			// Go's POSIX extension can end the last period of a leap year
			// after 365 days. Recheck the offset at the next UTC year boundary.
			end = instant.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
		}
		if end.IsZero() || end.After(stop) {
			end = stop
		}
		shift := time.Duration(offset) * time.Second
		start := from.Add(-shift)
		if start.Before(instant) {
			start = instant
		}
		finish := before.Add(-shift)
		if finish.After(end) {
			finish = end
		}
		if finish.After(start) {
			last := len(windows) - 1
			if last >= 0 && windows[last].Before.Equal(start) {
				windows[last].Before = finish.UTC()
			} else {
				windows = append(windows, TaskCreationWindow{From: start.UTC(), Before: finish.UTC()})
			}
		}
		instant = end
	}
	return windows
}
