package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

func TestAdminAICallShowsIndependentMetadataCaptureAndBodyStates(t *testing.T) {
	f := recordedAdminAICall(t)
	ctx := context.Background()
	input := ai.EvidenceInput{
		WorkspaceID: f.workspaceID, AttemptID: f.attemptID, EventID: kernel.NewID(),
		Direction: ai.EvidenceResult, ObservedAt: time.Now(),
	}
	capture := func(maxBytes, retainBytes int, failFirstWrite bool) error {
		collector, err := ai.NewEvidenceCollector(ai.CaptureConfig{
			Key: bytes.Repeat([]byte{7}, 32), KeyID: "test-capture",
			MaxBytes: maxBytes, RetainBytes: retainBytes, SegmentBytes: 32, FailureTimeout: time.Second,
			Persist: func(ctx context.Context, in ai.EvidenceInput, record ai.CaptureRecord) error {
				if failFirstWrite {
					failFirstWrite = false
					return errors.New("synthetic capture storage failure")
				}
				return f.h.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
					return ai.RecordCaptureTx(ctx, aistore.New(tx), in, record)
				})
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return collector.Capture(ctx, input)
	}
	if err := capture(8, 8, false); !errors.Is(err, ai.ErrEvidenceUnavailable) {
		t.Fatalf("oversize capture returned %v", err)
	}
	if err := capture(1024, 8, false); !errors.Is(err, ai.ErrEvidenceUnavailable) {
		t.Fatalf("truncated capture returned %v", err)
	}
	if err := capture(1024, 1024, true); !errors.Is(err, ai.ErrEvidenceUnavailable) {
		t.Fatalf("capture storage failure returned %v", err)
	}
	if err := capture(1024, 1024, false); err != nil {
		t.Fatal(err)
	}
	reader := f.h.admin("call-capture-status@example.test", "ai_call.read")
	path := "/api/v1/admin/ai-calls/" + f.attemptID
	response := f.h.call(identity.Admin, "GET", path, reader.token, nil)
	var detail struct {
		Evidence struct {
			Items []struct {
				Direction, PayloadState string
				MetadataCaptureStates   []string
			}
		}
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &detail) != nil {
		t.Fatalf("read call detail: %d %s", response.Code, response.Body.String())
	}
	items := detail.Evidence.Items
	if len(items) != 5 || items[0].MetadataCaptureStates == nil || len(items[0].MetadataCaptureStates) != 0 ||
		items[4].Direction != "result" || items[4].PayloadState != "no_body" ||
		!slices.Equal(items[4].MetadataCaptureStates, []string{"capture_failed", "complete", "too_large", "truncated"}) {
		t.Fatalf("metadata capture and body states were conflated: %+v", items)
	}
}
