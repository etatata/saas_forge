package ai

import (
	"context"
	"errors"
)

var (
	ErrUnavailable           = errors.New("provider unavailable")
	ErrInvalidConfig         = errors.New("invalid provider configuration")
	ErrEvidenceUnavailable   = errors.New("safe provider evidence unavailable")
	ErrSubmissionRejected    = errors.New("provider rejected submission")
	ErrSubmissionUnknown     = errors.New("provider submission outcome unknown")
	ErrInvalidProviderOutput = errors.New("provider output does not satisfy requested format")
)

type EvidenceCapture func(context.Context, EvidenceDirection, EvidenceMetadata) error

type ProviderAdapter interface {
	Validate(context.Context) error
	Submit(context.Context, SubmitRequest) (Submission, error)
	Query(context.Context, string) (ProviderStatus, error)
	FetchArtifacts(context.Context, ProviderStatus) ([]Artifact, error)
	NormalizeUsage(ProviderStatus) (NormalizedUsage, error)
	Capabilities() AdapterCapabilities
}

type SubmitRequest struct {
	InputMode            string
	References           []MediaInput
	UnresolvedReferences bool
	Prompt               string
	MediaURL             string
	Duration             int
	Resolution           string
}

type Submission struct {
	ExternalID string
	RequestID  string
}

type ProviderStatus struct {
	ExternalID string
	Status     string
	OutputURL  string
	Usage      map[string]any
}

type Artifact struct {
	Kind        string
	ContentType string
	Bytes       []byte
}

type NormalizedUsage struct {
	Units map[string]string
}

type AdapterCapabilities struct {
	Query          bool
	FetchArtifacts bool
	NormalizeUsage bool
	Cancel         bool
	Webhook        bool
	Stream         bool
	Idempotency    bool
}
