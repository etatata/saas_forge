package monitoring

import (
	"cmp"
	"slices"
	"time"

	"dianying.local/backend/internal/ai"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

type TaskReportTiming struct {
	QueueMs        *int64 `json:"queueMs"`
	ExecutionMs    *int64 `json:"executionMs"`
	ElapsedMs      *int64 `json:"elapsedMs"`
	ProviderWaitMs *int64 `json:"providerWaitMs,omitempty"`
}

type TaskReportTimingSource struct {
	Runs     []workflow.CostReportRun
	Jobs     []workflow.JobTimingFact
	Outcomes []creation.TaskTimingEvent
	Provider []ai.ProviderTimingFact
}

type taskTimingWindows struct {
	end                time.Time
	incomplete         bool
	providerIncomplete bool
	queue              []workflow.JobTimeWindow
	execution          []workflow.JobTimeWindow
	provider           []workflow.JobTimeWindow
}

type reportJobTiming struct {
	taskIndex int
	end       time.Time
}

func SetTaskTimings(items []TaskReportItem, source TaskReportTimingSource, asOf time.Time) error {
	taskIndex := make(map[workflow.CostReportTask]int, len(items))
	taskWindows := make([]taskTimingWindows, len(items))
	for i := range items {
		item := &items[i]
		taskIndex[workflow.CostReportTask{WorkspaceID: item.WorkspaceID, TaskID: item.ID}] = i
		item.Timing = &TaskReportTiming{}
		end := asOf
		if item.Outcome != "unfinished" {
			if item.OutcomeAt == nil || item.OutcomeAt.After(asOf) {
				continue
			}
			end = *item.OutcomeAt
		}
		if end.Before(item.CreatedAt) {
			continue
		}
		taskWindows[i].end = end
		elapsed := (end.UnixMicro() - item.CreatedAt.UnixMicro()) / 1000
		item.Timing.ElapsedMs = &elapsed
	}
	runIndex := make(map[workflow.ReportRunKey]int, len(source.Runs))
	for _, run := range source.Runs {
		index, found := taskIndex[run.CostReportTask]
		if !found {
			return kernel.ErrConflict
		}
		runIndex[workflow.ReportRunKey{WorkspaceID: run.WorkspaceID, RunID: run.RunID}] = index
	}
	cycleEnds, rootEnds := timingScopeEnds(source.Outcomes)
	facts := source.Jobs
	jobEnds := make(map[string]reportJobTiming)
	// The source query returns each job as one contiguous revision-ordered group.
	for first := 0; first < len(facts); {
		key, job := facts[first].ReportRunKey, facts[first].JobID
		last := first + 1
		for last < len(facts) && facts[last].ReportRunKey == key && facts[last].JobID == job {
			last++
		}
		index, found := runIndex[key]
		if !found {
			return kernel.ErrConflict
		}
		windows := &taskWindows[index]
		end := windows.end
		scope := facts[first].Scope
		if rootEnd, found := rootEnds[scope.RootJobID]; found && rootEnd.Before(end) {
			end = rootEnd
		}
		if scopeEnd, found := cycleEnds[scope]; found && scopeEnd.Before(end) {
			end = scopeEnd
		}
		registeredAfterEnd := facts[first].Kind == "registered" && facts[first].At.After(end)
		if !end.IsZero() && !facts[first].JobCreatedAt.After(end) && !registeredAfterEnd {
			jobEnds[job] = reportJobTiming{taskIndex: index, end: end}
			if !windows.incomplete {
				jobWindows := workflow.ReconstructJobTiming(facts[first:last], end)
				windows.incomplete = !jobWindows.Complete
				windows.queue = append(windows.queue, jobWindows.Queue...)
				windows.execution = append(windows.execution, jobWindows.Leased...)
			}
		}
		first = last
	}
	foldProviderTiming(source.Provider, jobEnds, taskWindows)
	for i, windows := range taskWindows {
		if windows.end.IsZero() {
			continue
		}
		if !windows.incomplete {
			queue := unionJobMilliseconds(windows.queue, items[i].CreatedAt, windows.end)
			execution := unionJobMilliseconds(windows.execution, items[i].CreatedAt, windows.end)
			items[i].Timing.QueueMs = &queue
			items[i].Timing.ExecutionMs = &execution
		}
		if !windows.providerIncomplete {
			provider := unionJobMilliseconds(windows.provider, items[i].CreatedAt, windows.end)
			items[i].Timing.ProviderWaitMs = &provider
		}
	}
	return nil
}

func foldProviderTiming(facts []ai.ProviderTimingFact, jobEnds map[string]reportJobTiming, tasks []taskTimingWindows) {
	for first := 0; first < len(facts); {
		job, attempt := facts[first].JobID, facts[first].AttemptID
		last := first + 1
		for last < len(facts) && facts[last].JobID == job && facts[last].AttemptID == attempt {
			last++
		}
		if scope, found := jobEnds[job]; found && !tasks[scope.taskIndex].providerIncomplete {
			windows, complete := ai.ReconstructProviderWait(facts[first:last], scope.end)
			task := &tasks[scope.taskIndex]
			task.providerIncomplete = !complete
			for _, window := range windows {
				task.provider = append(task.provider, workflow.JobTimeWindow{From: window.From, Before: window.Before})
			}
		}
		first = last
	}
}

// Each outcome stream is in revision order. A root switch also closes jobs
// whose DAG cycle had not yet been reflected in the task outcome stream.
func timingScopeEnds(events []creation.TaskTimingEvent) (map[workflow.JobTimingScope]time.Time, map[string]time.Time) {
	cycleEnds := make(map[workflow.JobTimingScope]time.Time)
	rootEnds := make(map[string]time.Time)
	var lastTask creation.TaskTimingKey
	var previous workflow.JobTimingScope
	for _, event := range events {
		scope := workflow.JobTimingScope{WorkspaceID: event.WorkspaceID, RootJobID: event.ScopeID, Cycle: event.Cycle}
		if event.TaskTimingKey == lastTask && previous.RootJobID != "" && scope != previous {
			if _, ended := cycleEnds[previous]; !ended {
				cycleEnds[previous] = event.RecordedAt
			}
			if scope.RootJobID != previous.RootJobID {
				if _, ended := rootEnds[previous.RootJobID]; !ended {
					rootEnds[previous.RootJobID] = event.RecordedAt
				}
			}
		}
		if scope.RootJobID != "" {
			switch event.Status {
			case "succeeded", "failed", "canceled", "user_not_continued":
				if _, ended := cycleEnds[scope]; !ended {
					cycleEnds[scope] = event.RecordedAt
				}
			}
		}
		lastTask, previous = event.TaskTimingKey, scope
	}
	return cycleEnds, rootEnds
}

func unionJobMilliseconds(windows []workflow.JobTimeWindow, from, before time.Time) int64 {
	slices.SortFunc(windows, func(a, b workflow.JobTimeWindow) int { return cmp.Compare(a.From.UnixMicro(), b.From.UnixMicro()) })
	var total int64
	// Merge intervals after clipping them to the task's observation window.
	start, end := from, from
	for _, window := range windows {
		if window.Before.After(before) {
			window.Before = before
		}
		if window.From.Before(from) {
			window.From = from
		}
		if !window.From.Before(window.Before) {
			continue
		}
		if window.From.After(end) {
			total += end.UnixMicro() - start.UnixMicro()
			start = window.From
		}
		if window.Before.After(end) {
			end = window.Before
		}
	}
	return (total + end.UnixMicro() - start.UnixMicro()) / 1000
}
