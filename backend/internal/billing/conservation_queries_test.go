package billing_test

import (
	"context"
	"database/sql"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/testutil"
	"dianying.local/backend/migrations"
)

// These cases distinguish conservation of each source from a balanced grand
// total: a GROUP BY rewrite must not allow two incorrect sources to cancel out.
func TestConservationQueriesRejectOffsettingSourceCorruption(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "source-a", 200); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"allocation-a", "allocation-b"} {
		if err := f.s.Reserve(ctx, f.session, f.wid, key, 50); err != nil {
			t.Fatal(err)
		}
		if err := f.s.Settle(ctx, f.session, f.wid, key, 10); err != nil {
			t.Fatal(err)
		}
		if err := f.s.Release(ctx, f.session, f.wid, key, 5); err != nil {
			t.Fatal(err)
		}
		if err := f.s.Refund(ctx, f.session, f.wid, key, 2); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.s.Grant(ctx, f.session, f.wid, "source-b", 100); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, query, want string }{
		{"available", `UPDATE billing_wallets SET available=available+1 WHERE workspace_id=$1`, "BILLING_WALLET_CONSERVATION"},
		{"generation bucket", `UPDATE billing_wallets SET reserved=reserved+1 WHERE workspace_id=$1`, "BILLING_WALLET_CONSERVATION"},
		{"refund bucket", `UPDATE billing_wallets SET refund_reserved=refund_reserved+1 WHERE workspace_id=$1`, "BILLING_WALLET_CONSERVATION"},
		{"lot offset", `UPDATE billing_credit_grant_lots SET available_amount=available_amount+CASE source_ref WHEN 'source-a' THEN 1 ELSE -1 END WHERE workspace_id=$1 AND source_ref IN ('source-a','source-b')`, "BILLING_SOURCE_CONSERVATION"},
		{"settled offset", `UPDATE billing_credit_allocations a SET settled_amount=settled_amount+CASE r.business_key WHEN 'allocation-a' THEN 1 ELSE -1 END FROM billing_reservations r WHERE a.reservation_id=r.id AND a.workspace_id=$1`, "BILLING_SOURCE_CONSERVATION"},
		{"released offset", `UPDATE billing_credit_allocations a SET released_amount=released_amount+CASE r.business_key WHEN 'allocation-a' THEN 1 ELSE -1 END FROM billing_reservations r WHERE a.reservation_id=r.id AND a.workspace_id=$1`, "BILLING_SOURCE_CONSERVATION"},
		{"returned offset", `UPDATE billing_credit_allocations a SET returned_amount=returned_amount+CASE r.business_key WHEN 'allocation-a' THEN 1 ELSE -1 END FROM billing_reservations r WHERE a.reservation_id=r.id AND a.workspace_id=$1`, "BILLING_SOURCE_CONSERVATION"},
		{"reservation without allocation", `INSERT INTO billing_reservations(id,workspace_id,business_key,kind,amount,billing_unit_id) SELECT md5('unallocated')::uuid,$1,'unallocated','generation',1,id FROM billing_units WHERE workspace_id=$1 LIMIT 1`, "BILLING_SOURCE_CONSERVATION"},
		{"lot without grant", `INSERT INTO billing_credit_grant_lots(id,workspace_id,source_kind,source_ref,amount,available_amount) VALUES(md5('ungranted')::uuid,$1,'grant','ungranted',1,0)`, "BILLING_SOURCE_CONSERVATION"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := f.db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			if _, err = tx.Exec(tc.query, f.wid); err != nil {
				t.Fatalf("must reach deferred check: %v", err)
			}
			if err = tx.Commit(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %s, got %v", tc.want, err)
			}
			assertSettlementWallet(t, f, 214, 70)
		})
	}
}

func TestConservationQueriesRespectDeferredImmediateAndSavepointWrites(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "timing", 100); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		statements []string
		reject     bool
	}{
		{"temporary imbalance restored", []string{`UPDATE billing_wallets SET available=99`, `UPDATE billing_wallets SET available=100`}, false},
		{"immediate detects pending corruption", []string{`UPDATE billing_wallets SET available=99`, `SET CONSTRAINTS ALL IMMEDIATE`}, true},
		{"write after immediate check", []string{`UPDATE billing_wallets SET available=available`, `SET CONSTRAINTS ALL IMMEDIATE`, `SET CONSTRAINTS ALL DEFERRED`, `UPDATE billing_wallets SET available=99`}, true},
		{"savepoint rollback", []string{`SAVEPOINT before_change`, `UPDATE billing_wallets SET available=99`, `ROLLBACK TO SAVEPOINT before_change`, `UPDATE billing_wallets SET available=available`}, false},
		{"savepoint followed by corruption", []string{`SAVEPOINT before_change`, `UPDATE billing_wallets SET available=99`, `ROLLBACK TO SAVEPOINT before_change`, `UPDATE billing_wallets SET available=98`}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx, err := f.db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			for _, statement := range tc.statements {
				if _, err = tx.Exec(statement); err != nil {
					break
				}
			}
			if err == nil {
				err = tx.Commit()
			}
			if tc.reject {
				if err == nil || !strings.Contains(err.Error(), "BILLING_WALLET_CONSERVATION") {
					t.Fatalf("corruption accepted or wrong error: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			assertSettlementWallet(t, f, 100, 0)
		})
	}
}

func TestConservationQueriesKeepWorkspaceChecksIndependent(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	if err := f.s.Grant(ctx, f.session, f.wid, "first", 100); err != nil {
		t.Fatal(err)
	}
	second, err := f.auth.WorkspaceService(f.session).CreateWorkspace(ctx, kernel.Actor{Domain: f.session.IdentityDomain, UserID: f.session.UserID}, "second", "conservation-second")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.s.Grant(ctx, f.session, second.WorkspaceID, "second", 100); err != nil {
		t.Fatal(err)
	}
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`UPDATE billing_wallets SET available=available+CASE workspace_id WHEN $1::uuid THEN 1 ELSE -1 END`, f.wid); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err == nil || !strings.Contains(err.Error(), "BILLING_WALLET_CONSERVATION") {
		t.Fatalf("cross-workspace offset accepted: %v", err)
	}
	assertSettlementWallet(t, f, 100, 0)
}

