package workflow

import (
	"reflect"
	"testing"
	"time"
)

func TestJobTimingWindowsExcludeDeferralAndRetainExpiredLeaseGap(t *testing.T) {
	base := time.Date(2026, 11, 19, 5, 0, 0, 0, time.UTC)
	at := func(sec int) time.Time { return base.Add(time.Duration(sec) * time.Second) }
	point := func(sec int) *time.Time {
		value := at(sec)
		return &value
	}
	facts := []JobTimingFact{
		{Kind: "registered", At: at(0), ReadyAt: point(0), Revision: 1},
		{Kind: "claimed", At: at(2), LeaseUntil: point(6), Revision: 2, Fence: 1},
		{Kind: "renewed", At: at(4), LeaseUntil: point(10), Revision: 3, Fence: 1},
		{Kind: "claimed", At: at(12), LeaseUntil: point(18), Revision: 4, Fence: 2},
		{Kind: "deferred", At: at(14), ReadyAt: point(20), Revision: 5, Fence: 2},
		{Kind: "claimed", At: at(22), LeaseUntil: point(30), Revision: 6, Fence: 3},
		{Kind: "closed", At: at(24), Revision: 7, Fence: 3},
	}
	got := ReconstructJobTiming(facts, at(40))
	expected := JobTimingWindows{
		Complete: true,
		Queue:    []JobTimeWindow{{From: at(0), Before: at(2)}, {From: at(10), Before: at(12)}, {From: at(20), Before: at(22)}},
		Leased:   []JobTimeWindow{{From: at(2), Before: at(10)}, {From: at(12), Before: at(14)}, {From: at(22), Before: at(24)}},
	}
	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("timing windows: %#v", got)
	}
	got = ReconstructJobTiming(facts, at(8))
	expected.Queue = expected.Queue[:1]
	expected.Leased = []JobTimeWindow{{From: at(2), Before: at(8)}}
	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("future transition changed historical cutoff: %#v", got)
	}
}

func TestJobTimingWindowsKeepBlockedAndLegacyJobsDistinct(t *testing.T) {
	base := time.Date(2026, 11, 19, 5, 0, 0, 0, time.UTC)
	rescheduled := base.Add(2 * time.Second)
	ready := base.Add(4 * time.Second)
	facts := []JobTimingFact{
		{Kind: "registered", At: base, Revision: 1},
		{Kind: "scheduled", At: base.Add(time.Second), ReadyAt: &rescheduled, Revision: 2},
		{Kind: "ready", At: ready, ReadyAt: &ready, Revision: 3},
	}
	if got := ReconstructJobTiming(facts, rescheduled); !got.Complete || len(got.Queue) != 0 || len(got.Leased) != 0 {
		t.Fatalf("blocked work counted as queue or execution: %#v", got)
	}
	cutoff := ready.Add(time.Second)
	if got := ReconstructJobTiming(facts, cutoff); !got.Complete || !reflect.DeepEqual(got.Queue, []JobTimeWindow{{From: ready, Before: cutoff}}) {
		t.Fatalf("readiness missing from cutoff: %#v", got)
	}
	if got := ReconstructJobTiming(facts[1:], cutoff); got.Complete || len(got.Queue) != 0 {
		t.Fatalf("legacy job was assigned an invented start: %#v", got)
	}
}
