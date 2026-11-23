package workspace

import (
	"context"

	"errors"
	"time"
)

type InvitationTargetLocker interface {
	LockInvitationTarget(context.Context, string, *string) error
}

// LockInvitationTarget preserves registration's space-before-invitation lock order.
func LockInvitationTarget(ctx context.Context, tx InvitationTargetLocker, wid string) error {
	var name string
	err := tx.LockInvitationTarget(ctx, wid, &name)
	if errors.Is(err, ErrNotFound) {
		return ErrInvalid
	}
	return err
}

// AddRegisteredMember participates in the identity registration transaction.
func (s *Service) AddRegisteredMember(ctx context.Context, tx Session, uid, wid, role, invite string) error {
	if err := tx.InsertMember(ctx, wid, uid, role); err != nil {
		return err
	}
	if err := tx.SetDefault(ctx, uid, wid, false); err != nil {
		return err
	}
	if err := tx.AdvanceSpace(ctx, wid); err != nil {
		return err
	}
	return s.teamAudit(ctx, tx, uid, wid, invite, "workspace_invitation_accepted", map[string]string{"role": role})
}

// AcceptRegisteredInvitation stores the original onboarding receipt; credentials
// and eligibility are handled by identity, inside the same caller transaction.
func (s *Service) AcceptRegisteredInvitation(ctx context.Context, tx Session, id, uid, wid, event, mac, key string, at time.Time) error {
	err := tx.AcceptRegisteredInvitation(ctx, at, uid, wid, event, mac, key, id)
	return err
}
