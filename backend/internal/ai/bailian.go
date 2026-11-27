package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"saasforge.local/backend/internal/kernel"
)

var ErrUnavailable = errors.New("provider unavailable")
var ErrInvalidConfig = errors.New("invalid provider configuration")
var ErrEvidenceUnavailable = errors.New("safe provider evidence unavailable")
var ErrSubmissionRejected = errors.New("provider rejected submission")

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
type BailianConfig struct {
	References     *ReferencePolicy
	Constraints    *RequestConstraints
	BaseURL        string
	APIKey         string
	Model          string
	HTTPClient     *http.Client
	Capture        EvidenceCapture
	CaptureTimeout time.Duration
}
type BailianAdapter struct {
	references     *ReferencePolicy
	constraints    *RequestConstraints
	baseURL        string
	apiKey         string
	model          string
	client         *http.Client
	capture        EvidenceCapture
	captureTimeout time.Duration
}

func NewBailianAdapter(cfg BailianConfig) (*BailianAdapter, error) {
	if cfg.APIKey == "" || cfg.Model == "" || cfg.HTTPClient == nil || (cfg.Capture != nil && cfg.CaptureTimeout <= 0) {
		return nil, ErrInvalidConfig
	}
	u, err := url.Parse(strings.TrimRight(cfg.BaseURL, "/"))
	if err != nil || u.Scheme != "https" || !strings.Contains(u.Hostname(), "cn-beijing") {
		return nil, ErrInvalidConfig
	}
	var policy *RequestConstraints
	if cfg.Constraints != nil {
		if !validRequestPolicy(*cfg.Constraints, cfg.Model) {
			return nil, requestConstraintError()
		}
		copy := *cfg.Constraints
		policy = &copy
	}
	if cfg.References != nil {
		if policy == nil || cfg.References.Rule != ReferenceBindingV1 || !validReferenceBindings(cfg.References.Bindings) || cfg.References.ScopeDigest == "" || !validMetadataHex(cfg.References.ScopeDigest, 64) || ReferencePolicyDigest(*cfg.References) != policy.ReferenceDigest {
			return nil, requestConstraintError()
		}
	} else if policy != nil && policy.ReferenceDigest != "" {
		return nil, requestConstraintError()
	}
	return &BailianAdapter{references: cloneReferencePolicy(cfg.References), constraints: policy, baseURL: strings.TrimRight(cfg.BaseURL, "/"), apiKey: cfg.APIKey, model: cfg.Model, client: cfg.HTTPClient, capture: cfg.Capture, captureTimeout: cfg.CaptureTimeout}, nil
}

func (a *BailianAdapter) captureSafe(ctx context.Context, direction EvidenceDirection, metadata EvidenceMetadata, observed bool) error {
	if a.capture == nil || a.captureTimeout <= 0 {
		return ErrEvidenceUnavailable
	}
	if observed {
		ctx = context.WithoutCancel(ctx)
	}
	ctx, cancel := context.WithTimeout(ctx, a.captureTimeout)
	defer cancel()
	if ctx.Err() != nil || a.capture(ctx, direction, metadata) != nil || ctx.Err() != nil {
		return ErrEvidenceUnavailable
	}
	return nil
}

func (a *BailianAdapter) Validate(context.Context) error {
	if !strings.Contains(a.baseURL, "cn-beijing") || !strings.HasPrefix(a.model, "wan2.7") {
		return ErrInvalidConfig
	}
	return nil
}

