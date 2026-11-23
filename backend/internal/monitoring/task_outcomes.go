package monitoring

import (
	"context"
	"time"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring/permissions"
)

type TaskCohort struct {
	WorkspaceID                    string
	CreatedFrom                    time.Time
	CreatedBefore                  time.Time
	AsOf                           *time.Time
	Filters                        TaskFilters
	FromDate, BeforeDate, TimeZone string
	Windows                        []TaskCreationWindow
}

type TaskOutcomeSummary struct {
	ReadAt                  time.Time                      `json:"readAt"`
	AsOf                    time.Time                      `json:"asOf"`
	Total                   int64                          `json:"total"`
	Succeeded               int64                          `json:"succeeded"`
	Failed                  int64                          `json:"failed"`
	Canceled                int64                          `json:"canceled"`
	UserNotContinued        int64                          `json:"userNotContinued"`
	Unfinished              int64                          `json:"unfinished"`
	TechnicalSuccessRate    *float64                       `json:"technicalSuccessRate"`
	TerminalCoverage        *float64                       `json:"terminalCoverage"`
	FirstRound              *TaskRoundMetrics              `json:"firstRound,omitempty"`
	Recovery                *TaskRoundMetrics              `json:"recovery,omitempty"`
	FailureCauses           *[]TaskFailureCauseMetric      `json:"failureCauses,omitempty"`
	UserNotContinuedByStage *[]creation.TaskWaitStageCount `json:"userNotContinuedByStage,omitempty"`
	VersionMetrics          *TaskVersionMetrics            `json:"versionMetrics,omitempty"`
	ProviderAttempts        *TaskProviderAttemptMetrics    `json:"providerAttempts,omitempty"`
}

type TaskRoundMetrics struct {
	Total            int64    `json:"total"`
	Succeeded        int64    `json:"succeeded"`
	Failed           int64    `json:"failed"`
	Canceled         int64    `json:"canceled"`
	UserNotContinued int64    `json:"userNotContinued"`
	Unfinished       int64    `json:"unfinished"`
	SuccessRate      *float64 `json:"successRate"`
}

type TaskFailureCauseMetric struct {
	Phase string `json:"phase"`
	Code  string `json:"code"`
	Tasks int64  `json:"tasks"`
}

type TaskProviderAttemptMetrics struct {
	Total       int64    `json:"total"`
	Succeeded   int64    `json:"succeeded"`
	Failed      int64    `json:"failed"`
	Unfinished  int64    `json:"unfinished"`
	FailureRate *float64 `json:"failureRate"`
}

type TaskVersionMetrics struct {
	Total         int64                 `json:"total"`
	MachineReview TaskReviewMetrics     `json:"machineReview"`
	ManualReview  TaskReviewMetrics     `json:"manualReview"`
	Acceptance    TaskAcceptanceMetrics `json:"acceptance"`
}

type TaskReviewMetrics struct {
	Passed   int64    `json:"passed"`
	Rejected int64    `json:"rejected"`
	PassRate *float64 `json:"passRate"`
}

type TaskAcceptanceMetrics struct {
	Accepted       int64    `json:"accepted"`
	NeedsRepair    int64    `json:"needsRepair"`
	Declined       int64    `json:"declined"`
	AcceptanceRate *float64 `json:"acceptanceRate"`
}

func NewTaskOutcomeSummary(counts creation.TaskOutcomeCounts) TaskOutcomeSummary {
	grouped := make([]TaskFailureCauseMetric, 0, len(counts.FailureCauses))
	for _, fact := range counts.FailureCauses {
		grouped = append(grouped, TaskFailureCauseMetric{Phase: fact.Phase, Code: fact.Code, Tasks: fact.Tasks})
	}
	return TaskOutcomeSummary{
		ReadAt: counts.ReadAt, Total: counts.Total, Succeeded: counts.Succeeded, Failed: counts.Failed,
		Canceled: counts.Canceled, UserNotContinued: counts.Expired,
		FirstRound: taskRoundMetrics(counts.FirstRound), Recovery: taskRoundMetrics(counts.Recovery), FailureCauses: &grouped,
		UserNotContinuedByStage: &counts.UserNotContinuedByStage,
		VersionMetrics:          taskVersionMetrics(counts.VersionMetrics),
		ProviderAttempts:        taskProviderAttemptMetrics(counts.ProviderAttempts),
	}
}

func taskProviderAttemptMetrics(counts creation.TaskProviderAttemptCounts) *TaskProviderAttemptMetrics {
	return &TaskProviderAttemptMetrics{
		Total: counts.Total, Succeeded: counts.Succeeded, Failed: counts.Failed, Unfinished: counts.Unfinished,
		FailureRate: taskMetricRate(counts.Failed, counts.Succeeded+counts.Failed),
	}
}

