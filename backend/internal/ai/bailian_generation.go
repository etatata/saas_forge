package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"saasforge.local/backend/internal/kernel"
)

var bailianImageDeliveryHost = regexp.MustCompile(`^dashscope-[a-z0-9-]+\.oss-(?:cn-[a-z0-9-]+|accelerate)\.aliyuncs\.com$`)

var ErrSubmissionUnknown = errors.New("provider submission outcome unknown")
var ErrInvalidProviderOutput = errors.New("provider output does not satisfy requested format")

type BailianGenerationConfig struct {
	BailianConfig
	RequestTimeout time.Duration
}
type BailianGenerationAdapter struct {
	transport *BailianAdapter
	timeout   time.Duration
}
type ScriptGenerationRequest struct {
	InputMode            string
	References           []MediaInput
	UnresolvedReferences bool
	Prompt               string
	MaxOutputTokens      int
}
type ScriptGenerationResult struct {
	RequestID string
	Document  json.RawMessage
	Usage     NormalizedUsage
}
type ImageGenerationRequest struct {
	InputMode            string
	References           []MediaInput
	UnresolvedReferences bool
	Prompt               string
	Width, Height        int
}

// OutputURL is transient and must never be persisted or logged. Fetch it through
// the authorized output path, then register validated immutable bytes in filevault.
type ImageGenerationResult struct {
	RequestID, OutputURL string
	Usage                NormalizedUsage
}

func NewBailianGenerationAdapter(cfg BailianGenerationConfig) (*BailianGenerationAdapter, error) {
	a, e := NewBailianAdapter(cfg.BailianConfig)
	if e != nil {
		return nil, e
	}
	u, _ := url.Parse(a.baseURL)
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Port() != "" || !strings.HasSuffix(u.Hostname(), ".cn-beijing.maas.aliyuncs.com") || u.Path != "/api/v1" || !attemptModel.MatchString(cfg.Model) || !strings.HasPrefix(cfg.Model, "qwen-") || cfg.RequestTimeout <= 0 || cfg.RequestTimeout > 5*time.Minute {
		return nil, ErrInvalidConfig
	}
	return &BailianGenerationAdapter{transport: a, timeout: cfg.RequestTimeout}, nil
}

type generationEnvelope struct {
	RequestID string `json:"request_id"`
	Code      string `json:"code"`
	Output    struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	} `json:"output"`
	Usage map[string]any `json:"usage"`
}

