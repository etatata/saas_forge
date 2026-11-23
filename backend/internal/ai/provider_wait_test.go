package ai

import (
	"reflect"
	"testing"
	"time"
)

func TestProviderWaitKeepsOneAsynchronousWindowUntilVerifiedTerminal(t *testing.T) {
	at := providerTimingSeconds()
	facts := []ProviderTimingFact{
		{SubmissionState: "submitting", RecordedAt: at(0)},
		{SubmissionState: "accepted", RecordedAt: at(3)},
		{Direction: EvidenceResponse, RecordedAt: at(3), Timing: ProviderTransportTiming{From: at(2), Before: at(3), AsyncState: "pending"}},
		{Direction: EvidencePoll, TransportState: "prepared", RecordedAt: at(5), CallID: "poll-1"},
		{Direction: EvidencePoll, RecordedAt: at(6), CallID: "poll-1", Timing: ProviderTransportTiming{From: at(5), Before: at(6)}},
	}
	if got, complete := ReconstructProviderWait(facts, at(7)); !complete || !reflect.DeepEqual(got[len(got)-1], ProviderWaitWindow{From: at(2), Before: at(7)}) {
		t.Fatalf("open wait should reach the cutoff: %+v %v", got, complete)
	}
	facts = append(facts,
		ProviderTimingFact{Direction: EvidencePoll, TransportState: "prepared", RecordedAt: at(7), CallID: "poll-2"},
		ProviderTimingFact{Direction: EvidencePoll, RecordedAt: at(8), CallID: "poll-2", Timing: ProviderTransportTiming{From: at(7), Before: at(8), AsyncState: "terminal"}},
		ProviderTimingFact{Direction: EvidenceRetrieval, TransportState: "prepared", RecordedAt: at(9), CallID: "retrieval"},
		ProviderTimingFact{Direction: EvidenceRetrieval, RecordedAt: at(10), CallID: "retrieval", Timing: ProviderTransportTiming{From: at(9), Before: at(10)}},
	)
	if got, complete := ReconstructProviderWait(facts, at(15)); !complete || !reflect.DeepEqual(got[len(got)-1], ProviderWaitWindow{From: at(2), Before: at(8)}) {
		t.Fatalf("terminal provider response did not stop the wait: %+v %v", got, complete)
	}
}

func TestProviderWaitDistinguishesPermitAndLegacyFromObservedTransport(t *testing.T) {
	at := providerTimingSeconds()
	permit := ProviderTimingFact{SubmissionState: "submitting", RecordedAt: at(0)}
	legacy := ProviderTimingFact{Direction: EvidenceResponse, TransportState: "response_received", RecordedAt: at(2)}
	synchronous := ProviderTimingFact{Direction: EvidenceResponse, RecordedAt: at(2), Timing: ProviderTransportTiming{From: at(1), Before: at(2)}}
	for _, facts := range [][]ProviderTimingFact{{permit}, {permit, legacy}} {
		if _, complete := ReconstructProviderWait(facts, at(5)); complete {
			t.Fatal("timing was invented without proof", facts)
		}
	}
	got, complete := ReconstructProviderWait([]ProviderTimingFact{permit, synchronous}, at(5))
	if !complete || !reflect.DeepEqual(got, []ProviderWaitWindow{{From: at(1), Before: at(2)}}) {
		t.Fatalf("synchronous response should cover actual transport: %+v %v", got, complete)
	}
	if _, complete := ReconstructProviderWait([]ProviderTimingFact{permit, synchronous, {Direction: EvidenceRetrieval, TransportState: "prepared", RecordedAt: at(4)}}, at(5)); complete {
		t.Fatal("unmeasured retrieval reported as complete")
	}
}

func providerTimingSeconds() func(int) time.Time {
	base := time.Date(2026, 11, 19, 5, 0, 0, 0, time.UTC)
	return func(sec int) time.Time { return base.Add(time.Duration(sec) * time.Second) }
}

