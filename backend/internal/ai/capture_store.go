package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"saasforge.local/backend/internal/kernel"
)

type CaptureStore interface {
	EvidenceStore
	InsertCapture(context.Context, Evidence, CaptureRecord) error
}

func RecordCaptureTx(ctx context.Context, store CaptureStore, in EvidenceInput, r CaptureRecord) error {
	if store == nil || !validCaptureInput(in) || !attemptUUID.MatchString(r.ID) || !attemptAccount.MatchString(r.KeyID) {
		return kernel.ErrInvalid
	}
	encoded, _ := json.Marshal(in.Metadata)
	digest := sha256.Sum256(encoded)
	if r.OriginalBytes != len(encoded) || r.OriginalBytes > 65536 || r.Digest != hex.EncodeToString(digest[:]) {
		return kernel.ErrInvalid
	}
	switch r.State {
	case "complete":
		if r.Reason != "" || r.StoredBytes != r.OriginalBytes {
			return kernel.ErrInvalid
		}
	case "truncated":
		if r.Reason != "METADATA_TRUNCATED" || r.StoredBytes < 1 || r.StoredBytes >= r.OriginalBytes {
			return kernel.ErrInvalid
		}
	case "too_large":
		if r.Reason != "METADATA_TOO_LARGE" || r.StoredBytes != 0 || len(r.Segments) != 0 {
			return kernel.ErrInvalid
		}
	case "capture_failed":
		if (r.Reason != "PERSISTENCE_FAILED" && r.Reason != "ENCRYPTION_FAILED") || r.StoredBytes != 0 || len(r.Segments) != 0 {
			return kernel.ErrInvalid
		}
	default:
		return kernel.ErrInvalid
	}
	total := 0
	for n, part := range r.Segments {
		if part.Number != n+1 || part.PlainBytes < 1 || part.PlainBytes > 16384 || len(part.Nonce) != 12 || len(part.Ciphertext) != part.PlainBytes+16 {
			return kernel.ErrInvalid
		}
		total += part.PlainBytes
	}
	if total != r.StoredBytes {
		return kernel.ErrInvalid
	}
	evidence, err := RecordEvidenceTx(ctx, store, in)
	if err != nil {
		return err
	}
	return store.InsertCapture(ctx, evidence, r)
}