func taskVersionMetrics(counts creation.TaskVersionCounts) *TaskVersionMetrics {
	acceptance := counts.Acceptance
	return &TaskVersionMetrics{
		Total:         counts.Total,
		MachineReview: taskReviewMetrics(counts.MachineReview),
		ManualReview:  taskReviewMetrics(counts.ManualReview),
		Acceptance: TaskAcceptanceMetrics{
			Accepted: acceptance.Accepted, NeedsRepair: acceptance.NeedsRepair, Declined: acceptance.Declined,
			AcceptanceRate: taskMetricRate(acceptance.Accepted, acceptance.Accepted+acceptance.NeedsRepair+acceptance.Declined),
		},
	}
}

func taskReviewMetrics(counts creation.TaskReviewCounts) TaskReviewMetrics {
	return TaskReviewMetrics{
		Passed: counts.Passed, Rejected: counts.Rejected,
		PassRate: taskMetricRate(counts.Passed, counts.Passed+counts.Rejected),
	}
}

func taskMetricRate(count, denominator int64) *float64 {
	if denominator == 0 {
		return nil
	}
	rate := float64(count) / float64(denominator)
	return &rate
}

func taskRoundMetrics(group creation.TaskOutcomeGroup) *TaskRoundMetrics {
	metric := &TaskRoundMetrics{
		Total: group.Total, Succeeded: group.Succeeded, Failed: group.Failed, Canceled: group.Canceled, UserNotContinued: group.Expired,
		Unfinished: group.Total - group.Succeeded - group.Failed - group.Canceled - group.Expired,
	}
	if denominator := group.Succeeded + group.Failed; denominator != 0 {
		rate := float64(group.Succeeded) / float64(denominator)
		metric.SuccessRate = &rate
	}
	return metric
}

func (c TaskCohort) valid() bool {
	return !c.CreatedFrom.IsZero() && c.CreatedBefore.After(c.CreatedFrom) &&
		(c.AsOf == nil || !c.AsOf.IsZero()) &&
		(c.WorkspaceID == "" || resourceID.MatchString(c.WorkspaceID)) && c.Filters.Valid()
}

func (s *Tasks) SummarizeOutcomes(ctx context.Context, filter TaskCohort) (TaskOutcomeSummary, error) {
	if s == nil || s.within == nil {
		return TaskOutcomeSummary{}, ErrUnavailable
	}
	var out TaskOutcomeSummary
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	err := s.within(ctx, permissions.VideoTaskRead, func(reader TaskReader) error {
		if filter.FromDate != "" || filter.BeforeDate != "" || filter.TimeZone != "" {
			if !filter.CreatedFrom.IsZero() || !filter.CreatedBefore.IsZero() {
				return kernel.ErrInvalid
			}
			windows, err := taskDateWindows(filter.FromDate, filter.BeforeDate, filter.TimeZone)
			if err != nil {
				return err
			}
			filter.Windows = windows
			filter.CreatedFrom, filter.CreatedBefore = windows[0].From, windows[len(windows)-1].Before
		} else {
			if filter.CreatedBefore.Sub(filter.CreatedFrom) > 366*24*time.Hour {
				return kernel.ErrInvalid
			}
			filter.Windows = []TaskCreationWindow{{From: filter.CreatedFrom, Before: filter.CreatedBefore}}
		}
		if !filter.valid() {
			return kernel.ErrInvalid
		}
		if filter.WorkspaceID != "" {
			found, err := reader.WorkspaceExists(ctx, filter.WorkspaceID)
			if err != nil {
				return err
			}
			if !found {
				return kernel.ErrNotFound
			}
		}
		var err error
		out, err = reader.CountTaskOutcomes(ctx, filter)
		return err
	})
	if err != nil {
		return TaskOutcomeSummary{}, err
	}
	out.AsOf = out.ReadAt
	if filter.AsOf != nil {
		if filter.AsOf.After(out.ReadAt) {
			return TaskOutcomeSummary{}, kernel.ErrInvalid
		}
		out.AsOf = filter.AsOf.UTC()
	}
	out.setRates()
	return out, nil
}

func (out *TaskOutcomeSummary) setRates() {
	technical := out.Succeeded + out.Failed
	terminal := technical + out.Canceled + out.UserNotContinued
	out.Unfinished = out.Total - terminal
	if technical != 0 {
		rate := float64(out.Succeeded) / float64(technical)
		out.TechnicalSuccessRate = &rate
	}
	if out.Total != 0 {
		coverage := float64(terminal) / float64(out.Total)
		out.TerminalCoverage = &coverage
	}
}