func TestProviderWaitDoesNotUseUntimedLateCaptureToClearEarlierPreparation(t *testing.T) {
	at := providerTimingSeconds()
	facts := []ProviderTimingFact{
		{Direction: EvidenceResponse, RecordedAt: at(2), Timing: ProviderTransportTiming{From: at(1), Before: at(2), AsyncState: "pending"}},
		{Direction: EvidencePoll, RecordedAt: at(7), Timing: ProviderTransportTiming{From: at(6), Before: at(7), AsyncState: "terminal"}},
		{Direction: EvidenceRetrieval, TransportState: "prepared", RecordedAt: at(9), CallID: "retrieval"},
		{Direction: EvidenceRetrieval, TransportState: "response_received", RecordedAt: at(12), CallID: "retrieval"},
	}
	if _, complete := ReconstructProviderWait(facts, at(10)); complete {
		t.Fatal("untimed late observation hid an earlier preparation")
	}
	facts[3].Timing = ProviderTransportTiming{From: at(11), Before: at(12)}
	if windows, complete := ReconstructProviderWait(facts, at(10)); !complete || len(windows) == 0 ||
		!windows[len(windows)-1].Before.Equal(at(7)) {
		t.Fatal("measured retrieval entirely after scope affected its waiting", windows)
	}
}

func TestProviderWaitDoesNotPairRetriedRetrievalWithTheAbandonedCall(t *testing.T) {
	at := providerTimingSeconds()
	facts := []ProviderTimingFact{
		{Direction: EvidenceResponse, RecordedAt: at(2), Timing: ProviderTransportTiming{From: at(1), Before: at(2), AsyncState: "pending"}},
		{Direction: EvidencePoll, RecordedAt: at(7), Timing: ProviderTransportTiming{From: at(6), Before: at(7), AsyncState: "terminal"}},
		{Direction: EvidenceRetrieval, TransportState: "prepared", RecordedAt: at(9), CallID: "abandoned"},
		{Direction: EvidenceRetrieval, TransportState: "prepared", RecordedAt: at(11), CallID: "retry"},
		{Direction: EvidenceRetrieval, RecordedAt: at(12), CallID: "retry", Timing: ProviderTransportTiming{From: at(11), Before: at(12)}},
	}
	if _, complete := ReconstructProviderWait(facts, at(10)); complete {
		t.Fatal("the retry incorrectly completed an unobserved older call")
	}
}

func TestProviderWaitDoesNotReportZeroWhenClocksDisagreeAtTheCutoff(t *testing.T) {
	at := providerTimingSeconds()
	facts := []ProviderTimingFact{
		{SubmissionState: "submitting", RecordedAt: at(3)},
		{Direction: EvidenceResponse, RecordedAt: at(4), Timing: ProviderTransportTiming{From: at(6), Before: at(7), AsyncState: "pending"}},
	}
	if _, complete := ReconstructProviderWait(facts, at(5)); complete {
		t.Fatal("the recorded response proves an external call, but its measured start is after the cutoff")
	}
}

func TestProviderWaitDoesNotUseAResponseDatedBeforeItsTransportEnded(t *testing.T) {
	at := providerTimingSeconds()
	facts := []ProviderTimingFact{
		{Direction: EvidenceResponse, RecordedAt: at(4), Timing: ProviderTransportTiming{From: at(3), Before: at(7)}},
	}
	for _, cutoff := range []time.Time{at(6), at(8)} {
		if _, complete := ReconstructProviderWait(facts, cutoff); complete {
			t.Fatalf("an observed response cannot finish after its database registration, cutoff %s", cutoff)
		}
	}
}

func TestProviderWaitDoesNotUseTransportBeforeItsPersistedPreparation(t *testing.T) {
	at := providerTimingSeconds()
	for _, prep := range []ProviderTimingFact{
		{Direction: EvidenceRequest, TransportState: "prepared", RecordedAt: at(10), CallID: "submit"},
		{SubmissionState: "submitting", RecordedAt: at(10)},
		{Direction: EvidenceRetrieval, TransportState: "prepared", RecordedAt: at(10), CallID: "retrieve"},
	} {
		direction, callID := EvidenceResponse, "submit"
		if prep.Direction == EvidenceRetrieval {
			direction, callID = EvidenceRetrieval, "retrieve"
		}
		facts := []ProviderTimingFact{prep,
			{Direction: direction, RecordedAt: at(12), CallID: callID, Timing: ProviderTransportTiming{From: at(7), Before: at(9)}},
		}
		if _, complete := ReconstructProviderWait(facts, at(11)); complete {
			t.Fatalf("transport cannot precede persisted preparation %+v", prep)
		}
	}
}
