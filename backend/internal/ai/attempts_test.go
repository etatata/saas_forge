package ai

import (
	"context"
	"errors"
	"testing"
	"time"

	"saasforge.local/backend/internal/kernel"
)

type attemptMemory struct {
	attempts map[string]Attempt
	external map[string]ExternalIdentity
	writes   int
}

func (m *attemptMemory) LockAttemptSlot(context.Context, string, string, int64) error { return nil }
func (m *attemptMemory) FindAttempt(_ context.Context, wid, job string, n int64) (Attempt, bool, error) {
	for _, a := range m.attempts {
		if a.WorkspaceID == wid && a.JobID == job && a.Number == n {
			return a, true, nil
		}
	}
	return Attempt{}, false, nil
}
func (m *attemptMemory) InsertAttempt(_ context.Context, a Attempt) error {
	m.attempts[a.ID] = a
	m.writes++
	return nil
}
func (m *attemptMemory) LockAttempt(_ context.Context, wid, id string) (Attempt, bool, error) {
	a, ok := m.attempts[id]
	return a, ok && a.WorkspaceID == wid, nil
}
func (m *attemptMemory) FindExternal(_ context.Context, wid, id string) (ExternalIdentity, bool, error) {
	x, ok := m.external[id]
	return x, ok && x.WorkspaceID == wid, nil
}
func (m *attemptMemory) InsertExternal(_ context.Context, x ExternalIdentity) error {
	m.external[x.AttemptID] = x
	m.writes++
	return nil
}
func validAttemptInput() AttemptInput {
	return AttemptInput{WorkspaceID: kernel.NewID(), RunID: kernel.NewID(), JobID: kernel.NewID(), UnitID: kernel.NewID(), Number: 1,
		Selection: AttemptSelection{CapabilityID: kernel.NewID(), CapabilityVersionID: kernel.NewID(), CapabilityCode: "video.image_to_video", TierID: kernel.NewID(), TierVersionID: kernel.NewID(), AssignmentID: kernel.NewID(), AssignmentVersionID: kernel.NewID(), RouteID: kernel.NewID(), RouteVersionID: kernel.NewID(), Provider: "openrouter", Model: "synthetic-video-model", AccountRef: "synthetic-beijing", Region: "cn-beijing"}}
}
func TestPreparedAttemptIdentitySurvivesReplayAndRejectsRetargeting(t *testing.T) {
	m := &attemptMemory{attempts: map[string]Attempt{}, external: map[string]ExternalIdentity{}}
	ctx := context.Background()
	in := validAttemptInput()
	at := time.Date(2026, 11, 13, 0, 0, 0, 123456789, time.UTC)
	first, err := PrepareAttemptTx(ctx, m, in, at)
	if err != nil || first.ID == "" || first.ProviderRequestKey == "" || first.ID == first.ProviderRequestKey || first.PreparedAt.Nanosecond() != 123456000 {
		t.Fatal("missing stable prepared identity", first, err)
	}
	in.Metadata.TraceID = "0123456789abcdef0123456789abcdef"
	in.Metadata.SpanID = "0123456789abcdef"
	again, err := PrepareAttemptTx(ctx, m, in, at.Add(time.Hour))
	if err != nil || again != first || m.writes != 1 {
		t.Fatal("execution trace/replay replaced original attempt", again, err)
	}
	for _, change := range []func(*AttemptInput){func(x *AttemptInput) { x.UnitID = kernel.NewID() }, func(x *AttemptInput) { x.RunID = kernel.NewID() }, func(x *AttemptInput) { x.Selection.RouteVersionID = kernel.NewID() }, func(x *AttemptInput) {
		x.Metadata.InputDigest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	}} {
		bad := in
		change(&bad)
		if _, err := PrepareAttemptTx(ctx, m, bad, at); !errors.Is(err, kernel.ErrConflict) {
			t.Fatalf("attempt was retargeted: %v", err)
		}
	}
	if m.writes != 1 {
		t.Fatal("retargeted attempt wrote new facts")
	}
}
func TestAttemptRequiresExplicitAICapabilityAndSafeMetadata(t *testing.T) {
	for _, change := range []func(*AttemptInput){func(x *AttemptInput) { x.Selection = AttemptSelection{} }, func(x *AttemptInput) { x.Selection.AccountRef = "https://example.test/?token=secret" }, func(x *AttemptInput) { x.Metadata.TraceID = "Bearer secret" }, func(x *AttemptInput) { x.Metadata.SpanID = "0123456789abcdef" }, func(x *AttemptInput) { x.Metadata.InputDigest = "private prompt" }, func(x *AttemptInput) { x.Number = 0 }} {
		m := &attemptMemory{attempts: map[string]Attempt{}}
		in := validAttemptInput()
		change(&in)
		if _, err := PrepareAttemptTx(context.Background(), m, in, time.Now()); !errors.Is(err, kernel.ErrInvalid) || m.writes != 0 {
			t.Fatalf("unsafe/local attempt accepted: %v", err)
		}
	}
}
func TestExternalAttemptIdentityIsAppendOnlyAndScoped(t *testing.T) {
	m := &attemptMemory{attempts: map[string]Attempt{}, external: map[string]ExternalIdentity{}}
	ctx := context.Background()
	at := time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)
	a, err := PrepareAttemptTx(ctx, m, validAttemptInput(), at)
	if err != nil {
		t.Fatal(err)
	}
	first, err := RecordExternalIdentityTx(ctx, m, a.WorkspaceID, a.ID, "synthetic-external-01", at)
	if err != nil {
		t.Fatal(err)
	}
	again, err := RecordExternalIdentityTx(ctx, m, a.WorkspaceID, a.ID, first.ExternalID, at.Add(time.Hour))
	if err != nil || first != again || m.writes != 2 {
		t.Fatal("external identity duplicated", err)
	}
	if _, err := RecordExternalIdentityTx(ctx, m, a.WorkspaceID, a.ID, "another-external-id", at); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("external identity changed", err)
	}
	if _, err := RecordExternalIdentityTx(ctx, m, kernel.NewID(), a.ID, first.ExternalID, at); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatal("foreign attempt was found", err)
	}
	if _, err := RecordExternalIdentityTx(ctx, m, a.WorkspaceID, a.ID, "https://signed.example.test/?token=secret", at); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("URL entered external metadata", err)
	}
}

