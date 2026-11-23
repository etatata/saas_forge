package workflow

import "time"

type ReportRunKey struct {
	WorkspaceID string
	RunID       string
}

type JobTimingScope struct {
	WorkspaceID string
	RootJobID   string
	Cycle       int64
}

// JobTimingFact is one immutable transition visible at the read cutoff.
// A job with no visible observation has an empty kind and revision zero.
type JobTimingFact struct {
	ReportRunKey
	Scope        JobTimingScope
	JobID        string
	JobCreatedAt time.Time
	Kind         string
	Revision     int64
	Fence        int64
	At           time.Time
	ReadyAt      *time.Time
	LeaseUntil   *time.Time
}

type JobTimeWindow struct {
	From   time.Time
	Before time.Time
}

type JobTimingWindows struct {
	Complete bool
	Queue    []JobTimeWindow
	Leased   []JobTimeWindow
}

// ReconstructJobTiming folds one job's observations in revision order. An
// expired lease returns to the runnable queue until another transition.
func ReconstructJobTiming(facts []JobTimingFact, cutoff time.Time) JobTimingWindows {
	if len(facts) == 0 || facts[0].Kind != "registered" || facts[0].At.After(cutoff) {
		return JobTimingWindows{}
	}
	first := facts[0]
	out := JobTimingWindows{Complete: true}
	at, revision, fence := first.At, first.Revision, first.Fence
	readyAt := first.ReadyAt
	var leaseUntil *time.Time
	advance := func(before time.Time) {
		if leaseUntil != nil {
			out.Leased = appendJobTime(out.Leased, at, earlierJobTime(before, *leaseUntil))
			out.Queue = appendJobTime(out.Queue, laterJobTime(at, *leaseUntil), before)
		} else if readyAt != nil {
			out.Queue = appendJobTime(out.Queue, laterJobTime(at, *readyAt), before)
		}
		at = before
	}
	for _, fact := range facts[1:] {
		if fact.At.After(cutoff) {
			break
		}
		if fact.WorkspaceID != first.WorkspaceID || fact.RunID != first.RunID || fact.JobID != first.JobID || fact.Revision <= revision || fact.At.Before(at) {
			return JobTimingWindows{}
		}
		advance(fact.At)
		switch fact.Kind {
		case "claimed":
			if fact.Fence != fence+1 || fact.LeaseUntil == nil {
				return JobTimingWindows{}
			}
			fence = fact.Fence
			readyAt, leaseUntil = nil, fact.LeaseUntil
		case "renewed":
			if fact.Fence != fence || leaseUntil == nil || fact.LeaseUntil == nil {
				return JobTimingWindows{}
			}
			leaseUntil = fact.LeaseUntil
		case "ready":
			if leaseUntil != nil {
				return JobTimingWindows{}
			}
			readyAt = fact.ReadyAt
		case "deferred":
			readyAt, leaseUntil = fact.ReadyAt, nil
		case "scheduled":
			if readyAt != nil {
				readyAt = fact.ReadyAt
			}
		case "closed":
			readyAt, leaseUntil = nil, nil
		default:
			return JobTimingWindows{}
		}
		revision = fact.Revision
	}
	advance(cutoff)
	return out
}

func appendJobTime(windows []JobTimeWindow, from, before time.Time) []JobTimeWindow {
	if !from.Before(before) {
		return windows
	}
	if last := len(windows) - 1; last >= 0 && windows[last].Before.Equal(from) {
		windows[last].Before = before
		return windows
	}
	return append(windows, JobTimeWindow{From: from, Before: before})
}

func earlierJobTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func laterJobTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
