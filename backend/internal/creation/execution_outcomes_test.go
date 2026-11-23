package creation

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestTaskOutcomeRequiresBusinessScopeAndFinalTechnicalFact(t *testing.T) {
	cases := []struct {
		name  string
		facts TaskExecutionFacts
		want  string
	}{
		{"root_only", TaskExecutionFacts{Phase: "production", RootStatus: "succeeded"}, "running"},
		{"preview_completed", TaskExecutionFacts{Phase: "preview", RootStatus: "succeeded", ExecutionStatus: "succeeded", Cycle: 1}, "awaiting_confirmation"},
		{"all_jobs_without_final", TaskExecutionFacts{Phase: "production", RootStatus: "succeeded", ExecutionStatus: "succeeded", Cycle: 1}, "running"},
		{"final_without_technical", TaskExecutionFacts{Phase: "production", RootStatus: "succeeded", ExecutionStatus: "succeeded", Cycle: 1, FinalSelected: true}, "running"},
		{"technical_success", TaskExecutionFacts{Phase: "production", RootStatus: "succeeded", ExecutionStatus: "succeeded", Cycle: 1, FinalSelected: true, TechnicalState: "succeeded"}, "succeeded"},
		{"technical_failure", TaskExecutionFacts{Phase: "production", RootStatus: "succeeded", ExecutionStatus: "succeeded", Cycle: 1, FinalSelected: true, TechnicalState: "failed"}, "failed"},
		{"script_failed_before_graph", TaskExecutionFacts{Phase: "preview", RootStatus: "failed"}, "failed"},
		{"recovery_running", TaskExecutionFacts{Phase: "production", RootStatus: "succeeded", ExecutionStatus: "running", Cycle: 2, FinalSelected: true, TechnicalState: "succeeded"}, "running"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := EvaluateTaskExecution(c.facts)
			if err != nil || got != c.want {
				t.Fatalf("got %s, %v; want %s", got, err, c.want)
			}
		})
	}
}

type outcomeRecorderMemory struct {
	current  TaskOutcome
	closed   bool
	queryErr error
	writes   int
}

func (m *outcomeRecorderMemory) TaskScopeClosed(context.Context, string, string) (bool, error) {
	return m.closed, m.queryErr
}
func (m *outcomeRecorderMemory) ReadTaskOutcome(context.Context, string, string) (TaskOutcome, error) {
	return m.current, nil
}
func (m *outcomeRecorderMemory) LockTaskOutcome(context.Context, string, string) (TaskOutcome, error) {
	return m.current, nil
}
func (m *outcomeRecorderMemory) DBNow(context.Context) (time.Time, error) {
	return time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC), nil
}
func (m *outcomeRecorderMemory) AppendTaskOutcome(_ context.Context, _ TaskOutcome, e TaskOutcomeEvent) error {
	m.writes++
	m.current = e.TaskOutcome
	return nil
}

func TestTaskOutcomeClosureAndReadFailureCannotPublish(t *testing.T) {
	failure := errors.New("closure facts unavailable")
	for _, tc := range []struct {
		name   string
		closed bool
		err    error
	}{
		{"closed", true, nil}, {"query_failed", false, failure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := TaskOutcome{TaskID: "task", ScopeID: "scope", Status: "running", Cycle: 1, Revision: 4}
			m := &outcomeRecorderMemory{current: before, closed: tc.closed, queryErr: tc.err}
			got, err := RecordTaskOutcomeTx(context.Background(), m, ExecutionScope{TaskID: "task", RootJobID: "scope", Phase: "production"}, TaskExecutionFacts{Phase: "production", RootStatus: "succeeded", ExecutionStatus: "succeeded", Cycle: 2, FinalSelected: true, TechnicalState: "succeeded"})
			if !errors.Is(err, tc.err) || m.writes != 0 || m.current != before || (tc.closed && got != before) {
				t.Fatal("closure failure changed outcome", got, err, m.current, m.writes)
			}
		})
	}
}