func (a *BailianGenerationAdapter) generate(ctx context.Context, path string, body any, metadata EvidenceMetadata) (generationEnvelope, error) {
	var out generationEnvelope
	if a == nil || a.transport == nil {
		return out, ErrInvalidConfig
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	raw, e := json.Marshal(body)
	if e != nil || !validEvidenceMetadata(metadata) {
		return out, ErrInvalidConfig
	}
	metadata.TransportCallID = kernel.NewID()
	if a.transport.captureSafe(ctx, EvidenceRequest, metadata, false) != nil {
		return out, ErrEvidenceUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, a.transport.baseURL+path, bytes.NewReader(raw))
	if e != nil {
		return out, ErrInvalidConfig
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.transport.apiKey)
	// A redirect must never forward model credentials or repeat a generation POST.
	client := *a.transport.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	started := time.Now()
	response, e := client.Do(req)
	if e != nil {
		m := timedProviderMetadata(EvidenceMetadata{Model: metadata.Model, TransportState: "transport_failed", ProviderState: "UNKNOWN"}, metadata.TransportCallID, started, "")
		if a.transport.captureSafe(ctx, EvidenceResponse, m, true) != nil {
			return out, errors.Join(ErrSubmissionUnknown, ErrEvidenceUnavailable)
		}
		return out, ErrSubmissionUnknown
	}
	defer response.Body.Close()
	const maxResponseBytes = 1 << 20
	raw, e = io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	timing := transportTiming(started, "")
	decoded := e == nil && len(raw) <= maxResponseBytes
	if decoded {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		decoded = decoder.Decode(&out) == nil
	}
	m := EvidenceMetadata{Model: metadata.Model, HTTPStatus: response.StatusCode, TransportState: "response_received", TransportCallID: metadata.TransportCallID, TransportTiming: timing}
	if externalToken.MatchString(out.RequestID) {
		m.RequestID = out.RequestID
	} else {
		out.RequestID = ""
	}
	if response.StatusCode >= 200 && response.StatusCode < 300 && decoded && out.Code == "" && out.RequestID != "" {
		m.ProviderState = "SUCCEEDED"
	} else if response.StatusCode >= 500 || !decoded || (response.StatusCode >= 200 && response.StatusCode < 300 && out.Code == "" && out.RequestID == "") {
		m.ProviderState = "UNKNOWN"
	} else {
		m.ProviderState = "FAILED"
	}
	if a.transport.captureSafe(ctx, EvidenceResponse, m, true) != nil {
		captureError := error(ErrEvidenceUnavailable)
		if m.ProviderState == "UNKNOWN" {
			captureError = errors.Join(ErrSubmissionUnknown, ErrEvidenceUnavailable)
		}
		return generationEnvelope{RequestID: out.RequestID}, captureError
	}
	if m.ProviderState == "UNKNOWN" {
		return generationEnvelope{RequestID: out.RequestID}, ErrSubmissionUnknown
	}
	if m.ProviderState != "SUCCEEDED" {
		return generationEnvelope{RequestID: out.RequestID}, ErrUnavailable
	}
	if out.RequestID == "" || len(out.Output.Choices) != 1 || out.Output.Choices[0].FinishReason != "stop" {
		return generationEnvelope{RequestID: out.RequestID}, ErrInvalidProviderOutput
	}
	return out, nil
}
func (a *BailianGenerationAdapter) GenerateScript(ctx context.Context, in ScriptGenerationRequest) (ScriptGenerationResult, error) {
	if a == nil || a.transport == nil || strings.Contains(a.transport.model, "image") || strings.TrimSpace(in.Prompt) == "" || len(in.Prompt) > 65536 || !strings.Contains(strings.ToLower(in.Prompt), "json") || in.MaxOutputTokens < 1 || in.MaxOutputTokens > 16384 {
		return ScriptGenerationResult{}, ErrInvalidConfig
	}
	mode := in.InputMode
	if mode == "" {
		mode = "text_json"
	}
	if e := ValidateRequestShape(RequestShape{Mode: mode, Prompt: in.Prompt, MaxOutputTokens: in.MaxOutputTokens, References: in.References, UnresolvedReferences: in.UnresolvedReferences, Binding: a.transport.references}, a.transport.model, a.transport.constraints); e != nil {
		return ScriptGenerationResult{}, e
	}
	body := map[string]any{"model": a.transport.model, "input": map[string]any{"messages": []any{map[string]any{"role": "user", "content": in.Prompt}}}, "parameters": map[string]any{"enable_thinking": false, "result_format": "message", "response_format": map[string]string{"type": "json_object"}, "max_tokens": in.MaxOutputTokens}}
	metadata := EvidenceMetadata{Model: a.transport.model, PromptPresent: true, MaxOutputTokens: in.MaxOutputTokens, OutputFormat: "json_object", TransportState: "prepared"}
	response, e := a.generate(ctx, "/services/aigc/text-generation/generation", body, metadata)
	out := ScriptGenerationResult{RequestID: response.RequestID}
	if e != nil {
		return out, e
	}
	var document string
	if json.Unmarshal(response.Output.Choices[0].Message.Content, &document) != nil || len(document) > 65536 || !json.Valid([]byte(document)) || !strings.HasPrefix(strings.TrimSpace(document), "{") {
		return out, ErrInvalidProviderOutput
	}
	usage, e := a.transport.NormalizeUsage(ProviderStatus{Usage: response.Usage})
	if e != nil {
		return out, ErrInvalidProviderOutput
	}
	out.Document, out.Usage = json.RawMessage(document), usage
	return out, nil
}
func (a *BailianGenerationAdapter) GenerateImage(ctx context.Context, in ImageGenerationRequest) (ImageGenerationResult, error) {
	if a == nil || a.transport == nil || !strings.HasPrefix(a.transport.model, "qwen-image-") || strings.TrimSpace(in.Prompt) == "" || len(in.Prompt) > 3200 || in.Width < 1 || in.Height < 1 || in.Width > 4096 || in.Height > 4096 {
		return ImageGenerationResult{}, ErrInvalidConfig
	}
	mode := in.InputMode
	if mode == "" {
		mode = "text_image"
	}
	if e := ValidateRequestShape(RequestShape{Mode: mode, Prompt: in.Prompt, Width: in.Width, Height: in.Height, References: in.References, UnresolvedReferences: in.UnresolvedReferences, Binding: a.transport.references}, a.transport.model, a.transport.constraints); e != nil {
		return ImageGenerationResult{}, e
	}
	size := strconv.Itoa(in.Width) + "*" + strconv.Itoa(in.Height)
	body := map[string]any{"model": a.transport.model, "input": map[string]any{"messages": []any{map[string]any{"role": "user", "content": []any{map[string]string{"text": in.Prompt}}}}}, "parameters": map[string]any{"size": size, "n": 1, "prompt_extend": false, "watermark": true}}
	metadata := EvidenceMetadata{Model: a.transport.model, PromptPresent: true, ImageWidth: in.Width, ImageHeight: in.Height, Watermark: true, TransportState: "prepared"}
	response, e := a.generate(ctx, "/services/aigc/multimodal-generation/generation", body, metadata)
	out := ImageGenerationResult{RequestID: response.RequestID}
	if e != nil {
		return out, e
	}
	var content []struct {
		Image string `json:"image"`
	}
	if json.Unmarshal(response.Output.Choices[0].Message.Content, &content) != nil || len(content) != 1 {
		return out, ErrInvalidProviderOutput
	}
	u, e := url.Parse(content[0].Image)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" || !bailianImageDeliveryHost.MatchString(u.Hostname()) {
		return out, ErrInvalidProviderOutput
	}
	usage, e := a.transport.NormalizeUsage(ProviderStatus{Usage: response.Usage})
	if e != nil {
		return out, ErrInvalidProviderOutput
	}
	out.OutputURL, out.Usage = content[0].Image, usage
	return out, nil
}

