package ai

import "time"

// ProviderTransportTiming describes one observed call. A pending asynchronous
// submit is unresolved from the start of transport until verified terminal evidence.
type ProviderTransportTiming struct {
	From       time.Time
	Before     time.Time
	AsyncState string
}

func (w ProviderTransportTiming) IsZero() bool {
	return w.From.IsZero() && w.Before.IsZero() && w.AsyncState == ""
}

func (w ProviderTransportTiming) valid() bool {
	return w.IsZero() || (!w.From.IsZero() && !w.Before.IsZero() && !w.Before.Before(w.From) &&
		(w.AsyncState == "" || w.AsyncState == "pending" || w.AsyncState == "terminal" || w.AsyncState == "unproven"))
}

func (w ProviderTransportTiming) matches(direction EvidenceDirection, transport, callID string) bool {
	if w.IsZero() {
		return callID == "" || direction == EvidenceRequest || ((direction == EvidencePoll || direction == EvidenceRetrieval) && transport == "prepared")
	}
	if callID == "" || (transport != "response_received" && transport != "transport_failed") {
		return false
	}
	if w.AsyncState == "terminal" && transport != "response_received" {
		return false
	}
	if w.AsyncState == "unproven" && transport != "transport_failed" {
		return false
	}
	switch direction {
	case EvidenceResponse:
		return true
	case EvidencePoll:
		return w.AsyncState == "" || w.AsyncState == "terminal"
	case EvidenceRetrieval:
		return w.AsyncState == ""
	default:
		return false
	}
}

func (w ProviderTransportTiming) canonical() ProviderTransportTiming {
	if !w.IsZero() {
		w.From = w.From.UTC().Truncate(time.Microsecond)
		w.Before = w.Before.UTC().Truncate(time.Microsecond)
	}
	return w
}

func transportTiming(from time.Time, state string) ProviderTransportTiming {
	return ProviderTransportTiming{From: from, Before: from.Add(time.Since(from)), AsyncState: state}.canonical()
}

func timedProviderMetadata(metadata EvidenceMetadata, callID string, from time.Time, state string) EvidenceMetadata {
	metadata.TransportCallID = callID
	metadata.TransportTiming = transportTiming(from, state)
	return metadata
}

func isTerminalProviderState(state string) bool {
	switch state {
	case "SUCCEEDED", "FAILED", "CANCELED":
		return true
	default:
		return false
	}
}
