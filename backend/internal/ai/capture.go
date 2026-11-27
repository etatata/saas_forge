package ai

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"saasforge.local/backend/internal/kernel"
)

// CapturePersistence must commit the evidence, capture observation and encrypted
// segments atomically before returning nil. It must never perform provider I/O.
type CapturePersistence func(context.Context, EvidenceInput, CaptureRecord) error

type CaptureConfig struct {
	Key                                 []byte
	KeyID                               string
	MaxBytes, RetainBytes, SegmentBytes int
	FailureTimeout                      time.Duration
	Persist                             CapturePersistence
}

type CaptureSegment struct {
	Number, PlainBytes int
	Nonce, Ciphertext  []byte
}

// Body state remains no_body under M1. These segments contain only canonical
// EvidenceMetadata, never prompts, raw provider JSON, media or transport secrets.
type CaptureRecord struct {
	ID, State, Reason, KeyID, Digest string
	OriginalBytes, StoredBytes       int
	Segments                         []CaptureSegment
}

type EvidenceCollector struct {
	aead                                cipher.AEAD
	keyID                               string
	maxBytes, retainBytes, segmentBytes int
	failureTimeout                      time.Duration
	persist                             CapturePersistence
}

func newCaptureID() string { return kernel.NewID() }

func NewEvidenceCollector(cfg CaptureConfig) (*EvidenceCollector, error) {
	if len(cfg.Key) != 32 || !attemptAccount.MatchString(cfg.KeyID) || cfg.MaxBytes < 1 || cfg.MaxBytes > 65536 ||
		cfg.RetainBytes < 1 || cfg.RetainBytes > cfg.MaxBytes || cfg.SegmentBytes < 1 || cfg.SegmentBytes > 16384 || cfg.FailureTimeout <= 0 || cfg.Persist == nil {
		return nil, ErrInvalidConfig
	}
	block, err := aes.NewCipher(cfg.Key)
	if err != nil {
		return nil, ErrInvalidConfig
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrInvalidConfig
	}
	return &EvidenceCollector{aead: aead, keyID: cfg.KeyID, maxBytes: cfg.MaxBytes, retainBytes: cfg.RetainBytes, segmentBytes: cfg.SegmentBytes, failureTimeout: cfg.FailureTimeout, persist: cfg.Persist}, nil
}

func captureAAD(in EvidenceInput, record CaptureRecord, part, length int) []byte {
	// Fields are validated identifiers, not user text; lengths and complete
	// segment count bind truncation, reordering and cross-record substitutions.
	return []byte(fmt.Sprintf("ai-safe-metadata-v1|telemetry-policy-m1-v1|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%d|%d|%d|%d|%d",
		in.WorkspaceID, in.AttemptID, in.EventID, in.Direction, in.ObservedAt.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano),
		record.ID, record.KeyID, record.State, record.Reason, record.Digest, record.OriginalBytes, record.StoredBytes, len(record.Segments), part, length))
}

func validCaptureInput(in EvidenceInput) bool {
	return attemptUUID.MatchString(in.WorkspaceID) && attemptUUID.MatchString(in.AttemptID) && attemptUUID.MatchString(in.EventID) &&
		!in.ObservedAt.IsZero() && validEvidenceDirection(in.Direction) && validEvidenceMetadata(in.Metadata) &&
		(in.Direction != EvidenceRequest || in.Metadata.Model != "")
}

func (c *EvidenceCollector) Capture(ctx context.Context, in EvidenceInput) error {
	if c == nil || ctx.Err() != nil || !validCaptureInput(in) {
		return ErrEvidenceUnavailable
	}
	encoded, err := json.Marshal(in.Metadata)
	if err != nil {
		return ErrEvidenceUnavailable
	}
	digest := sha256.Sum256(encoded)
	r := CaptureRecord{ID: newCaptureID(), State: "complete", KeyID: c.keyID, Digest: hex.EncodeToString(digest[:]), OriginalBytes: len(encoded), StoredBytes: len(encoded)}
	if len(encoded) > c.maxBytes {
		r.State, r.Reason, r.StoredBytes = "too_large", "METADATA_TOO_LARGE", 0
	} else {
		if len(encoded) > c.retainBytes {
			r.State, r.Reason, r.StoredBytes = "truncated", "METADATA_TRUNCATED", c.retainBytes
		}
		count := (r.StoredBytes + c.segmentBytes - 1) / c.segmentBytes
		r.Segments = make([]CaptureSegment, count)
		for n := range r.Segments {
			start, end := n*c.segmentBytes, (n+1)*c.segmentBytes
			if end > r.StoredBytes {
				end = r.StoredBytes
			}
			part := CaptureSegment{Number: n + 1, PlainBytes: end - start, Nonce: make([]byte, c.aead.NonceSize())}
			if _, err := rand.Read(part.Nonce); err != nil {
				r.State, r.Reason, r.StoredBytes, r.Segments = "capture_failed", "ENCRYPTION_FAILED", 0, nil
				break
			}
			part.Ciphertext = c.aead.Seal(nil, part.Nonce, encoded[start:end], captureAAD(in, r, part.Number, part.PlainBytes))
			r.Segments[n] = part
		}
	}
	if c.persist(ctx, in, r) != nil {
		// A separate bounded transaction records only safe failure facts. Even if
		// its commit also fails, the caller receives a fixed failure and cannot send.
		r.ID, r.State, r.Reason, r.StoredBytes, r.Segments = newCaptureID(), "capture_failed", "PERSISTENCE_FAILED", 0, nil
		fallback, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.failureTimeout)
		defer cancel()
		_ = c.persist(fallback, in, r)
		return ErrEvidenceUnavailable
	}
	if r.State != "complete" || ctx.Err() != nil {
		return ErrEvidenceUnavailable
	}
	return nil
}

// Open is an internal crypto primitive, not a diagnostic authorization endpoint.
// Reading stored segments requires a separately authorized persistence adapter.
func (c *EvidenceCollector) Open(in EvidenceInput, r CaptureRecord) ([]byte, error) {
	if c == nil || !validCaptureInput(in) || r.KeyID != c.keyID || !attemptUUID.MatchString(r.ID) || r.State != "complete" || r.Reason != "" ||
		r.OriginalBytes != r.StoredBytes || r.StoredBytes < 1 || r.StoredBytes > 65536 || len(r.Segments) < 1 || len(r.Segments) > r.StoredBytes {
		return nil, ErrEvidenceUnavailable
	}
	var output []byte
	for n, part := range r.Segments {
		if part.Number != n+1 || part.PlainBytes < 1 || part.PlainBytes > 16384 || len(part.Nonce) != c.aead.NonceSize() || len(part.Ciphertext) != part.PlainBytes+c.aead.Overhead() {
			return nil, ErrEvidenceUnavailable
		}
		plain, err := c.aead.Open(nil, part.Nonce, part.Ciphertext, captureAAD(in, r, part.Number, part.PlainBytes))
		if err != nil || len(output)+len(plain) > r.StoredBytes {
			return nil, ErrEvidenceUnavailable
		}
		output = append(output, plain...)
	}
	expected, _ := json.Marshal(in.Metadata)
	digest := sha256.Sum256(output)
	if len(output) != r.StoredBytes || hex.EncodeToString(digest[:]) != r.Digest || string(output) != string(expected) {
		return nil, ErrEvidenceUnavailable
	}
	return output, nil
}
