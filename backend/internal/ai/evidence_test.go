package ai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"saasforge.local/backend/internal/kernel"
)

type evidenceMemory struct {
	attemptMemory
	evidence []Evidence
}

func (store *evidenceMemory) FindEvidence(_ context.Context, workspaceID, attemptID, eventID string) (Evidence, bool, error) {
	for _, item := range store.evidence {
		if item.WorkspaceID == workspaceID && item.AttemptID == attemptID && item.EventID == eventID {
			return item, true, nil
		}
	}
	return Evidence{}, false, nil
}

func (store *evidenceMemory) NextEvidenceSequence(context.Context, string, string) (int64, error) {
	return int64(len(store.evidence) + 1), nil
}

func (store *evidenceMemory) InsertEvidence(_ context.Context, item Evidence) error {
	store.evidence = append(store.evidence, item)
	return nil
}

func TestEvidenceAppendsDirectionsAndRejectsRewrittenOrForeignEvents(t *testing.T) {
	ctx := context.Background()
	store := &evidenceMemory{attemptMemory: attemptMemory{attempts: map[string]Attempt{}}}
	at := time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)
	attempt, err := PrepareAttemptTx(ctx, store, validAttemptInput(), at)
	if err != nil {
		t.Fatal(err)
	}
	in := EvidenceInput{WorkspaceID: attempt.WorkspaceID, AttemptID: attempt.ID, EventID: kernel.NewID(), Direction: EvidenceRequest, ObservedAt: at,
		Metadata: EvidenceMetadata{Model: attempt.Selection.Model, Duration: 2, Resolution: "720P", Watermark: true, PromptPresent: true, MediaCount: 1}}
	first, err := RecordEvidenceTx(ctx, store, in)
	if err != nil || first.Sequence != 1 || first.PayloadState != "no_body" || first.PolicyVersion != "telemetry-policy-m1-v1" {
		t.Fatal("safe request evidence missing", first, err)
	}
	again, err := RecordEvidenceTx(ctx, store, in)
	if err != nil || again != first || len(store.evidence) != 1 {
		t.Fatal("replay changed evidence", err)
	}
	bad := in
	bad.Metadata.Duration++
	if _, err := RecordEvidenceTx(ctx, store, bad); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("event was rewritten", err)
	}
	bad = in
	bad.WorkspaceID = kernel.NewID()
	if _, err := RecordEvidenceTx(ctx, store, bad); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatal("foreign attempt was found", err)
	}
	for _, direction := range []EvidenceDirection{EvidenceResponse, EvidencePoll, EvidenceCallback, EvidenceRetrieval, EvidenceResult} {
		in.EventID, in.Direction = kernel.NewID(), direction
		in.Metadata = EvidenceMetadata{HTTPStatus: 200, ExternalID: "synthetic-task-1", ProviderState: "SUCCEEDED"}
		if _, err := RecordEvidenceTx(ctx, store, in); err != nil {
			t.Fatal("append failed", direction, err)
		}
	}
	if len(store.evidence) != 6 || store.evidence[5].Sequence != 6 || store.evidence[0] != first {
		t.Fatal("later directions replaced request")
	}
}

func TestEvidenceRejectsUnsafeMetadataAndUnpreparedLocalJobs(t *testing.T) {
	ctx := context.Background()
	store := &evidenceMemory{attemptMemory: attemptMemory{attempts: map[string]Attempt{}}}
	attempt, err := PrepareAttemptTx(ctx, store, validAttemptInput(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	valid := EvidenceInput{WorkspaceID: attempt.WorkspaceID, AttemptID: attempt.ID, EventID: kernel.NewID(), Direction: EvidenceRequest, ObservedAt: attempt.PreparedAt,
		Metadata: EvidenceMetadata{Model: attempt.Selection.Model, Duration: 2, Resolution: "720P"}}
	for _, change := range []func(*EvidenceInput){
		func(in *EvidenceInput) { in.Direction = "local_composition" },
		func(in *EvidenceInput) { in.Metadata.Model = "different-model" },
		func(in *EvidenceInput) { in.Metadata.Model = "" },
		func(in *EvidenceInput) { in.Metadata.Resolution = "https://example.test/?token=synthetic" },
		func(in *EvidenceInput) { in.Metadata.ExternalID = "Bearer synthetic-private" },
		func(in *EvidenceInput) { in.Metadata.ProviderState = "synthetic-private-message" },
		func(in *EvidenceInput) { in.Metadata.HTTPStatus = 900 },
		func(in *EvidenceInput) { in.ObservedAt = attempt.PreparedAt.Add(-time.Second) },
	} {
		in := valid
		change(&in)
		if _, err := RecordEvidenceTx(ctx, store, in); err == nil {
			t.Fatal("unsafe evidence accepted")
		}
	}
	valid.AttemptID = kernel.NewID()
	if _, err := RecordEvidenceTx(ctx, store, valid); !errors.Is(err, kernel.ErrNotFound) || len(store.evidence) != 0 {
		t.Fatal("local job was represented as AI call", err)
	}
}

func TestBailianSnapshotUsesFinalParametersAndOmitsBodiesAndUnknownFields(t *testing.T) {
	raw := []byte(`{"model":"synthetic-video-model","input":{"prompt":"SYNTHETIC_PRIVATE_PROMPT","media":[{"url":"https://example.test/?signature=SYNTHETIC_SIGNATURE"}]},"parameters":{"duration":3,"resolution":"720P","watermark":true,"api_key":"SYNTHETIC_PRIVATE_KEY"},"Authorization":"Bearer SYNTHETIC_CREDENTIAL"}`)
	metadata, err := BailianRequestMetadata(raw)
	if err != nil || metadata.Duration != 3 || !metadata.Watermark || metadata.MediaCount != 1 || !metadata.PromptPresent {
		t.Fatal("final adapted parameters missing", metadata, err)
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "SYNTHETIC_") || strings.Contains(string(encoded), "https://") {
		t.Fatal("private input entered safe evidence")
	}
	if _, err := BailianRequestMetadata([]byte(`{"model":"synthetic","parameters":{"duration":"SYNTHETIC_PRIVATE"}}`)); err == nil || strings.Contains(err.Error(), "SYNTHETIC_PRIVATE") {
		t.Fatal("malformed request did not fail safely")
	}
}
