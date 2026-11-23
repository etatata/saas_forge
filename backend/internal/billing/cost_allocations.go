package billing

import (
	"context"
	"reflect"
	"time"

	"dianying.local/backend/internal/kernel"
)

type CostAllocationCommand struct {
	WorkspaceID, EventID, ActionID, EvidenceID      string
	ExpectedCostRevision, ExpectedAllocationVersion int64
}
type VerifiedCostAllocation struct {
	EvidenceID, PolicyRef, ReasonCode, Unallocated string
	CostRevision                                   int64
	Shares                                         []CostShare
}
type CostAllocationReceipt struct {
	ID, EvidenceID, PolicyRef, ReasonCode string
	Event                                 CostEvent
	CostAllocation
	RecordedAt time.Time
}
type CostAllocationAction struct {
	Command CostAllocationCommand
	Receipt CostAllocationReceipt
}
type CostAllocationVerifier func(context.Context, CostEvent, CostAllocationCommand) (VerifiedCostAllocation, error)
type CostTargetVerifier func(context.Context, CostEvent, []CostShare) error
type CostAllocationStore interface {
	CostStore
	FindCostEventByID(context.Context, string, string) (CostEvent, bool, error)
	ReadCostRevision(context.Context, string, string, int64) (CostRevision, bool, error)
	CurrentCostAllocation(context.Context, string, string) (CostAllocationReceipt, bool, error)
	FindCostAllocationAction(context.Context, string) (CostAllocationAction, bool, error)
	FindCostAllocationEvidence(context.Context, string, string, string) (CostAllocationReceipt, bool, error)
	AppendCostAllocation(context.Context, CostAllocationReceipt, int64) error
	SaveCostAllocationAction(context.Context, CostAllocationAction) error
}

func AllocateCostTx(ctx context.Context, store CostAllocationStore, command CostAllocationCommand, verify CostAllocationVerifier, targets CostTargetVerifier) (CostAllocationReceipt, error) {
	if store == nil || verify == nil || targets == nil {
		return CostAllocationReceipt{}, ErrUnavailable
	}
	if !quoteIdentity.MatchString(command.WorkspaceID) || !quoteIdentity.MatchString(command.EventID) || !quoteIdentity.MatchString(command.ActionID) || !quoteIdentity.MatchString(command.EvidenceID) || command.ExpectedCostRevision < 1 || command.ExpectedAllocationVersion < 0 {
		return CostAllocationReceipt{}, kernel.ErrInvalid
	}
	event, found, err := store.FindCostEventByID(ctx, command.WorkspaceID, command.EventID)
	if err != nil {
		return CostAllocationReceipt{}, err
	}
	if !found {
		return CostAllocationReceipt{}, kernel.ErrNotFound
	}
	if err := store.LockCostIdentity(ctx, event.Origin, ""); err != nil {
		return CostAllocationReceipt{}, err
	}
	proof, err := verify(ctx, event, command)
	if err != nil {
		return CostAllocationReceipt{}, err
	}
	if proof.EvidenceID != command.EvidenceID || proof.CostRevision != command.ExpectedCostRevision || !costToken.MatchString(proof.PolicyRef) ||
		(proof.ReasonCode != "initial" && proof.ReasonCode != "cost_revision" && proof.ReasonCode != "allocation_correction") {
		return CostAllocationReceipt{}, kernel.ErrConflict
	}
	source, found, err := store.ReadCostRevision(ctx, command.WorkspaceID, event.ID, command.ExpectedCostRevision)
	if err != nil {
		return CostAllocationReceipt{}, err
	}
	if !found {
		return CostAllocationReceipt{}, kernel.ErrConflict
	}
	action, replay, err := store.FindCostAllocationAction(ctx, command.ActionID)
	if err != nil {
		return CostAllocationReceipt{}, err
	}
	if replay && action.Command != command {
		return CostAllocationReceipt{}, kernel.ErrConflict
	}
	old, evidenceReplay, err := store.FindCostAllocationEvidence(ctx, command.WorkspaceID, event.ID, command.EvidenceID)
	if err != nil {
		return CostAllocationReceipt{}, err
	}
	previous := command.ExpectedAllocationVersion
	if replay {
		old, evidenceReplay = action.Receipt, true
	}
	if evidenceReplay {
		previous = old.Version - 1
	}
	allocation, err := PlanCostAllocation(source, previous, proof.Shares, proof.Unallocated)
	if err != nil {
		return CostAllocationReceipt{}, err
	}
	if err := targets(ctx, event, allocation.Shares); err != nil {
		return CostAllocationReceipt{}, err
	}
	if evidenceReplay {
		// Restore the original policy tag after current source/ownership and
		// exact normalized allocation evidence have been verified again.
		if old.Event != event || old.EvidenceID != proof.EvidenceID || old.ReasonCode != proof.ReasonCode || !reflect.DeepEqual(old.CostAllocation, allocation) {
			return CostAllocationReceipt{}, kernel.ErrConflict
		}
		if !replay {
			if err := store.SaveCostAllocationAction(ctx, CostAllocationAction{Command: command, Receipt: old}); err != nil {
				return CostAllocationReceipt{}, err
			}
		}
		return old, nil
	}
	head, exists, err := store.CurrentCostRevision(ctx, command.WorkspaceID, event.ID)
	if err != nil {
		return CostAllocationReceipt{}, err
	}
	prior, hasPrior, err := store.CurrentCostAllocation(ctx, command.WorkspaceID, event.ID)
	if err != nil {
		return CostAllocationReceipt{}, err
	}
	if !exists || head.Revision != command.ExpectedCostRevision || (hasPrior && prior.Version != command.ExpectedAllocationVersion) || (!hasPrior && command.ExpectedAllocationVersion != 0) {
		return CostAllocationReceipt{}, kernel.ErrConflict
	}
	at, err := store.CostNow(ctx)
	if err != nil {
		return CostAllocationReceipt{}, err
	}
	if at.IsZero() {
		return CostAllocationReceipt{}, ErrUnavailable
	}
	receipt := CostAllocationReceipt{ID: kernel.NewID(), EvidenceID: proof.EvidenceID, PolicyRef: proof.PolicyRef, ReasonCode: proof.ReasonCode, Event: event, CostAllocation: allocation, RecordedAt: at.UTC().Truncate(time.Microsecond)}
	if err := store.AppendCostAllocation(ctx, receipt, command.ExpectedAllocationVersion); err != nil {
		return CostAllocationReceipt{}, err
	}
	if err := store.SaveCostAllocationAction(ctx, CostAllocationAction{Command: command, Receipt: receipt}); err != nil {
		return CostAllocationReceipt{}, err
	}
	return receipt, nil
}