func TestAttemptPinsCompilerRuleAndDigestWithoutKeepingPrompt(t *testing.T) {
	m := &attemptMemory{attempts: map[string]Attempt{}}
	in := validAttemptInput()
	in.Metadata.CompilationRule = "shot-compiler-v1"
	in.Metadata.CompilationDigest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	a, e := PrepareAttemptTx(context.Background(), m, in, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	changed := in
	changed.Metadata.CompilationRule = "shot-compiler-v2"
	if _, e = PrepareAttemptTx(context.Background(), m, changed, time.Now()); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("rule replaced", e)
	}
	changed = in
	changed.Metadata.CompilationDigest = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if _, e = PrepareAttemptTx(context.Background(), m, changed, time.Now()); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("compiled source replaced", e)
	}
	if a.Metadata != in.Metadata {
		t.Fatal("rule metadata lost")
	}
	changed = in
	changed.JobID = kernel.NewID()
	changed.Metadata.CompilationRule = "https://private.example.test/?prompt=secret"
	if _, e = PrepareAttemptTx(context.Background(), m, changed, time.Now()); !errors.Is(e, kernel.ErrInvalid) {
		t.Fatal("unsafe compiler metadata accepted", e)
	}
}

func TestAttemptCatalogSourceIsSafeImmutableAndCannotBeBackfilled(t *testing.T) {
	ctx := context.Background()
	for _, source := range []string{"private prompt", "0000000000000000000000000000000000000000000000000000000000000000"} {
		in := validAttemptInput()
		in.Metadata.ExecutionVerificationID = kernel.NewID()
		in.Metadata.ExecutionConstraintsDigest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		in.Metadata.ExecutionSourceDigest = source
		m := &attemptMemory{attempts: map[string]Attempt{}}
		if _, e := PrepareAttemptTx(ctx, m, in, time.Now()); !errors.Is(e, kernel.ErrInvalid) || m.writes != 0 {
			t.Fatal("unsafe source proof persisted", e)
		}
	}
	in := validAttemptInput()
	m := &attemptMemory{attempts: map[string]Attempt{}}
	legacy, e := PrepareAttemptTx(ctx, m, in, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	in.Metadata.ExecutionVerificationID = kernel.NewID()
	in.Metadata.ExecutionConstraintsDigest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	in.Metadata.ExecutionSourceDigest = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if _, e = PrepareAttemptTx(ctx, m, in, time.Now()); !errors.Is(e, kernel.ErrConflict) || m.attempts[legacy.ID] != legacy || m.writes != 1 {
		t.Fatal("legacy proof backfilled on replay", e)
	}
	in.JobID = kernel.NewID()
	current, e := PrepareAttemptTx(ctx, m, in, time.Now())
	if e != nil || current.Metadata.ExecutionSourceDigest != in.Metadata.ExecutionSourceDigest {
		t.Fatal("new source proof lost", e)
	}
	in.Metadata.ExecutionSourceDigest = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	if _, e = PrepareAttemptTx(ctx, m, in, time.Now()); !errors.Is(e, kernel.ErrConflict) || m.attempts[current.ID] != current {
		t.Fatal("source proof replaced on replay", e)
	}
}
