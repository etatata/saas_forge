package ai

import (
	"context"
	"regexp"
	"strings"
	"time"

	"saasforge.local/backend/internal/kernel"
)

// AttemptSelection contains catalog references and logical account metadata.
// It deliberately has no credentials, request body, URLs or arbitrary params.
type AttemptSelection struct {
	CapabilityID, CapabilityVersionID, CapabilityCode string
	TierID, TierVersionID                             string
	AssignmentID, AssignmentVersionID                 string
	RouteID, RouteVersionID                           string
	Provider, Model, AccountRef, Region               string
}
type AttemptMetadata struct{ TraceID, SpanID, InputDigest, CompilationRule, CompilationDigest, ExecutionVerificationID, ExecutionConstraintsDigest, ExecutionSourceDigest, ReferenceRule, ReferenceScopeDigest, ReferenceDigest, ReferenceBindings string }
type AttemptInput struct {
	WorkspaceID, RunID, JobID, UnitID string
	Number                            int64
	Selection                         AttemptSelection
	Metadata                          AttemptMetadata
}
type Attempt struct {
	AttemptInput
	ID, ProviderRequestKey string
	PreparedAt             time.Time
}
type ExternalIdentity struct {
	WorkspaceID, AttemptID, Provider, AccountRef, Region, ExternalID string
	ObservedAt                                                       time.Time
}

// AttemptStore is bound to the caller's already authorized transaction.
// Job/lease, catalog availability, license and budget gates belong to the
// execution use case. None of these methods submit a request or commit a tx.
type AttemptStore interface {
	LockAttemptSlot(context.Context, string, string, int64) error
	FindAttempt(context.Context, string, string, int64) (Attempt, bool, error)
	InsertAttempt(context.Context, Attempt) error
	LockAttempt(context.Context, string, string) (Attempt, bool, error)
	FindExternal(context.Context, string, string) (ExternalIdentity, bool, error)
	InsertExternal(context.Context, ExternalIdentity) error
}

var attemptUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var attemptCapability = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)
var attemptProvider = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
var attemptModel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,99}$`)
var attemptAccount = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)
var attemptRegion = regexp.MustCompile(`^[a-z]{2}(-[a-z0-9]+)+$`)
var externalToken = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,255}$`)
var compilationRule = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)
var metadataHex = regexp.MustCompile(`^[0-9a-f]+$`)

func validMetadataHex(value string, size int) bool {
	return value == "" || (len(value) == size && metadataHex.MatchString(value) && value != strings.Repeat("0", size))
}
func validAttempt(in AttemptInput) bool {
	s := in.Selection
	for _, id := range []string{in.WorkspaceID, in.RunID, in.JobID, in.UnitID, s.CapabilityID, s.CapabilityVersionID, s.TierID, s.TierVersionID, s.AssignmentID, s.AssignmentVersionID, s.RouteID, s.RouteVersionID} {
		if !attemptUUID.MatchString(id) {
			return false
		}
	}
	m := in.Metadata
	if _, _, e := ReferencePolicyFromMetadata(m); e != nil {
		return false
	}
	if (m.ExecutionVerificationID == "") != (m.ExecutionConstraintsDigest == "") || (m.ExecutionVerificationID != "" && !attemptUUID.MatchString(m.ExecutionVerificationID)) || !validMetadataHex(m.ExecutionConstraintsDigest, 64) || !validMetadataHex(m.ExecutionSourceDigest, 64) || m.ExecutionSourceDigest != "" && m.ExecutionVerificationID == "" {
		return false
	}
	return in.Number > 0 && len(s.CapabilityCode) <= 64 && attemptCapability.MatchString(s.CapabilityCode) &&
		attemptProvider.MatchString(s.Provider) && attemptModel.MatchString(s.Model) && attemptAccount.MatchString(s.AccountRef) && attemptRegion.MatchString(s.Region) &&
		(m.CompilationRule == "" || compilationRule.MatchString(m.CompilationRule)) && validMetadataHex(m.CompilationDigest, 64) && (m.CompilationDigest == "" || m.CompilationRule != "") && validMetadataHex(m.TraceID, 32) && validMetadataHex(m.SpanID, 16) && validMetadataHex(m.InputDigest, 64) && (m.TraceID == "") == (m.SpanID == "")
}

// PrepareAttemptTx freezes a provider-call identity, not a submission result.
// Local work must not invoke it. The number is an explicit call within a job;
// retries/lease ownership changes reuse it, not a trace/span as a business key.
func PrepareAttemptTx(ctx context.Context, store AttemptStore, in AttemptInput, at time.Time) (Attempt, error) {
	if in.Metadata.ReferenceBindings != "" {
		items, e := ParseReferenceBindings(in.Metadata.ReferenceBindings)
		if e != nil {
			return Attempt{}, kernel.ErrInvalid
		}
		in.Metadata.ReferenceBindings, e = CanonicalReferenceBindings(items)
		if e != nil {
			return Attempt{}, kernel.ErrInvalid
		}
	}
	if store == nil || at.IsZero() || !validAttempt(in) {
		return Attempt{}, kernel.ErrInvalid
	}
	if err := store.LockAttemptSlot(ctx, in.WorkspaceID, in.JobID, in.Number); err != nil {
		return Attempt{}, err
	}
	previous, found, err := store.FindAttempt(ctx, in.WorkspaceID, in.JobID, in.Number)
	if err != nil {
		return Attempt{}, err
	}
	if found {
		expected := in
		expected.Metadata.TraceID = previous.Metadata.TraceID
		expected.Metadata.SpanID = previous.Metadata.SpanID
		if previous.AttemptInput != expected {
			return Attempt{}, kernel.ErrConflict
		}
		return previous, nil
	}
	out := Attempt{AttemptInput: in, ID: kernel.NewID(), ProviderRequestKey: kernel.NewID(), PreparedAt: at.UTC().Truncate(time.Microsecond)}
	if err := store.InsertAttempt(ctx, out); err != nil {
		return Attempt{}, err
	}
	return out, nil
}

// RecordExternalIdentityTx only associates an observed provider identifier.
// It does not authorize a resubmission or imply provider/technical completion.
func RecordExternalIdentityTx(ctx context.Context, store AttemptStore, wid, id, external string, at time.Time) (ExternalIdentity, error) {
	if store == nil || at.IsZero() || !attemptUUID.MatchString(wid) || !attemptUUID.MatchString(id) || !externalToken.MatchString(external) {
		return ExternalIdentity{}, kernel.ErrInvalid
	}
	a, found, err := store.LockAttempt(ctx, wid, id)
	if err != nil {
		return ExternalIdentity{}, err
	}
	if !found {
		return ExternalIdentity{}, kernel.ErrNotFound
	}
	previous, found, err := store.FindExternal(ctx, wid, id)
	if err != nil {
		return ExternalIdentity{}, err
	}
	if found {
		if previous.ExternalID != external {
			return ExternalIdentity{}, kernel.ErrConflict
		}
		return previous, nil
	}
	x := ExternalIdentity{WorkspaceID: wid, AttemptID: id, Provider: a.Selection.Provider, AccountRef: a.Selection.AccountRef, Region: a.Selection.Region, ExternalID: external, ObservedAt: at.UTC().Truncate(time.Microsecond)}
	if err := store.InsertExternal(ctx, x); err != nil {
		return ExternalIdentity{}, err
	}
	return x, nil
}
