package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/platformconfig"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

func memberFeeConfirmation(tx *sql.Tx, actor, wid string) billing.QuoteConfirmationCheck {
	return func(ctx context.Context, reservation billing.Reservation, clock kernel.Clock) error {
		_, role, err := workspace.NameAndRole(ctx, workspacestore.New(tx), actor, wid, false)
		if err != nil {
			return err
		}
		switch role {
		case "owner", "admin":
			return nil
		case "member":
		default:
			return identity.ErrForbidden
		}
		return billing.RecordMemberFeeConfirmationTx(ctx, billingstore.New(tx), billing.MemberFeeConfirmation{
			WorkspaceID: wid, UserID: actor, UnitID: reservation.UnitID, ReservationID: reservation.ID,
			Amount: reservation.Amount,
		}, clock, func(ctx context.Context) (billing.MemberFeeDefaults, error) { return readMemberFeeDefaults(ctx, tx) })
	}
}

func readMemberFeeDefaults(ctx context.Context, tx *sql.Tx) (billing.MemberFeeDefaults, error) {
	snapshot, err := platformconfig.ReadSnapshot(ctx, platformconfigstore.New(tx))
	if err != nil {
		return billing.MemberFeeDefaults{}, err
	}
	defaultLimit := func(key string) (int64, int64, error) {
		parameter := snapshot[key]
		version, err := strconv.ParseInt(parameter.Version, 10, 64)
		var value int64
		if err != nil || version < 1 || json.Unmarshal(parameter.Value, &value) != nil || value < 0 {
			return 0, 0, billing.ErrUnavailable
		}
		return value, version, nil
	}
	single, singleVersion, err := defaultLimit("member_fee_limit_single")
	if err != nil {
		return billing.MemberFeeDefaults{}, err
	}
	monthly, monthlyVersion, err := defaultLimit("member_fee_limit_monthly")
	if err != nil {
		return billing.MemberFeeDefaults{}, err
	}
	return billing.MemberFeeDefaults{Single: single, Monthly: monthly, SingleVersion: singleVersion, MonthlyVersion: monthlyVersion}, nil
}
