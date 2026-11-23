package ai

import "time"

// ProviderTimingFact keeps only the evidence needed to reconstruct an
// attempt's wait. No provider identities, response bodies or URLs are exposed.
type ProviderTimingFact struct {
	WorkspaceID, RunID, JobID, AttemptID string
	RecordedAt                           time.Time
	Direction                            EvidenceDirection
	TransportState, SubmissionState      string
	CallID                               string
	Timing                               ProviderTransportTiming
}

type ProviderWaitWindow struct {
	From, Before time.Time
}

// ReconstructProviderWait consumes one attempt's evidence in capture order.
// An open asynchronous submit covers polling and unresolved reconciliation
// up to the scope cutoff. A permit alone cannot prove the start of a call.
func ReconstructProviderWait(facts []ProviderTimingFact, cutoff time.Time) ([]ProviderWaitWindow, bool) {
	var windows []ProviderWaitWindow
	var pendingFrom, terminalAt, permitAt time.Time
	var submission, receiptClosed, observedResponse bool
	var prepared []ProviderTimingFact
	preparedCalls := make(map[string]ProviderTimingFact)
	observedCalls := make(map[string]EvidenceDirection)
	for _, fact := range facts {
		visibleInScope := !fact.RecordedAt.After(cutoff)
		if fact.SubmissionState != "" {
			if fact.SubmissionState == "submitting" {
				permitAt = fact.RecordedAt
			}
			if visibleInScope {
				submission = true
				switch fact.SubmissionState {
				case "succeeded", "failed", "rejected":
					receiptClosed = true
				}
			}
			continue
		}
		if fact.TransportState == "prepared" {
			if fact.CallID != "" {
				preparedCalls[fact.CallID] = fact
			}
			// The submission permit separately accounts for unresolved POSTs.
			if fact.Direction != EvidenceRequest {
				prepared = append(prepared, fact)
			}
			continue
		}
		if fact.Timing.IsZero() {
			if visibleInScope {
				return nil, false
			}
			continue
		}
		timing := fact.Timing
		preparation := preparedCalls[fact.CallID]
		direction := fact.Direction
		if direction == EvidenceResponse {
			direction = EvidenceRequest
		}
		startedAfter := time.Time{}
		if preparation.Direction == direction {
			startedAfter = preparation.RecordedAt
		}
		if fact.Direction == EvidenceResponse && permitAt.After(startedAfter) {
			startedAfter = permitAt
		}
		// Registration uses the database clock and the transport uses the worker
		// clock. A fact can establish a wait only if their causal order agrees.
		relevant := visibleInScope || !timing.From.After(cutoff) ||
			(!startedAfter.IsZero() && !startedAfter.After(cutoff))
		if relevant && (!timing.valid() || timing.Before.After(fact.RecordedAt) || timing.From.Before(startedAfter)) {
			return nil, false
		}
		if fact.CallID != "" {
			observedCalls[fact.CallID] = fact.Direction
		}
		if fact.Direction == EvidenceResponse {
			observedResponse = true
		}
		if timing.From.After(cutoff) {
			continue
		}
		switch timing.AsyncState {
		case "unproven":
			return nil, false
		case "pending":
			if pendingFrom.IsZero() || timing.From.Before(pendingFrom) {
				pendingFrom = timing.From
			}
		case "terminal":
			if terminalAt.IsZero() || timing.Before.Before(terminalAt) {
				terminalAt = timing.Before
			}
		}
		windows = appendProviderWindow(windows, timing.From, timing.Before, cutoff)
	}
	if submission && !observedResponse {
		return nil, false
	}
	if !pendingFrom.IsZero() {
		if terminalAt.IsZero() {
			if receiptClosed {
				return nil, false
			}
			terminalAt = cutoff
		}
		if terminalAt.Before(pendingFrom) {
			return nil, false
		}
		windows = appendProviderWindow(windows, pendingFrom, terminalAt, cutoff)
	}
	for _, pending := range prepared {
		if pending.RecordedAt.After(cutoff) || (pending.CallID != "" && observedCalls[pending.CallID] == pending.Direction) {
			continue
		}
		if pending.Direction != EvidencePoll || pendingFrom.IsZero() || pending.RecordedAt.Before(pendingFrom) || terminalAt.Before(cutoff) {
			return nil, false
		}
	}
	return windows, true
}

func appendProviderWindow(windows []ProviderWaitWindow, from, before, cutoff time.Time) []ProviderWaitWindow {
	if before.After(cutoff) {
		before = cutoff
	}
	if from.Before(before) {
		return append(windows, ProviderWaitWindow{From: from, Before: before})
	}
	return windows
}