func TestConservationMigrationPreservesFactsAndRejectsEmptySources(t *testing.T) {
	ctx := context.Background()
	db := testutil.Database(t)
	old := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() > "0110_billing_repair_native_usage.sql" {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		old[entry.Name()] = &fstest.MapFile{Data: raw}
	}
	if err = database.Migrate(ctx, db, old); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, statement := range baselineSeedStatements {
		if _, err = tx.Exec(statement, 2); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	before := conservationFacts(t, db)
	if err = database.Migrate(ctx, db, migrations.Files); err != nil {
		t.Fatal(err)
	}
	if after := conservationFacts(t, db); before != after {
		t.Fatal("optimization migration changed business facts")
	}
	if err = database.Migrate(ctx, db, migrations.Files); err != nil {
		t.Fatal(err)
	}
	if after := conservationFacts(t, db); before != after {
		t.Fatal("migration replay changed business facts")
	}
	// Empty SUM groups must remain zero, not NULL, and cannot conceal a
	// fabricated source with no allocations or source ledger.
	if _, err = db.Exec(`INSERT INTO workspaces(id,name) VALUES(md5('empty-space')::uuid,'Empty'); INSERT INTO billing_wallets(id,workspace_id) VALUES(md5('empty-wallet')::uuid,md5('empty-space')::uuid)`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE billing_wallets SET available=1 WHERE workspace_id=md5('empty-space')::uuid`); err == nil || !strings.Contains(err.Error(), "BILLING_WALLET_CONSERVATION") {
		t.Fatalf("empty ledger became a wildcard: %v", err)
	}
}

func TestConservationQueriesPreserveNumericSumsAndMissingWalletFailure(t *testing.T) {
	ctx := context.Background()
	db := testutil.MigratedDatabase(t)
	if _, err := db.Exec(`INSERT INTO workspaces(id,name) VALUES(md5('missing-wallet')::uuid,'Missing')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO billing_credit_grant_lots(id,workspace_id,source_kind,source_ref,amount,available_amount) VALUES(md5('missing-wallet-lot')::uuid,md5('missing-wallet')::uuid,'grant','missing-wallet',1,1)`); err == nil || !strings.Contains(err.Error(), "BILLING_WALLET_REQUIRED") {
		t.Fatalf("missing wallet changed error: %v", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// Each stored amount fits bigint; the intentionally invalid total does not.
	// The conservation error must remain a comparison failure, not overflow.
	for _, statement := range []string{
		`INSERT INTO workspaces(id,name) VALUES(md5('numeric-space')::uuid,'Numeric')`,
		`INSERT INTO billing_wallets(id,workspace_id,available) VALUES(md5('numeric-wallet')::uuid,md5('numeric-space')::uuid,9223372036854775807)`,
		`INSERT INTO billing_transaction_groups(id,workspace_id,transaction_ref) VALUES(md5('numeric-group')::uuid,md5('numeric-space')::uuid,billing_current_transaction_ref())`,
		`INSERT INTO billing_credit_grant_lots(id,workspace_id,source_kind,source_ref,amount,available_amount) SELECT md5('numeric-lot-'||n)::uuid,md5('numeric-space')::uuid,'grant','numeric-'||n,9223372036854775807,9223372036854775807 FROM generate_series(1,2) n`,
		`INSERT INTO billing_ledger(id,workspace_id,business_key,kind,amount,available_delta,reserved_delta,transaction_group_id,grant_lot_id) SELECT md5('numeric-ledger-'||n)::uuid,md5('numeric-space')::uuid,'numeric-'||n,'grant',9223372036854775807,9223372036854775807,0,md5('numeric-group')::uuid,md5('numeric-lot-'||n)::uuid FROM generate_series(1,2) n`,
	} {
		if _, err = tx.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err == nil || !strings.Contains(err.Error(), "BILLING_WALLET_CONSERVATION") {
		t.Fatalf("numeric aggregate changed semantics: %v", err)
	}
}

func conservationFacts(t *testing.T, db *sql.DB) string {
	t.Helper()
	var out string
	err := db.QueryRow(`SELECT jsonb_build_object('wallet',(SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM billing_wallets x),'lots',(SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM billing_credit_grant_lots x),'reservations',(SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM billing_reservations x),'allocations',(SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM billing_credit_allocations x),'ledger',(SELECT jsonb_agg(to_jsonb(x) ORDER BY id) FROM billing_ledger x),'postings',(SELECT jsonb_agg(to_jsonb(x) ORDER BY ledger_id,allocation_id) FROM billing_ledger_allocations x))::text`).Scan(&out)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