func (a *BailianAdapter) Submit(ctx context.Context, input SubmitRequest) (Submission, error) {
	if a == nil {
		return Submission{}, ErrInvalidConfig
	}
	mode := input.InputMode
	if mode == "" {
		mode = "first_frame_video"
	}
	refs := input.References
	if len(refs) > 0 && input.MediaURL != "" {
		return Submission{}, requestConstraintError()
	}
	if len(refs) == 0 && input.MediaURL != "" {
		refs = []MediaInput{{Kind: "image", Role: "first_frame", URL: input.MediaURL}}
	}
	if e := ValidateRequestShape(RequestShape{Mode: mode, Prompt: input.Prompt, Duration: input.Duration, Resolution: input.Resolution, References: refs, UnresolvedReferences: input.UnresolvedReferences, Binding: a.references}, a.model, a.constraints); e != nil {
		return Submission{}, e
	}
	mediaURL := refs[0].URL
	body := map[string]any{
		"model":      a.model,
		"input":      map[string]any{"prompt": input.Prompt, "media": []map[string]string{{"type": "first_frame", "url": mediaURL}}},
		"parameters": map[string]any{"duration": input.Duration, "resolution": input.Resolution, "watermark": true},
	}
	b, err := json.Marshal(body)
	if err != nil {
		return Submission{}, err
	}
	metadata, err := BailianRequestMetadata(b)
	if err != nil {
		return Submission{}, err
	}
	callID := kernel.NewID()
	metadata.TransportCallID = callID
	if a.captureSafe(ctx, EvidenceRequest, metadata, false) != nil {
		return Submission{}, ErrEvidenceUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.baseURL+"/services/aigc/video-generation/video-synthesis", bytes.NewReader(b))
	if err != nil {
		return Submission{}, err
	}
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	req.Header.Set("X-DashScope-Async", "enable")
	req.Header.Set("Content-Type", "application/json")
	client := *a.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	var wrote atomic.Bool
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), &httptrace.ClientTrace{
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				wrote.Store(true)
			}
		},
	}))
	started := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		state := "unproven"
		if wrote.Load() {
			state = "pending"
		}
		metadata := timedProviderMetadata(safeResponseMetadata(0, "", "", "UNKNOWN"), callID, started, state)
		if a.captureSafe(ctx, EvidenceResponse, metadata, true) != nil {
			return Submission{}, errors.Join(ErrSubmissionUnknown, ErrUnavailable, ErrEvidenceUnavailable)
		}
		return Submission{}, errors.Join(ErrSubmissionUnknown, ErrUnavailable)
	}
	defer resp.Body.Close()
	var payload struct {
		Output struct {
			TaskID     string `json:"task_id"`
			TaskStatus string `json:"task_status"`
		} `json:"output"`
		RequestID string `json:"request_id"`
		Code      string `json:"code"`
		Message   string `json:"message"`
	}
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 128*1024))
	decoder.UseNumber()
	decodeErr := decoder.Decode(&payload)
	timing := transportTiming(started, "pending")
	result := Submission{ExternalID: payload.Output.TaskID, RequestID: payload.RequestID}
	successHTTP := resp.StatusCode >= 200 && resp.StatusCode < 300
	knownTask := externalToken.MatchString(result.ExternalID)
	rejected := false
	switch resp.StatusCode {
	case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusTooManyRequests:
		rejected = true
	}
	// An error status with a task ID is contradictory acceptance, not proof of
	// rejection. Keep that identity so recovery can query it without a new POST.
	unknown := decodeErr != nil || (successHTTP && !knownTask) || (!successHTTP && (!rejected || payload.Output.TaskID != ""))
	if !externalToken.MatchString(result.ExternalID) {
		result.ExternalID = ""
	}
	if !externalToken.MatchString(result.RequestID) {
		result.RequestID = ""
	}
	responseMetadata := safeResponseMetadata(resp.StatusCode, payload.Output.TaskID, payload.RequestID, payload.Output.TaskStatus)
	if !unknown && (rejected || isTerminalProviderState(payload.Output.TaskStatus)) {
		timing.AsyncState = "terminal"
	}
	responseMetadata.TransportTiming = timing
	responseMetadata.TransportCallID = callID
	if a.captureSafe(ctx, EvidenceResponse, responseMetadata, true) != nil {
		if unknown {
			return result, errors.Join(ErrSubmissionUnknown, ErrUnavailable, ErrEvidenceUnavailable)
		}
		return result, ErrEvidenceUnavailable
	}
	if unknown {
		return result, errors.Join(ErrSubmissionUnknown, ErrUnavailable)
	}
	if rejected {
		return result, errors.Join(ErrUnavailable, ErrSubmissionRejected)
	}
	return result, nil
}

func (a *BailianAdapter) Query(ctx context.Context, externalID string) (ProviderStatus, error) {
	if !externalToken.MatchString(externalID) {
		return ProviderStatus{}, ErrInvalidConfig
	}
	prepared := safeResponseMetadata(0, externalID, "", "UNKNOWN")
	prepared.TransportState = "prepared"
	prepared.TransportCallID = kernel.NewID()
	if a.captureSafe(ctx, EvidencePoll, prepared, false) != nil {
		return ProviderStatus{}, ErrEvidenceUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.baseURL+"/tasks/"+url.PathEscape(externalID), nil)
	if err != nil {
		return ProviderStatus{}, err
	}
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	client := *a.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	started := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		metadata := timedProviderMetadata(safeResponseMetadata(0, externalID, "", "UNKNOWN"), prepared.TransportCallID, started, "")
		if a.captureSafe(ctx, EvidencePoll, metadata, true) != nil {
			return ProviderStatus{}, ErrEvidenceUnavailable
		}
		return ProviderStatus{}, ErrUnavailable
	}
	defer resp.Body.Close()
	var payload struct {
		Output struct {
			TaskID     string `json:"task_id"`
			TaskStatus string `json:"task_status"`
			VideoURL   string `json:"video_url"`
		} `json:"output"`
		Usage map[string]any `json:"usage"`
	}
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 128*1024))
	decoder.UseNumber()
	decodeErr := decoder.Decode(&payload)
	result := ProviderStatus{ExternalID: payload.Output.TaskID, Status: payload.Output.TaskStatus, OutputURL: payload.Output.VideoURL, Usage: payload.Usage}
	state := ""
	if decodeErr == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 && result.ExternalID == externalID && isTerminalProviderState(result.Status) {
		state = "terminal"
	}
	metadata := timedProviderMetadata(safeResponseMetadata(resp.StatusCode, payload.Output.TaskID, "", payload.Output.TaskStatus), prepared.TransportCallID, started, state)
	if a.captureSafe(ctx, EvidencePoll, metadata, true) != nil {
		return result, ErrEvidenceUnavailable
	}
	if decodeErr != nil {
		return result, ErrUnavailable
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ProviderStatus{}, ErrUnavailable
	}
	if result.ExternalID != externalID {
		return ProviderStatus{}, ErrInvalidProviderOutput
	}
	return result, nil
}

