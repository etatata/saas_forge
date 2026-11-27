package ai

import (
	"context"
	"reflect"
	"time"

	"saasforge.local/backend/internal/kernel"
)

// A repair authority delegates only the two frozen native stages. It does not
// amend the ordinary budget's call cap, initial usage or parent profile.
type RepairExecutionStage struct {
	Selection                         AttemptSelection
	VerificationID, ConstraintsDigest string
	ConstraintSourceDigest            string
	MaxMicros                         int64
}
type RepairExecutionAuthority struct {
	ID, WorkspaceID, TaskID, RequestID, RunID, UnitID, Reference string
	ProfileDigest, SourceDigest, CompilerRule                    string
	ExpectedCalls, ExpectedMicros                                int64
	Stages                                                       []RepairExecutionStage
}
type RepairExecutionConsumption struct {
	WorkspaceID, AuthorityID, AttemptID, CapabilityCode string
}
type RepairExecutionAuthorityStore interface {
	ExecutionBudgetStore
	FindRepairExecutionAuthority(context.Context, string, string) (RepairExecutionAuthority, bool, error)
	InsertRepairExecutionAuthority(context.Context, RepairExecutionAuthority) error
}
type RepairExecutionStore interface {
	RepairExecutionAuthorityStore
	LockAttempt(context.Context, string, string) (Attempt, bool, error)
	FindRepairExecutionConsumption(context.Context, string, string) (RepairExecutionConsumption, bool, error)
	RepairExecutionStageUsed(context.Context, string, string, string) (bool, error)
	InsertRepairExecutionConsumption(context.Context, RepairExecutionConsumption) error
}
type RepairExecutionVerifier func(context.Context, RepairExecutionAuthority) error

type RepairExecutionControlStore interface {
	ExecutionControlStore
	RepairExecutionStore
}

// A repair gets its own control item within the original billing unit. It must
// never inherit another repair's attempt counter or closed-item disposition.
func StepRepairExecutionTx(ctx context.Context, s RepairExecutionControlStore, p ExecutionControlPolicy, b ExecutionBudgetPolicy, authorityID, profile string, op ExecutionControlOperation) (ExecutionControlDecision, error) {
	if s == nil || !attemptUUID.MatchString(authorityID) || profile == "" || !validMetadataHex(profile, 64) {
		return ExecutionControlDecision{}, kernel.ErrInvalid
	}
	return stepExecutionTx(ctx, s, p, b, op, func(attempt Attempt, ticket ExecutionTicket) error {
		a, found, e := s.FindRepairExecutionAuthority(ctx, op.WorkspaceID, authorityID)
		if e != nil {
			return e
		}
		if !found || !validRepairExecutionAuthority(b, a) || a.ID != authorityID || a.WorkspaceID != op.WorkspaceID || a.ProfileDigest != profile || attempt.RunID != a.RunID || attempt.UnitID != a.UnitID || ticket.ItemKey != authorityID {
			return kernel.ErrConflict
		}
		return nil
	}, func(r ExecutionReservation) error {
		return ReserveRepairExecutionTx(ctx, s, b, authorityID, profile, r)
	}, planRepairExecutionControl)
}

// A known terminal native result resolves only the canceled repair's business
// scope. The supplier outcome and original money reservation remain untouched.
func planRepairExecutionControl(p ExecutionControlPolicy, v ExecutionControlView, q ExecutionQueueState, now time.Time) (ExecutionControlDecision, error) {
	d, e := PlanExecutionControl(p, v, q, now)
	if e == nil && d.Action == "completed" && v.Ticket.CancelRequested {
		d.Action = "canceled"
		d.AllowPublish = false
		d.AllowCharge = false
	}
	return d, e
}

