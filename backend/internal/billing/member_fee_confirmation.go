package billing

import (
	"context"
	"errors"
	"time"

	"dianying.local/backend/internal/kernel"
)

var ErrMemberFeeLimit = errors.Join(errors.New("member fee limit exceeded"), kernel.ErrConflict)

type MemberFeeDefaults struct {
	Single, Monthly, SingleVersion, MonthlyVersion int64
}

type MemberFeeConfirmation struct {
	WorkspaceID, UserID, MonthStart, ReservationID, UnitID string
	Amount, Single, Monthly, SettingsRevision              int64
	SingleVersion, MonthlyVersion                          int64
	ConfirmedAt                                            time.Time
}

type MemberFeeConfirmationStore interface {
	LockMemberFeeLimit(context.Context, string, string) error
	CurrentMemberFeeLimit(context.Context, string, string) (MemberFeeLimitReceipt, bool, error)
	LockMemberFeePeriod(context.Context, string, string, string) error
	MemberFeeUsageWithin(context.Context, string, string, string, int64) (bool, error)
	InsertMemberFeeConfirmation(context.Context, MemberFeeConfirmation) error
}

// RecordMemberFeeConfirmationTx runs with the wallet locked, so releases and
// returns cannot change this member's remaining allowance during confirmation.
func RecordMemberFeeConfirmationTx(ctx context.Context, store MemberFeeConfirmationStore, fact MemberFeeConfirmation, clock kernel.Clock, defaults func(context.Context) (MemberFeeDefaults, error)) error {
	if store == nil || !quoteIdentity.MatchString(fact.WorkspaceID) || !quoteIdentity.MatchString(fact.UserID) ||
		!quoteIdentity.MatchString(fact.ReservationID) || !quoteIdentity.MatchString(fact.UnitID) || fact.Amount <= 0 || clock == nil || defaults == nil {
		return kernel.ErrInvalid
	}
	if err := store.LockMemberFeeLimit(ctx, fact.WorkspaceID, fact.UserID); err != nil {
		return err
	}
	loc, err := time.LoadLocation(WorkspaceUsageTimeZone)
	if err != nil {
		return err
	}
	fact.ConfirmedAt = clock().UTC()
	if fact.ConfirmedAt.IsZero() {
		return kernel.ErrInvalid
	}
	local := fact.ConfirmedAt.In(loc)
	fact.MonthStart = time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, loc).Format(time.DateOnly)
	settings, _, err := store.CurrentMemberFeeLimit(ctx, fact.WorkspaceID, fact.UserID)
	if err != nil {
		return err
	}
	current, err := defaults(ctx)
	if err != nil {
		return err
	}
	fact.SettingsRevision = settings.Revision
	fact.Single, fact.SingleVersion = effectiveFeeLimit(settings.Command.Single, current.Single, current.SingleVersion)
	fact.Monthly, fact.MonthlyVersion = effectiveFeeLimit(settings.Command.Monthly, current.Monthly, current.MonthlyVersion)
	if fact.Single < fact.Amount || fact.Monthly < fact.Amount {
		return ErrMemberFeeLimit
	}
	if err := store.LockMemberFeePeriod(ctx, fact.WorkspaceID, fact.UserID, fact.MonthStart); err != nil {
		return err
	}
	within, err := store.MemberFeeUsageWithin(ctx, fact.WorkspaceID, fact.UserID, fact.MonthStart, fact.Monthly-fact.Amount)
	if err != nil {
		return err
	}
	if !within {
		return ErrMemberFeeLimit
	}
	return store.InsertMemberFeeConfirmation(ctx, fact)
}

func effectiveFeeLimit(explicit *int64, fallback, version int64) (int64, int64) {
	if explicit != nil {
		return *explicit, 0
	}
	return fallback, version
}
