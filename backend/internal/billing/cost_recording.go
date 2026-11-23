package billing

import (
	"context"
	"reflect"
	"regexp"
	"time"

	"dianying.local/backend/internal/kernel"
)

type CostOrigin struct {
	WorkspaceID, SourceKind, SourceID, UnitID           string
	Provider, AccountRef, Region, RequestKey, Component string
	OccurredAt                                          time.Time
}
type CostEvent struct {
	ID        string
	Origin    CostOrigin
	CreatedAt time.Time
}
type VerifiedCost struct {
	Origin CostOrigin
	CostObservation
	ExternalID, PolicyRef string
}
type CostCommand struct {
	WorkspaceID, SourceKind, SourceID, Component, ActionID, EvidenceID string
	ExpectedRevision                                                   int64
	Kind, ReasonCode                                                   string
}
type CostReceipt struct {
	ID, PolicyRef string
	Event         CostEvent
	CostRevision
	RecordedAt time.Time
}
type CostActionRecord struct {
	Command CostCommand
	Receipt CostReceipt
}
type CostVerifier func(context.Context, CostCommand) (VerifiedCost, error)

var costExternalID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,255}$`)

// CostStore is bound to an already authorized local transaction. Its lock covers
// the source request/component and an optional external alias; it never commits.
type CostStore interface {
	CostNow(context.Context) (time.Time, error)
	LockCostIdentity(context.Context, CostOrigin, string) error
	FindCostEvent(context.Context, CostOrigin) (CostEvent, bool, error)
	FindExternalCost(context.Context, CostOrigin, string) (CostEvent, bool, error)
	InsertCostEvent(context.Context, CostEvent) error
	BindCostExternal(context.Context, CostEvent, string, time.Time) error
	FindCostAction(context.Context, string) (CostActionRecord, bool, error)
	FindCostEvidence(context.Context, CostOrigin, string) (CostReceipt, bool, error)
	CurrentCostRevision(context.Context, string, string) (CostRevision, bool, error)
	AppendCostReceipt(context.Context, CostReceipt, int64) error
	SaveCostAction(context.Context, CostActionRecord) error
}

func validCostSource(kind string) bool {
	switch kind {
	case "ai", "media", "storage", "delivery", "payment", "labor":
		return true
	}
	return false
}
func validCostOrigin(o CostOrigin) bool {
	return quoteIdentity.MatchString(o.WorkspaceID) && validCostSource(o.SourceKind) && quoteIdentity.MatchString(o.SourceID) &&
		quoteIdentity.MatchString(o.RequestKey) && (o.UnitID == "" || quoteIdentity.MatchString(o.UnitID)) && (o.SourceKind != "ai" || o.UnitID != "") &&
		costToken.MatchString(o.Provider) && costToken.MatchString(o.AccountRef) && costToken.MatchString(o.Region) && costToken.MatchString(o.Component) && !o.OccurredAt.IsZero()
}
func sameCostReceipt(r CostReceipt, verified VerifiedCost, command CostCommand) bool {
	// The policy in an existing receipt remains the original registration policy.
	// A current trusted resolver may upgrade, but must still prove identical
	// source identity and normalized evidence before that receipt is recovered.
	return r.Event.Origin == verified.Origin &&
		r.Kind == command.Kind && r.ReasonCode == command.ReasonCode && reflect.DeepEqual(r.CostObservation, verified.CostObservation)
}

// RecordCostTx accepts only facts returned by the registered evidence resolver.
// Costs survive failed jobs, cancellations and merchant returns: recording a
// verified financial fact is independent of generation/settlement success.
func RecordCostTx(ctx context.Context, store CostStore, command CostCommand, verify CostVerifier) (CostReceipt, error) {
	if store == nil || verify == nil {
		return CostReceipt{}, ErrUnavailable
	}
	if !quoteIdentity.MatchString(command.WorkspaceID) || !validCostSource(command.SourceKind) || !quoteIdentity.MatchString(command.SourceID) ||
		!costToken.MatchString(command.Component) || !quoteIdentity.MatchString(command.ActionID) || !quoteIdentity.MatchString(command.EvidenceID) || command.ExpectedRevision < 0 {
		return CostReceipt{}, kernel.ErrInvalid
	}
	verified, err := verify(ctx, command)
	if err != nil {
		return CostReceipt{}, err
	}
	verified.Origin.OccurredAt = verified.Origin.OccurredAt.UTC().Truncate(time.Microsecond)
	if !validCostOrigin(verified.Origin) || verified.Origin.WorkspaceID != command.WorkspaceID || verified.Origin.SourceKind != command.SourceKind || verified.Origin.SourceID != command.SourceID ||
		verified.Origin.Component != command.Component || verified.EvidenceID != command.EvidenceID || !costToken.MatchString(verified.PolicyRef) ||
		(verified.ExternalID != "" && !costExternalID.MatchString(verified.ExternalID)) {
		return CostReceipt{}, kernel.ErrConflict
	}
	verified.CostObservation, err = canonicalCostObservation(verified.CostObservation)
	if err != nil {
		return CostReceipt{}, err
	}
	if err := store.LockCostIdentity(ctx, verified.Origin, verified.ExternalID); err != nil {
		return CostReceipt{}, err
	}
	event, found, err := store.FindCostEvent(ctx, verified.Origin)
	if err != nil {
		return CostReceipt{}, err
	}
	if found && event.Origin != verified.Origin {
		return CostReceipt{}, kernel.ErrConflict
	}
	if verified.ExternalID != "" {
		alias, exists, err := store.FindExternalCost(ctx, verified.Origin, verified.ExternalID)
		if err != nil {
			return CostReceipt{}, err
		}
		if exists && (!found || alias.ID != event.ID || alias.Origin != event.Origin) {
			return CostReceipt{}, kernel.ErrConflict
		}
	}
	old, replay, err := store.FindCostAction(ctx, command.ActionID)
	if err != nil {
		return CostReceipt{}, err
	}
	if replay && (old.Command != command || !found || old.Receipt.Event.ID != event.ID || !sameCostReceipt(old.Receipt, verified, command)) {
		return CostReceipt{}, kernel.ErrConflict
	}
	prior, evidenceReplay, err := store.FindCostEvidence(ctx, verified.Origin, command.EvidenceID)
	if err != nil {
		return CostReceipt{}, err
	}
	if evidenceReplay && (!found || prior.Event.ID != event.ID || !sameCostReceipt(prior, verified, command)) {
		return CostReceipt{}, kernel.ErrConflict
	}
	at, err := store.CostNow(ctx)
	if err != nil || at.IsZero() {
		if err != nil {
			return CostReceipt{}, err
		}
		return CostReceipt{}, ErrUnavailable
	}
	at = at.UTC().Truncate(time.Microsecond)
	if !found {
		if command.ExpectedRevision != 0 {
			return CostReceipt{}, kernel.ErrConflict
		}
		event = CostEvent{ID: kernel.NewID(), Origin: verified.Origin, CreatedAt: at}
		if err := store.InsertCostEvent(ctx, event); err != nil {
			return CostReceipt{}, err
		}
	}
	if verified.ExternalID != "" {
		if err := store.BindCostExternal(ctx, event, verified.ExternalID, at); err != nil {
			return CostReceipt{}, err
		}
	}
	if replay {
		return old.Receipt, nil
	}
	if evidenceReplay {
		if err := store.SaveCostAction(ctx, CostActionRecord{Command: command, Receipt: prior}); err != nil {
			return CostReceipt{}, err
		}
		return prior, nil
	}
	head, hasHead, err := store.CurrentCostRevision(ctx, command.WorkspaceID, event.ID)
	if err != nil {
		return CostReceipt{}, err
	}
	var history []CostRevision
	if hasHead {
		history = []CostRevision{head}
	}
	if (!hasHead && command.ExpectedRevision != 0) || (hasHead && command.ExpectedRevision != head.Revision) {
		return CostReceipt{}, kernel.ErrConflict
	}
	revision, err := PlanCostRevision(history, verified.CostObservation, command.Kind, command.ReasonCode)
	if err != nil {
		return CostReceipt{}, err
	}
	receipt := CostReceipt{ID: kernel.NewID(), PolicyRef: verified.PolicyRef, Event: event, CostRevision: revision, RecordedAt: at}
	if err := store.AppendCostReceipt(ctx, receipt, command.ExpectedRevision); err != nil {
		return CostReceipt{}, err
	}
	if err := store.SaveCostAction(ctx, CostActionRecord{Command: command, Receipt: receipt}); err != nil {
		return CostReceipt{}, err
	}
	return receipt, nil
}
