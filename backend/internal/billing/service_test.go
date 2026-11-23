package billing_test

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/testutil"
	"errors"
	"golang.org/x/crypto/bcrypt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type billingFixture struct {
	auth         *identity.Service
	transactions identityinfra.Transactions
	now          func() time.Time
	clock        *atomic.Int64
	s            *billing.Service
	db           *sql.DB
	session      identity.Session
	wid          string
}

func fixture(t *testing.T) billingFixture {
	t.Helper()
	ctx := context.Background()
	db := testutil.MigratedDatabase(t)
	clock := &atomic.Int64{}
	clock.Store(time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC).Unix())
	now := func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	auth, err := identity.New(identityinfra.Configure(db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("B", 32)), MerchantOrigin: "http://localhost:4300", AdminOrigin: "http://localhost:4301", Now: now}))
	if err != nil {
		t.Fatal(err)
	}
	transactions := identityinfra.Transactions{DB: db, Identity: auth}

	hash, err := bcrypt.GenerateFromPassword([]byte("billing-fixture-only"), 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) VALUES($1,'billing@example.test',$2,$3)`, identity.NewID(), string(hash), now()); err != nil {
		t.Fatal(err)
	}
	session, _, err := auth.Login(ctx, identity.Merchant, "billing@example.test", "billing-fixture-only", "", "billing")
	if err != nil {
		t.Fatal(err)
	}
	w, err := auth.WorkspaceService(session).EnsureWorkspace(ctx, kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
	if err != nil {
		t.Fatal(err)
	}
	return billingFixture{clock: clock, auth: auth, transactions: transactions, now: now, s: billingstore.NewService(transactions, now), db: db, session: session, wid: w.ID}
}
func TestLedgerActionsBindReceiptToAmountAndKind(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Grant(ctx, f.session, f.wid, "grant", 101); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("changed grant accepted: %v", err)
	}
	if err := f.s.Reserve(ctx, f.session, f.wid, "reserve", 60); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Grant(ctx, f.session, f.wid, "reserve", 60); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("cross kind replay: %v", err)
	}
	if err := f.s.Settle(ctx, f.session, f.wid, "reserve", 40); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Settle(ctx, f.session, f.wid, "reserve", 41); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("changed settle accepted: %v", err)
	}
	if err := f.s.Release(ctx, f.session, f.wid, "reserve", 20); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Release(ctx, f.session, f.wid, "reserve", 19); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("changed release accepted: %v", err)
	}
}
func TestLedgerFactsHaveEnforcedAssociationsAndAreAppendOnly(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	for i, amount := range []int64{40, 60} {
		key := []string{"grant-a", "grant-b"}[i]
		if err := f.s.Grant(ctx, f.session, f.wid, key, amount); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.s.Reserve(ctx, f.session, f.wid, "reserve", 70); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Settle(ctx, f.session, f.wid, "reserve", 50); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Release(ctx, f.session, f.wid, "reserve", 20); err != nil {
		t.Fatal(err)
	}
	var missing int
	if err := f.db.QueryRow(`SELECT count(*) FROM billing_ledger WHERE transaction_group_id IS NULL OR (reservation_id IS NOT NULL AND billing_unit_id IS NULL)`).Scan(&missing); err != nil {
		t.Fatal(err)
	}
	if missing != 0 {
		t.Fatalf("%d ledger events have no enforced group/unit association", missing)
	}
	if _, err := f.db.Exec(`UPDATE billing_ledger SET amount=amount WHERE workspace_id=$1`, f.wid); err == nil {
		t.Fatal("ledger update accepted")
	}
	if _, err := f.db.Exec(`DELETE FROM billing_ledger WHERE workspace_id=$1`, f.wid); err == nil {
		t.Fatal("ledger delete accepted")
	}
	var mismatch int
	if err := f.db.QueryRow(`SELECT count(*) FROM billing_ledger l WHERE reservation_id IS NOT NULL AND amount<>(SELECT COALESCE(sum(p.amount),0) FROM billing_ledger_allocations p WHERE p.ledger_id=l.id)`).Scan(&mismatch); err != nil {
		t.Fatal(err)
	}
	if mismatch != 0 {
		t.Fatal("ledger source allocations do not conserve event amount")
	}
}

func TestDatabaseRejectsUnbalancedOrForeignLedgerFacts(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Reserve(ctx, f.session, f.wid, "reserve", 50); err != nil {
		t.Fatal(err)
	}
	var group, reservation, unit string
	if err := f.db.QueryRow(`SELECT transaction_group_id::text,reservation_id::text,billing_unit_id::text FROM billing_ledger WHERE kind='generation_reserve'`).Scan(&group, &reservation, &unit); err != nil {
		t.Fatal(err)
	}
	for name, query := range map[string]string{
		"missing allocation": `INSERT INTO billing_ledger(id,workspace_id,business_key,kind,amount,available_delta,reserved_delta,transaction_group_id,reservation_id,billing_unit_id) VALUES($1,$2,'uncovered','generation_settle',1,0,-1,$3,$4,$5)`,
		"wrong bucket":       `INSERT INTO billing_ledger(id,workspace_id,business_key,kind,amount,available_delta,reserved_delta,refund_reserved_delta,transaction_group_id,reservation_id,billing_unit_id) VALUES($1,$2,'wrong-bucket','refund_release',1,1,-1,0,$3,$4,$5)`,
		"wrong unit":         `INSERT INTO billing_ledger(id,workspace_id,business_key,kind,amount,available_delta,reserved_delta,transaction_group_id,reservation_id,billing_unit_id) VALUES($1,$2,'wrong-unit','generation_settle',1,0,-1,$3,$4,CASE WHEN $5::uuid IS NOT NULL THEN '00000000-0000-0000-0000-000000000001'::uuid END)`,
	} {
		t.Run(name, func(t *testing.T) {
			tx, err := f.db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			var currentGroup string
			if err := tx.QueryRow(`INSERT INTO billing_transaction_groups(id,workspace_id,transaction_ref) VALUES($1,$2,billing_current_transaction_ref()) RETURNING id::text`, identity.NewID(), f.wid).Scan(&currentGroup); err != nil {
				t.Fatal(err)
			}
			if _, err = tx.Exec(query, identity.NewID(), f.wid, currentGroup, reservation, unit); err == nil {
				err = tx.Commit()
			}
			if err == nil {
				t.Fatal("database accepted invalid ledger fact")
			}
		})
	}
	var fact string
	if err := f.db.QueryRow(`SELECT id::text FROM billing_ledger WHERE kind='generation_reserve'`).Scan(&fact); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`DELETE FROM billing_ledger_allocations WHERE ledger_id=$1`, fact); err == nil {
		t.Fatal("allocation history deletion accepted")
	}
}

func TestLedgerRebuildMatchesWalletAndSourceConservation(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "grant", 1000); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Reserve(ctx, f.session, f.wid, "generation", 120); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Settle(ctx, f.session, f.wid, "generation", 90); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Release(ctx, f.session, f.wid, "generation", 30); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReserveRefund(ctx, f.session, f.wid, "refund", 40); err != nil {
		t.Fatal(err)
	}
	rows, err := f.db.Query(`SELECT kind,amount,available_delta,reserved_delta,refund_reserved_delta FROM billing_ledger ORDER BY sequence`)
	if err != nil {
		t.Fatal(err)
	}
	var events []billing.LedgerEvent
	for rows.Next() {
		var e billing.LedgerEvent
		if err := rows.Scan(&e.Kind, &e.Amount, &e.AvailableDelta, &e.ReservedDelta, &e.RefundReservedDelta); err != nil {
			t.Fatal(err)
		}
		events = append(events, e)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		t.Fatal(err)
	}
	rebuilt, err := billing.RebuildLedger(events)
	if err != nil {
		t.Fatal(err)
	}
	wallet, err := f.s.GetBalance(ctx, f.session, f.wid)
	if err != nil {
		t.Fatal(err)
	}
	if rebuilt != wallet || wallet.Available != 870 || wallet.Reserved != 0 || wallet.RefundReserved != 40 {
		t.Fatalf("rebuild=%+v wallet=%+v", rebuilt, wallet)
	}
	var source int64
	if err := f.db.QueryRow(`SELECT sum(available_amount) FROM billing_credit_grant_lots WHERE workspace_id=$1`, f.wid).Scan(&source); err != nil {
		t.Fatal(err)
	}
	if source != wallet.Available {
		t.Fatalf("source available=%d wallet=%+v", source, wallet)
	}
}

func TestBillingFactsCannotBeDetachedOrReclassified(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.s.ReserveRefund(ctx, f.session, f.wid, "refund", 20); err != nil {
		t.Fatal(err)
	}
	if err := f.s.CommitRefund(ctx, f.session, f.wid, "refund", 20); err != nil {
		t.Fatal(err)
	}
	for name, query := range map[string]string{
		"wallet deletion":   `DELETE FROM billing_wallets WHERE workspace_id=$1`,
		"reservation kind":  `UPDATE billing_reservations SET kind='generation' WHERE workspace_id=$1`,
		"group transaction": `UPDATE billing_transaction_groups SET transaction_ref='rewritten' WHERE id=(SELECT id FROM billing_transaction_groups WHERE workspace_id=$1 LIMIT 1)`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := f.db.Exec(query, f.wid); err == nil {
				t.Fatalf("accepted %s", name)
			}
		})
	}
}

func TestAllocationSourceCannotBeReassignedAfterPosting(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "grant-a", 40); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Grant(ctx, f.session, f.wid, "grant-b", 60); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Reserve(ctx, f.session, f.wid, "reserve", 30); err != nil {
		t.Fatal(err)
	}
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	_, err = tx.Exec(`UPDATE billing_credit_allocations SET grant_lot_id=(SELECT id FROM billing_credit_grant_lots WHERE source_ref='grant-b') WHERE workspace_id=$1`, f.wid)
	if err == nil {
		_, err = tx.Exec(`UPDATE billing_credit_grant_lots SET available_amount=CASE source_ref WHEN 'grant-a' THEN 40 ELSE 30 END WHERE workspace_id=$1`, f.wid)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err == nil {
		t.Fatal("historical allocation source changed while all amounts conserved")
	}
}

func TestReservationReceiptsRejectOppositeKindAndOtherWorkspace(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "grant", 100); err != nil {
		t.Fatal(err)
	}
	for name, reserve := range map[string]func(context.Context, identity.Session, string, string, int64) error{"generation": f.s.Reserve, "refund": f.s.ReserveRefund} {
		t.Run(name, func(t *testing.T) {
			if err := reserve(ctx, f.session, f.wid, "grant", 100); !errors.Is(err, identity.ErrConflict) {
				t.Fatalf("grant reused as reservation: %v", err)
			}
		})
	}
	w, err := f.auth.WorkspaceService(f.session).CreateWorkspace(ctx, kernel.Actor{Domain: f.session.IdentityDomain, UserID: f.session.UserID}, "second space", "billing-second")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.Grant(ctx, f.session, w.WorkspaceID, "second-grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Reserve(ctx, f.session, f.wid, "global-reserve", 20); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Reserve(ctx, f.session, w.WorkspaceID, "global-reserve", 20); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("other workspace replay: %v", err)
	}
	if err := f.s.ReserveRefund(ctx, f.session, w.WorkspaceID, "global-reserve", 20); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("other workspace/kind replay: %v", err)
	}
}

func TestTransactionGroupIsSharedAndCannotBeReusedByLaterTransaction(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		if err := f.s.ReserveTx(ctx, billingstore.New(tx), f.wid, "first", 10); err != nil {
			return err
		}
		return f.s.ReserveTx(ctx, billingstore.New(tx), f.wid, "second", 20)
	}); err != nil {
		t.Fatal(err)
	}
	var groups int
	if err := f.db.QueryRow(`SELECT count(DISTINCT transaction_group_id) FROM billing_ledger WHERE kind='generation_reserve'`).Scan(&groups); err != nil {
		t.Fatal(err)
	}
	if groups != 1 {
		t.Fatalf("one transaction split into %d groups", groups)
	}
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	_, err = tx.Exec(`INSERT INTO billing_ledger(id,workspace_id,business_key,kind,amount,available_delta,reserved_delta,transaction_group_id,grant_lot_id) SELECT $1,workspace_id,'forged-group','grant',amount,available_delta,0,transaction_group_id,grant_lot_id FROM billing_ledger WHERE kind='grant'`, identity.NewID())
	if err == nil || !strings.Contains(err.Error(), "BILLING_TRANSACTION_GROUP_MISMATCH") {
		t.Fatalf("old transaction group not rejected at insertion: %v", err)
	}
}

func TestCompletedReleaseReplayRemainsReadOnly(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "grant", 100); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Reserve(ctx, f.session, f.wid, "generation", 50); err != nil {
		t.Fatal(err)
	}
	if err := f.s.Release(ctx, f.session, f.wid, "generation", 50); err != nil {
		t.Fatal(err)
	}

	if err := f.s.Release(ctx, f.session, f.wid, "generation", 50); err != nil {
		t.Fatalf("committed receipt changed by a later gate: %v", err)
	}
}