func validRepairExecutionAuthority(p ExecutionBudgetPolicy, a RepairExecutionAuthority) bool {
	if !validExecutionBudgetPolicy(p) || p.ProfileDigest == "" || p.LimitMicros > 50000000 || p.AccountSlots != 1 || a.Reference != p.Reference || a.ProfileDigest == "" || !validMetadataHex(a.ProfileDigest, 64) || a.SourceDigest == "" || !validMetadataHex(a.SourceDigest, 64) || !compilationRule.MatchString(a.CompilerRule) || a.ExpectedCalls < p.InitialCalls || a.ExpectedCalls > 1000000 || a.ExpectedMicros < p.InitialMicros || a.ExpectedMicros > p.LimitMicros || len(a.Stages) != 2 {
		return false
	}
	for _, id := range []string{a.ID, a.WorkspaceID, a.TaskID, a.RequestID, a.RunID, a.UnitID} {
		if !attemptUUID.MatchString(id) {
			return false
		}
	}
	total := int64(0)
	for n, stage := range a.Stages {
		s := stage.Selection
		if s.CapabilityCode != []string{"image.generate", "video.image_to_video"}[n] || s.Provider != p.Provider || s.AccountRef != p.AccountRef || s.Region != p.Region || !attemptModel.MatchString(s.Model) || !attemptUUID.MatchString(stage.VerificationID) || (stage.ConstraintsDigest == "") == (stage.ConstraintSourceDigest == "") || !validMetadataHex(stage.ConstraintsDigest, 64) || !validMetadataHex(stage.ConstraintSourceDigest, 64) || stage.MaxMicros < 1 || stage.MaxMicros > p.LimitMicros-total {
			return false
		}
		for _, id := range []string{s.CapabilityID, s.CapabilityVersionID, s.TierID, s.TierVersionID, s.AssignmentID, s.AssignmentVersionID, s.RouteID, s.RouteVersionID} {
			if !attemptUUID.MatchString(id) {
				return false
			}
		}
		total += stage.MaxMicros
	}
	return true
}

// The caller verifies current repair responsibility, access and exact original
// native budget ownership after this function holds the parent budget lock.
// A replay repeats that verification, but never rewrites its usage baseline.
func AuthorizeRepairExecutionTx(ctx context.Context, s RepairExecutionAuthorityStore, p ExecutionBudgetPolicy, a RepairExecutionAuthority, verify RepairExecutionVerifier) error {
	if s == nil || verify == nil || !validRepairExecutionAuthority(p, a) {
		return kernel.ErrInvalid
	}
	saved, used, e := s.LockExecutionBudget(ctx, p)
	if e != nil {
		return e
	}
	if saved != p {
		return kernel.ErrConflict
	}
	if e = verify(ctx, a); e != nil {
		return e
	}
	old, found, e := s.FindRepairExecutionAuthority(ctx, a.WorkspaceID, a.ID)
	if e != nil {
		return e
	}
	if found {
		if !reflect.DeepEqual(old, a) {
			return kernel.ErrConflict
		}
		return nil
	}
	if used.Calls != a.ExpectedCalls || used.Micros != a.ExpectedMicros {
		return kernel.ErrConflict
	}
	total := int64(0)
	for _, stage := range a.Stages {
		total += stage.MaxMicros
	}
	if used.Micros > p.LimitMicros-total {
		return ErrExecutionBudget
	}
	a.Stages = append([]RepairExecutionStage(nil), a.Stages...)
	return s.InsertRepairExecutionAuthority(ctx, a)
}