// FetchGeneratedImage retrieves only an approved provider output host. The
// temporary URL remains in memory; both GET preparation and observation are
// captured through the same durable safety port as the generation request.
func (a *BailianGenerationAdapter) FetchGeneratedImage(ctx context.Context, image ImageGenerationResult) ([]byte, error) {
	if a == nil || a.transport == nil || !externalToken.MatchString(image.RequestID) {
		return nil, ErrInvalidConfig
	}
	u, e := url.Parse(image.OutputURL)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Fragment != "" || !bailianImageDeliveryHost.MatchString(u.Hostname()) {
		return nil, ErrInvalidConfig
	}
	prepared := EvidenceMetadata{Model: a.transport.model, RequestID: image.RequestID, TransportState: "prepared", ProviderState: "SUCCEEDED", TransportCallID: kernel.NewID()}
	if e = a.transport.captureSafe(ctx, EvidenceRetrieval, prepared, false); e != nil {
		return nil, e
	}
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()
	request, e := http.NewRequestWithContext(ctx, http.MethodGet, image.OutputURL, nil)
	if e != nil {
		return nil, ErrInvalidConfig
	}
	client := *a.transport.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	started := time.Now()
	response, e := client.Do(request)
	if e != nil {
		observed := timedProviderMetadata(safeResponseMetadata(0, "", image.RequestID, "SUCCEEDED"), prepared.TransportCallID, started, "")
		observed.Model = a.transport.model
		if capture := a.transport.captureSafe(ctx, EvidenceRetrieval, observed, true); capture != nil {
			return nil, capture
		}
		return nil, ErrUnavailable
	}
	defer response.Body.Close()
	observed := timedProviderMetadata(safeResponseMetadata(response.StatusCode, "", image.RequestID, "SUCCEEDED"), prepared.TransportCallID, started, "")
	observed.Model = a.transport.model
	if e = a.transport.captureSafe(ctx, EvidenceRetrieval, observed, true); e != nil {
		return nil, e
	}
	if response.StatusCode != http.StatusOK {
		return nil, ErrUnavailable
	}
	const maxBytes = 32 << 20
	raw, e := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	if e != nil || len(raw) < 1 || len(raw) > maxBytes {
		return nil, ErrInvalidProviderOutput
	}
	return raw, nil
}
