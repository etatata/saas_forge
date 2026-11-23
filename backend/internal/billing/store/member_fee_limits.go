package billingstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
)

func (s *Store) LockMemberFeeLimit(ctx context.Context, wid, uid string) error {
	key, _ := json.Marshal([]string{"member-fee-limit", wid, uid})
	_, err := s.tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, string(key))
	return err
}
func decodeMemberFeeReceipt(raw []byte, err error) (billing.MemberFeeLimitReceipt, bool, error) {
	var out billing.MemberFeeLimitReceipt
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if json.Unmarshal(raw, &out) != nil {
		return out, false, kernel.ErrConflict
	}
	return out, true, nil
}
func (s *Store) FindMemberFeeLimitAction(ctx context.Context, wid, actor, action string) (billing.MemberFeeLimitReceipt, bool, error) {
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT document FROM billing_member_fee_limit_versions WHERE workspace_id=$1 AND actor_id=$2 AND action_id=$3`, wid, actor, action).Scan(&raw)
	return decodeMemberFeeReceipt(raw, err)
}
func (s *Store) CurrentMemberFeeLimit(ctx context.Context, wid, uid string) (billing.MemberFeeLimitReceipt, bool, error) {
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT v.document FROM billing_member_fee_limit_heads h JOIN billing_member_fee_limit_versions v ON v.workspace_id=h.workspace_id AND v.user_id=h.user_id AND v.id=h.receipt_id AND v.revision=h.revision WHERE h.workspace_id=$1 AND h.user_id=$2`, wid, uid).Scan(&raw)
	return decodeMemberFeeReceipt(raw, err)
}
func (s *Store) AppendMemberFeeLimit(ctx context.Context, r billing.MemberFeeLimitReceipt, expected int64) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	var previous any
	if r.PreviousID != "" {
		previous = r.PreviousID
	}
	_, err = s.tx.ExecContext(ctx, `INSERT INTO billing_member_fee_limit_versions(id,workspace_id,user_id,actor_id,revision,previous_id,previous_single,previous_monthly,single_limit,monthly_limit,member_revision,action_id,reason,recorded_at,document) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`, r.ID, r.WorkspaceID, r.UserID, r.ActorID, r.Revision, previous, r.PreviousSingle, r.PreviousMonthly, r.Command.Single, r.Command.Monthly, r.Command.ExpectedMemberRevision, r.Command.ActionID, r.Command.Reason, r.RecordedAt, raw)
	if err != nil {
		return err
	}
	if expected == 0 {
		_, err = s.tx.ExecContext(ctx, `INSERT INTO billing_member_fee_limit_heads(workspace_id,user_id,revision,receipt_id) VALUES($1,$2,$3,$4)`, r.WorkspaceID, r.UserID, r.Revision, r.ID)
		return err
	}
	result, err := s.tx.ExecContext(ctx, `UPDATE billing_member_fee_limit_heads SET revision=$1,receipt_id=$2 WHERE workspace_id=$3 AND user_id=$4 AND revision=$5`, r.Revision, r.ID, r.WorkspaceID, r.UserID, expected)
	return requireOne(result, err)
}

var _ billing.MemberFeeLimitStore = (*Store)(nil)

func (s *Store) LockMemberFeePeriod(ctx context.Context, wid, uid, month string) error {
	if _, err := s.tx.ExecContext(ctx, `INSERT INTO billing_member_fee_periods(workspace_id,user_id,month_start)
	 VALUES($1,$2,$3::date) ON CONFLICT DO NOTHING`, wid, uid, month); err != nil {
		return err
	}
	var exists bool
	return s.tx.QueryRowContext(ctx, `SELECT true FROM billing_member_fee_periods
	 WHERE workspace_id=$1 AND user_id=$2 AND month_start=$3::date FOR UPDATE`, wid, uid, month).Scan(&exists)
}

func (s *Store) MemberFeeUsageWithin(ctx context.Context, wid, uid, month string, available int64) (bool, error) {
	var within bool
	err := s.tx.QueryRowContext(ctx, `SELECT billing_member_fee_usage($1,$2,$3::date) BETWEEN 0 AND $4::bigint`, wid, uid, month, available).Scan(&within)
	return within, err
}

func (s *Store) InsertMemberFeeConfirmation(ctx context.Context, fact billing.MemberFeeConfirmation) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO billing_member_fee_confirmations(workspace_id,user_id,month_start,reservation_id,unit_id,
	 amount,single_limit,monthly_limit,settings_revision,single_parameter_version,monthly_parameter_version,confirmed_at)
	 VALUES($1,$2,$3::date,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, fact.WorkspaceID, fact.UserID, fact.MonthStart, fact.ReservationID,
		fact.UnitID, fact.Amount, fact.Single, fact.Monthly, fact.SettingsRevision, fact.SingleVersion, fact.MonthlyVersion, fact.ConfirmedAt)
	return err
}

var _ billing.MemberFeeConfirmationStore = (*Store)(nil)

func (s *Store) HasMemberFeeAuthorization(ctx context.Context, wid, uid, unit string) (bool, error) {
	var authorized bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_member_fee_confirmations
	 WHERE workspace_id=$1 AND user_id=$2 AND unit_id=$3)`, wid, uid, unit).Scan(&authorized)
	return authorized, err
}
