package testutil

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

type phaseRecorder struct {
	logs     []string
	cleanups []func()
	failed   bool
}

func (r *phaseRecorder) Helper()          {}
func (r *phaseRecorder) Name() string     { return "synthetic-test" }
func (r *phaseRecorder) Failed() bool     { return r.failed }
func (r *phaseRecorder) Cleanup(f func()) { r.cleanups = append(r.cleanups, f) }
func (r *phaseRecorder) Logf(format string, args ...any) {
	r.logs = append(r.logs, fmt.Sprintf(format, args...))
}

func TestFixtureTimingReportsOnceAndRetainsFailure(t *testing.T) {
	t.Setenv("TEST_FIXTURE_TIMING", "true")
	r := &phaseRecorder{}
	finish := FixturePhase(r, "database.migrate")
	r.failed = true
	finish()
	finish()
	for _, f := range r.cleanups {
		f()
	}
	if len(r.logs) != 1 {
		t.Fatalf("expected one phase event, got %d", len(r.logs))
	}
	var event struct {
		Test       string  `json:"test"`
		Phase      string  `json:"phase"`
		ElapsedMS  float64 `json:"elapsed_ms"`
		TestFailed bool    `json:"test_failed"`
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(r.logs[0], "FIXTURE_TIMING ")), &event); err != nil {
		t.Fatal(err)
	}
	if event.Test != r.Name() || event.Phase != "database.migrate" || event.ElapsedMS < 0 || !event.TestFailed {
		t.Fatalf("invalid event: %+v", event)
	}
}

func TestFixtureTimingCleanupReportsUnfinishedPhase(t *testing.T) {
	t.Setenv("TEST_FIXTURE_TIMING", "true")
	r := &phaseRecorder{}
	FixturePhase(r, "admission.seed")
	r.failed = true
	for _, f := range r.cleanups {
		f()
	}
	if len(r.logs) != 1 || !strings.Contains(r.logs[0], `"test_failed":true`) {
		t.Fatalf("missing interrupted phase: %v", r.logs)
	}
}

func TestFixtureTimingDisabledHasNoEventsOrCleanup(t *testing.T) {
	t.Setenv("TEST_FIXTURE_TIMING", "")
	r := &phaseRecorder{}
	FixturePhase(r, "database.create")()
	if FixtureObserver(r, "compose.") != nil {
		t.Fatal("disabled timing returned an observer")
	}
	if len(r.logs) != 0 || len(r.cleanups) != 0 {
		t.Fatal("disabled timing registered work")
	}
}

func TestFixtureTimingObserverKeepsMeasuredDurationAndPrefix(t *testing.T) {
	t.Setenv("TEST_FIXTURE_TIMING", "true")
	r := &phaseRecorder{}
	FixtureObserver(r, "compose.")("encode", 1250*time.Microsecond)
	if len(r.logs) != 1 || len(r.cleanups) != 0 {
		t.Fatalf("unexpected observer records: %v", r.logs)
	}
	if !strings.Contains(r.logs[0], `"phase":"compose.encode","elapsed_ms":1.25`) {
		t.Fatalf("observer changed its scope or duration: %s", r.logs[0])
	}
}
