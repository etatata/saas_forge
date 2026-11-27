package identity

import (
	"context"
	"database/sql"
	"saasforge.local/backend/internal/database"
	"testing"
	"time"
)

// Seed canonical, conserved billing facts without importing the billing writer
// (which depends on identity authorization). Runtime queries use its read port.
func seedBillingQueryFacts(t *testing.T, s *Service, wid string, now time.Time) {
	t.Helper()
	err := database.WithinTx(context.Background(), fixtureDB(t, s), func(tx *sql.Tx) error {
		exec := func(q string, args ...any) error { _, err := tx.Exec(q, args...); return err }
		group := NewID()
		if err := exec(`INSERT INTO billing_transaction_groups(id,workspace_id,transaction_ref) VALUES($1,$2,billing_current_transaction_ref())`, group, wid); err != nil {
			return err
		}
		oldLot := NewID()
		for i, amount := range []int64{125, 10, 20} {
			lot := NewID()
			at := now.Add(-time.Duration(i) * time.Hour)
			if i == 0 {
				lot = oldLot
				at = now.Add(-40 * 24 * time.Hour)
			}
			key := "query-grant-" + lot
			if err := exec(`INSERT INTO billing_credit_grant_lots(id,workspace_id,source_kind,source_ref,amount,available_amount) VALUES($1,$2,'grant',$3,$4,$4)`, lot, wid, key, amount); err != nil {
				return err
			}
			if err := exec(`INSERT INTO billing_ledger(id,workspace_id,business_key,kind,available_delta,reserved_delta,amount,created_at,transaction_group_id,grant_lot_id) VALUES($1,$2,$3,'grant',$4,0,$4,$5,$6,$7)`, NewID(), wid, key, amount, at, group, lot); err != nil {
				return err
			}
		}
		for i, kind := range []string{"generation", "refund"} {
			amount := int64(30)
			reserved, refund := amount, int64(0)
			if i == 1 {
				amount = 5
				reserved = 0
				refund = 5
			}
			unit, reservation, allocation, ledger := NewID(), NewID(), NewID(), NewID()
			key := "query-" + kind
			if err := exec(`INSERT INTO billing_units(id,workspace_id,business_key) VALUES($1,$2,$3)`, unit, wid, key); err != nil {
				return err
			}
			if err := exec(`INSERT INTO billing_reservations(id,workspace_id,business_key,kind,amount,billing_unit_id) VALUES($1,$2,$3,$4,$5,$6)`, reservation, wid, key, kind, amount, unit); err != nil {
				return err
			}
			if err := exec(`INSERT INTO billing_credit_allocations(id,workspace_id,grant_lot_id,reservation_id,amount) VALUES($1,$2,$3,$4,$5)`, allocation, wid, oldLot, reservation, amount); err != nil {
				return err
			}
			if err := exec(`INSERT INTO billing_ledger(id,workspace_id,business_key,kind,available_delta,reserved_delta,refund_reserved_delta,amount,transaction_group_id,billing_unit_id,reservation_id,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, ledger, wid, key, kind+"_reserve", -amount, reserved, refund, amount, group, unit, reservation, now); err != nil {
				return err
			}
			if err := exec(`INSERT INTO billing_ledger_allocations(ledger_id,workspace_id,reservation_id,allocation_id,amount) VALUES($1,$2,$3,$4,$5)`, ledger, wid, reservation, allocation, amount); err != nil {
				return err
			}
		}
		if err := exec(`UPDATE billing_credit_grant_lots SET available_amount=90 WHERE id=$1`, oldLot); err != nil {
			return err
		}
		return exec(`INSERT INTO billing_wallets(id,workspace_id,available,reserved,refund_reserved) VALUES($1,$2,120,30,5)`, NewID(), wid)
	})
	if err != nil {
		t.Fatal(err)
	}
}
