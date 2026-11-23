package testutil

import (
	"encoding/json"
	"os"
	"sync"
	"time"
)

type fixtureReporter interface {
	Helper()
	Name() string
	Failed() bool
	Cleanup(func())
	Logf(string, ...any)
}

// FixturePhase records a monotonic, inclusive duration when TEST_FIXTURE_TIMING
// is true. Call the returned function at the phase boundary. Cleanup records a
// phase interrupted by Fatal; test_failed describes the test at reporting time,
// not an independent verdict on the operation. Nested phases must not be summed.
// Callers use fixed phase labels and never pass connection or business data.
func FixturePhase(t fixtureReporter, phase string) func() {
	t.Helper()
	if os.Getenv("TEST_FIXTURE_TIMING") != "true" {
		return func() {}
	}
	started := time.Now()
	var once sync.Once
	finish := func() {
		once.Do(func() {
			reportFixtureDuration(t, phase, time.Since(started))
		})
	}
	t.Cleanup(finish)
	return finish
}

// FixtureObserver adapts already-measured durations to the same test log.
// Callers supply fixed labels. A nil observer leaves the measured path untouched.
func FixtureObserver(t fixtureReporter, prefix string) func(string, time.Duration) {
	t.Helper()
	if os.Getenv("TEST_FIXTURE_TIMING") != "true" {
		return nil
	}
	return func(phase string, duration time.Duration) {
		reportFixtureDuration(t, prefix+phase, duration)
	}
}

func reportFixtureDuration(t fixtureReporter, phase string, duration time.Duration) {
	t.Helper()
	event := struct {
		Test       string  `json:"test"`
		Phase      string  `json:"phase"`
		ElapsedMS  float64 `json:"elapsed_ms"`
		TestFailed bool    `json:"test_failed"`
	}{t.Name(), phase, float64(duration.Nanoseconds()) / 1e6, t.Failed()}
	raw, _ := json.Marshal(event)
	t.Logf("FIXTURE_TIMING %s", raw)
}
