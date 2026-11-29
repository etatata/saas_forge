package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"saasforge.local/backend/internal/kernel"
)

type EvidenceDirection string

const (
	EvidenceRequest   EvidenceDirection = "request"
	EvidenceResponse  EvidenceDirection = "response"
	EvidencePoll      EvidenceDirection = "poll"
	EvidenceCallback  EvidenceDirection = "callback"
	EvidenceRetrieval EvidenceDirection = "retrieval"
	EvidenceResult    EvidenceDirection = "result"
)

type EvidenceMetadata struct {
	ImageWidth      int                     `json:"imageWidth,omitempty"`
	ImageHeight     int                     `json:"imageHeight,omitempty"`
	MaxOutputTokens int                     `json:"maxOutputTokens,omitempty"`
	OutputFormat    string                  `json:"outputFormat,omitempty"`
	Model           string                  `json:"model,omitempty"`
	Duration        int                     `json:"duration,omitempty"`
	Resolution      string                  `json:"resolution,omitempty"`
	Watermark       bool                    `json:"watermark"`
	PromptPresent   bool                    `json:"promptPresent"`
	MediaCount      int                     `json:"mediaCount"`
	HTTPStatus      int                     `json:"httpStatus,omitempty"`
	ExternalID      string                  `json:"externalId,omitempty"`
	RequestID       string                  `json:"requestId,omitempty"`
	ProviderState   string                  `json:"providerState,omitempty"`
	TransportState  string                  `json:"transportState,omitempty"`
	TransportCallID string                  `json:"-"`
	TransportTiming ProviderTransportTiming `json:"-"`
}

type EvidenceInput struct {
	WorkspaceID, AttemptID, EventID string
	Direction                       EvidenceDirection
	ObservedAt                      time.Time
	Metadata                        EvidenceMetadata
}

type Evidence struct {
	EvidenceInput
	ID, SchemaVersion, PolicyVersion, PayloadState, Digest string
	Sequence                                               int64
	MetadataBytes                                          int
}

type EvidenceStore interface {
	LockAttempt(context.Context, string, string) (Attempt, bool, error)
	FindEvidence(context.Context, string, string, string) (Evidence, bool, error)
	NextEvidenceSequence(context.Context, string, string) (int64, error)
	InsertEvidence(context.Context, Evidence) error
}

type EvidenceQueries interface {
	AttemptExists(context.Context, string, string) (bool, error)
	AttemptEvidence(context.Context, string, string, int64, int) ([]Evidence, error)
}

type SubmittedAttemptSummary struct {
	ID, WorkspaceID, RunID, JobID string
	Provider, Model, Capability   string
	BillingUnitID                 string
	Number                        int64
	Status                        string
	SubmittedAt                   *time.Time
}

type SubmittedAttemptListItem struct {
	SubmittedAttemptSummary
	AccountRef, RouteVersionID, ExternalID string
	PreparedAt                             time.Time
	FirstResponseAt, FinishedAt            *time.Time
	Usage                                  *NativeUsage
	ErrorHTTPStatus                        int
	ErrorProviderState                     string
}

type AttemptTimeWindow struct {
	From, Before time.Time
}

type AttemptListPosition struct {
	PreparedAt time.Time
	ID         string
}

type SubmittedAttemptFilter struct {
	WorkspaceID, JobID string
	Windows            []AttemptTimeWindow
}

func validEvidenceDirection(direction EvidenceDirection) bool {
	switch direction {
	case EvidenceRequest, EvidenceResponse, EvidencePoll, EvidenceCallback, EvidenceRetrieval, EvidenceResult:
		return true
	}
	return false
}