// Both consumption and the unchanged parent reservation belong to the caller's
// transaction. Unknown account occupancy never consumes a repair stage.
func ReserveRepairExecutionTx(ctx context.Context, s RepairExecutionStore, p ExecutionBudgetPolicy, authorityID, profile string, r ExecutionReservation) error {
	if s == nil || !validExecutionBudgetPolicy(p) || !attemptUUID.MatchString(authorityID) || !attemptUUID.MatchString(r.WorkspaceID) || !attemptUUID.MatchString(r.AttemptID) || r.Reference != p.Reference || r.Micros < 1 {
		return kernel.ErrInvalid
	}
	// Match execution control's attempt -> original budget -> account order.
	attempt, found, e := s.LockAttempt(ctx, r.WorkspaceID, r.AttemptID)
	if e != nil {
		return e
	}
	if !found {
		return kernel.ErrConflict
	}
	saved, used, e := s.LockExecutionBudget(ctx, p)
	if e != nil {
		return e
	}
	if saved != p {
		return kernel.ErrConflict
	}
	a, found, e := s.FindRepairExecutionAuthority(ctx, r.WorkspaceID, authorityID)
	if e != nil {
		return e
	}
	if !found || !validRepairExecutionAuthority(p, a) || a.WorkspaceID != r.WorkspaceID || a.ID != authorityID || a.ProfileDigest != profile {
		return kernel.ErrConflict
	}
	if attempt.ID != r.AttemptID || attempt.WorkspaceID != r.WorkspaceID || attempt.RunID != a.RunID || attempt.UnitID != a.UnitID || attempt.Number != 1 || attempt.Metadata.CompilationRule != a.CompilerRule || attempt.Metadata.CompilationDigest == "" || !validMetadataHex(attempt.Metadata.CompilationDigest, 64) {
		return kernel.ErrConflict
	}
	var stage *RepairExecutionStage
	for n := range a.Stages {
		if a.Stages[n].Selection.CapabilityCode == attempt.Selection.CapabilityCode {
			stage = &a.Stages[n]
		}
	}
	if stage == nil || stage.Selection != attempt.Selection || stage.VerificationID != attempt.Metadata.ExecutionVerificationID || r.Micros != stage.MaxMicros {
		return kernel.ErrConflict
	}
	// Legacy authorities retain their exact-request binding. New catalog-source
	// authorities permit a newly materialized frame, while its final request proof
	// remains independently frozen on the attempt and enforced at the adapter.
	if stage.ConstraintSourceDigest != "" {
		if stage.ConstraintSourceDigest != attempt.Metadata.ExecutionSourceDigest || attempt.Metadata.ExecutionConstraintsDigest == "" || !validMetadataHex(attempt.Metadata.ExecutionConstraintsDigest, 64) {
			return kernel.ErrConflict
		}
	} else if stage.ConstraintsDigest != attempt.Metadata.ExecutionConstraintsDigest {
		return kernel.ErrConflict
	}
	consumption := RepairExecutionConsumption{WorkspaceID: r.WorkspaceID, AuthorityID: a.ID, AttemptID: r.AttemptID, CapabilityCode: attempt.Selection.CapabilityCode}
	old, found, e := s.FindExecutionReservation(ctx, r.WorkspaceID, r.AttemptID)
	if e != nil {
		return e
	}
	if found {
		c, exists, e := s.FindRepairExecutionConsumption(ctx, r.WorkspaceID, r.AttemptID)
		if e != nil {
			return e
		}
		if old != r || !exists || c != consumption {
			return kernel.ErrConflict
		}
		return nil
	}
	spent, e := s.RepairExecutionStageUsed(ctx, a.WorkspaceID, a.ID, consumption.CapabilityCode)
	if e != nil {
		return e
	}
	if spent {
		return ErrExecutionBudget
	}
	if used.Calls < a.ExpectedCalls || used.Micros < a.ExpectedMicros {
		return kernel.ErrConflict
	}
	if r.Micros > p.LimitMicros || used.Micros > p.LimitMicros-r.Micros {
		return ErrExecutionBudget
	}
	slots, unknown, e := s.AccountExecutionOccupancy(ctx, p.Provider, p.AccountRef, p.Region)
	if e != nil {
		return e
	}
	if unknown || slots < 0 || slots >= p.AccountSlots {
		return ErrAccountOccupied
	}
	if e = s.InsertRepairExecutionConsumption(ctx, consumption); e != nil {
		return e
	}
	return s.InsertExecutionReservation(ctx, r)
}