func safeResponseMetadata(status int, externalID, requestID, providerState string) EvidenceMetadata {
	metadata := EvidenceMetadata{HTTPStatus: status, ProviderState: "UNKNOWN", TransportState: "response_received"}
	if status == 0 {
		metadata.TransportState = "transport_failed"
	}
	if externalToken.MatchString(externalID) {
		metadata.ExternalID = externalID
	}
	if externalToken.MatchString(requestID) {
		metadata.RequestID = requestID
	}
	if validEvidenceMetadata(EvidenceMetadata{ProviderState: providerState}) {
		metadata.ProviderState = providerState
	}
	return metadata
}

// FetchArtifacts retrieves the provider's temporary output while the caller still
// has a valid authenticated request. It deliberately returns bytes to the caller;
// durable storage and database transactions belong to the workflow layer.
func (a *BailianAdapter) FetchArtifacts(ctx context.Context, status ProviderStatus) ([]Artifact, error) {
	if status.OutputURL == "" || status.Status != "SUCCEEDED" || !externalToken.MatchString(status.ExternalID) {
		return nil, ErrInvalidConfig
	}
	u, err := url.Parse(status.OutputURL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" || !bailianImageDeliveryHost.MatchString(u.Hostname()) {
		return nil, ErrInvalidConfig
	}
	prepared := safeResponseMetadata(0, status.ExternalID, "", status.Status)
	prepared.TransportState = "prepared"
	prepared.TransportCallID = kernel.NewID()
	if a.captureSafe(ctx, EvidenceRetrieval, prepared, false) != nil {
		return nil, ErrEvidenceUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, status.OutputURL, nil)
	if err != nil {
		return nil, err
	}
	client := *a.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	started := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		metadata := timedProviderMetadata(safeResponseMetadata(0, status.ExternalID, "", status.Status), prepared.TransportCallID, started, "")
		if a.captureSafe(ctx, EvidenceRetrieval, metadata, true) != nil {
			return nil, ErrEvidenceUnavailable
		}
		return nil, ErrUnavailable
	}
	defer resp.Body.Close()
	metadata := timedProviderMetadata(safeResponseMetadata(resp.StatusCode, status.ExternalID, "", status.Status), prepared.TransportCallID, started, "")
	if a.captureSafe(ctx, EvidenceRetrieval, metadata, true) != nil {
		return nil, ErrEvidenceUnavailable
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, ErrUnavailable
	}
	const maxArtifactBytes = 32 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxArtifactBytes+1))
	if err != nil || len(data) > maxArtifactBytes {
		return nil, ErrUnavailable
	}
	contentType := resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "video/mp4"
	}
	return []Artifact{{Kind: "video", ContentType: contentType, Bytes: data}}, nil
}

// NormalizeUsage preserves decimal values as strings so billing layers never use
// binary floating point for provider measurements. Unknown usage keys are retained.
func (a *BailianAdapter) NormalizeUsage(status ProviderStatus) (NormalizedUsage, error) {
	units := map[string]string{}
	for key, value := range status.Usage {
		if strings.TrimSpace(key) == "" {
			return NormalizedUsage{}, ErrInvalidConfig
		}
		switch value := value.(type) {
		case json.Number:
			units[key] = value.String()
		case float64:
			units[key] = strconv.FormatFloat(value, 'f', -1, 64)
		case float32:
			units[key] = strconv.FormatFloat(float64(value), 'f', -1, 32)
		case int:
			units[key] = strconv.Itoa(value)
		case int64:
			units[key] = strconv.FormatInt(value, 10)
		case string:
			if strings.TrimSpace(value) == "" {
				return NormalizedUsage{}, ErrInvalidConfig
			}
			units[key] = value
		default:
			return NormalizedUsage{}, ErrInvalidConfig
		}
	}
	return NormalizedUsage{Units: units}, nil
}

func (a *BailianAdapter) Capabilities() AdapterCapabilities {
	return AdapterCapabilities{Query: true, FetchArtifacts: true, NormalizeUsage: true}
}