func validEvidenceMetadata(metadata EvidenceMetadata) bool {
	if !metadata.TransportTiming.valid() || (metadata.TransportCallID != "" && !attemptUUID.MatchString(metadata.TransportCallID)) {
		return false
	}
	if metadata.ImageWidth < 0 || metadata.ImageWidth > 4096 || metadata.ImageHeight < 0 || metadata.ImageHeight > 4096 || (metadata.ImageWidth == 0) != (metadata.ImageHeight == 0) || metadata.MaxOutputTokens < 0 || metadata.MaxOutputTokens > 16384 || (metadata.OutputFormat != "" && metadata.OutputFormat != "json_object") {
		return false
	}

	if metadata.Model != "" && !attemptModel.MatchString(metadata.Model) {
		return false
	}
	if metadata.Duration < 0 || metadata.Duration > 86400 || metadata.MediaCount < 0 || metadata.MediaCount > 1024 ||
		(metadata.HTTPStatus != 0 && (metadata.HTTPStatus < 100 || metadata.HTTPStatus > 599)) {
		return false
	}
	switch metadata.Resolution {
	case "", "480P", "720P", "1080P", "4K":
	default:
		return false
	}
	switch metadata.ProviderState {
	case "", "PENDING", "RUNNING", "SUCCEEDED", "FAILED", "CANCELED", "UNKNOWN":
	default:
		return false
	}
	switch metadata.TransportState {
	case "", "prepared", "response_received", "transport_failed":
	default:
		return false
	}
	return (metadata.ExternalID == "" || externalToken.MatchString(metadata.ExternalID)) &&
		(metadata.RequestID == "" || externalToken.MatchString(metadata.RequestID))
}

func RecordEvidenceTx(ctx context.Context, store EvidenceStore, input EvidenceInput) (Evidence, error) {
	if store == nil || !attemptUUID.MatchString(input.WorkspaceID) || !attemptUUID.MatchString(input.AttemptID) ||
		!attemptUUID.MatchString(input.EventID) || input.ObservedAt.IsZero() || !validEvidenceDirection(input.Direction) || !validEvidenceMetadata(input.Metadata) ||
		!input.Metadata.TransportTiming.matches(input.Direction, input.Metadata.TransportState, input.Metadata.TransportCallID) {
		return Evidence{}, kernel.ErrInvalid
	}
	attempt, found, err := store.LockAttempt(ctx, input.WorkspaceID, input.AttemptID)
	if err != nil {
		return Evidence{}, err
	}
	if !found {
		return Evidence{}, kernel.ErrNotFound
	}
	input.ObservedAt = input.ObservedAt.UTC().Truncate(time.Microsecond)
	input.Metadata.TransportTiming = input.Metadata.TransportTiming.canonical()
	if input.ObservedAt.Before(attempt.PreparedAt) || (input.Direction == EvidenceRequest && input.Metadata.Model == "") ||
		(input.Metadata.Model != "" && input.Metadata.Model != attempt.Selection.Model) {
		return Evidence{}, kernel.ErrInvalid
	}
	previous, found, err := store.FindEvidence(ctx, input.WorkspaceID, input.AttemptID, input.EventID)
	if err != nil {
		return Evidence{}, err
	}
	if found {
		if previous.EvidenceInput != input {
			return Evidence{}, kernel.ErrConflict
		}
		return previous, nil
	}
	sequence, err := store.NextEvidenceSequence(ctx, input.WorkspaceID, input.AttemptID)
	if err != nil {
		return Evidence{}, err
	}
	encoded, err := json.Marshal(input.Metadata)
	if err != nil {
		return Evidence{}, kernel.ErrInvalid
	}
	digest := sha256.Sum256(encoded)
	out := Evidence{EvidenceInput: input, ID: kernel.NewID(), Sequence: sequence, SchemaVersion: "ai-safe-metadata-v1", PolicyVersion: "telemetry-policy-m1-v1",
		PayloadState: "no_body", MetadataBytes: len(encoded), Digest: hex.EncodeToString(digest[:])}
	if err := store.InsertEvidence(ctx, out); err != nil {
		return Evidence{}, err
	}
	return out, nil
}

func ProviderRequestMetadata(body []byte) (EvidenceMetadata, error) {
	var request struct {
		Model string `json:"model"`
		Input struct {
			Prompt string            `json:"prompt"`
			Media  []json.RawMessage `json:"media"`
		} `json:"input"`
		Parameters struct {
			Duration   int    `json:"duration"`
			Resolution string `json:"resolution"`
			Watermark  bool   `json:"watermark"`
		} `json:"parameters"`
	}
	if json.Unmarshal(body, &request) != nil {
		return EvidenceMetadata{}, kernel.ErrInvalid
	}
	metadata := EvidenceMetadata{Model: request.Model, Duration: request.Parameters.Duration, Resolution: request.Parameters.Resolution,
		Watermark: request.Parameters.Watermark, PromptPresent: request.Input.Prompt != "", MediaCount: len(request.Input.Media), TransportState: "prepared"}
	if !validEvidenceMetadata(metadata) || metadata.Model == "" || metadata.Duration == 0 || metadata.Resolution == "" {
		return EvidenceMetadata{}, kernel.ErrInvalid
	}
	return metadata, nil
}
