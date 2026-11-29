package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"saasforge.local/backend/internal/kernel"
)

func captureInput(t *testing.T) EvidenceInput {
	t.Helper()
	m, err := ProviderRequestMetadata([]byte(`{"model":"synthetic-model","input":{"prompt":"PRIVATE_PROMPT","media":[{"url":"https://example.test/?token=PRIVATE_TOKEN"}]},"parameters":{"duration":3,"resolution":"720P","watermark":true,"api_key":"PRIVATE_KEY"}}`))
	if err != nil {
		t.Fatal(err)
	}
	return EvidenceInput{WorkspaceID: kernel.NewID(), AttemptID: kernel.NewID(), EventID: kernel.NewID(), Direction: EvidenceRequest, ObservedAt: time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC), Metadata: m}
}

func captureConfig(save CapturePersistence) CaptureConfig {
	return CaptureConfig{Key: bytes.Repeat([]byte{7}, 32), KeyID: "synthetic-key-v1", MaxBytes: 65536, RetainBytes: 65536, SegmentBytes: 16384, FailureTimeout: time.Second, Persist: save}
}

// Losing redaction or the association binding must expose a failure here.
func TestCaptureEncryptsOnlyWhitelistedMetadataAndBindsEverySegment(t *testing.T) {
	var records []CaptureRecord
	cfg := captureConfig(func(_ context.Context, in EvidenceInput, record CaptureRecord) error {
		records = append(records, record)
		return nil
	})
	cfg.SegmentBytes = 32
	collector, err := NewEvidenceCollector(cfg)
	if err != nil {
		t.Fatal(err)
	}
	in := captureInput(t)
	for i := 0; i < 2; i++ {
		if err := collector.Capture(context.Background(), in); err != nil {
			t.Fatal(err)
		}
	}
	first := records[0]
	if first.State != "complete" || first.Reason != "" || first.OriginalBytes != first.StoredBytes || len(first.Segments) < 2 {
		t.Fatal("incomplete safe envelope")
	}
	plain, err := collector.Open(in, first)
	if err != nil || strings.Contains(string(plain), "PRIVATE_") || strings.Contains(string(plain), "https://") || !bytes.Contains(plain, []byte(`"duration":3`)) {
		t.Fatal("unsafe or missing metadata", err)
	}
	var decoded EvidenceMetadata
	if json.Unmarshal(plain, &decoded) != nil || decoded != in.Metadata {
		t.Fatal("snapshot lost actual parameters")
	}
	if bytes.Equal(first.Segments[0].Ciphertext, records[1].Segments[0].Ciphertext) {
		t.Fatal("nonce reused")
	}
	for _, change := range []func(*EvidenceInput){
		func(x *EvidenceInput) { x.WorkspaceID = kernel.NewID() }, func(x *EvidenceInput) { x.AttemptID = kernel.NewID() }, func(x *EvidenceInput) { x.EventID = kernel.NewID() }, func(x *EvidenceInput) { x.Direction = EvidencePoll }, func(x *EvidenceInput) { x.Metadata.Duration++ },
	} {
		bad := in
		change(&bad)
		if _, err := collector.Open(bad, first); err == nil {
			t.Fatal("ciphertext accepted under another association")
		}
	}
	for _, change := range []func(*CaptureRecord){
		func(r *CaptureRecord) { r.Segments[0].Ciphertext[0] ^= 1 },
		func(r *CaptureRecord) { r.Segments[0].Nonce[0] ^= 1 },
		func(r *CaptureRecord) { r.Segments = r.Segments[:len(r.Segments)-1] },
	} {
		bad := first
		bad.Segments = append([]CaptureSegment(nil), first.Segments...)
		bad.Segments[0].Nonce = bytes.Clone(first.Segments[0].Nonce)
		bad.Segments[0].Ciphertext = bytes.Clone(first.Segments[0].Ciphertext)
		change(&bad)
		if _, err := collector.Open(in, bad); err == nil {
			t.Fatal("tampered or incomplete object accepted")
		}
	}
	wrongKey := cfg
	wrongKey.Key = bytes.Repeat([]byte{9}, 32)
	other, err := NewEvidenceCollector(wrongKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Open(in, first); err == nil {
		t.Fatal("wrong key accepted")
	}
	first.Segments[0], first.Segments[1] = first.Segments[1], first.Segments[0]
	if _, err := collector.Open(in, first); err == nil {
		t.Fatal("segment reorder accepted")
	}
}

// Incorrect limits must never claim a complete capture or permit a submission.
func TestCaptureDistinguishesTruncatedOversizeAndStorageFailure(t *testing.T) {
	for _, state := range []string{"truncated", "too_large", "capture_failed"} {
		t.Run(state, func(t *testing.T) {
			var records []CaptureRecord
			cfg := captureConfig(func(_ context.Context, _ EvidenceInput, r CaptureRecord) error {
				if state == "capture_failed" && r.State != "capture_failed" {
					return errors.New("PRIVATE_STORAGE_ERROR")
				}
				records = append(records, r)
				return nil
			})
			if state == "truncated" {
				cfg.RetainBytes = 30
				cfg.SegmentBytes = 16
			}
			if state == "too_large" {
				cfg.MaxBytes = 30
				cfg.RetainBytes = 30
				cfg.SegmentBytes = 16
			}
			collector, err := NewEvidenceCollector(cfg)
			if err != nil {
				t.Fatal(err)
			}
			err = collector.Capture(context.Background(), captureInput(t))
			if !errors.Is(err, ErrEvidenceUnavailable) || strings.Contains(err.Error(), "PRIVATE_") {
				t.Fatal("failed capture permitted sending or leaked error", err)
			}
			if len(records) != 1 || records[0].State != state || records[0].Reason == "" || records[0].Digest == "" {
				t.Fatal("failure reason or safe digest lost")
			}
			if state != "truncated" && (len(records[0].Segments) != 0 || records[0].StoredBytes != 0) {
				t.Fatal("failed body persisted")
			}
		})
	}
}

func TestCaptureRejectsMissingKeysUnsafeMetadataAndInvalidBudgets(t *testing.T) {
	for _, change := range []func(*CaptureConfig){
		func(x *CaptureConfig) { x.Key = nil }, func(x *CaptureConfig) { x.KeyID = "https://private.test/?token=SECRET" }, func(x *CaptureConfig) { x.MaxBytes = 65537 }, func(x *CaptureConfig) { x.SegmentBytes = 16385 }, func(x *CaptureConfig) { x.RetainBytes = 0 }, func(x *CaptureConfig) { x.FailureTimeout = 0 }, func(x *CaptureConfig) { x.Persist = nil },
	} {
		cfg := captureConfig(func(context.Context, EvidenceInput, CaptureRecord) error { return nil })
		change(&cfg)
		if _, err := NewEvidenceCollector(cfg); err == nil {
			t.Fatal("invalid capture configuration accepted")
		}
	}
	writes := 0
	collector, err := NewEvidenceCollector(captureConfig(func(context.Context, EvidenceInput, CaptureRecord) error { writes++; return nil }))
	if err != nil {
		t.Fatal(err)
	}
	in := captureInput(t)
	in.Metadata.Resolution = "PRIVATE_TOKEN"
	if err := collector.Capture(context.Background(), in); !errors.Is(err, ErrEvidenceUnavailable) || writes != 0 {
		t.Fatal("unsafe metadata reached persistence", err)
	}
}
