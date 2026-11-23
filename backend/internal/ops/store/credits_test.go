package opsstore_test

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/ops"
	opsstore "dianying.local/backend/internal/ops/store"
	"dianying.local/backend/internal/testutil"
	"dianying.local/backend/migrations"
	"github.com/pquerna/otp/totp"
)

type creditFixture struct {
	db      *sql.DB
	auth    *identity.Service
	service *ops.Service
	session identity.Session
	wid     string
	clock   *atomic.Int64
	now     func() time.Time
}

func operationalCredits(t *testing.T, sources ...fs.FS) creditFixture {
	t.Helper()
	ctx := context.Background()
	if len(sources) > 1 {
		t.Fatal("one migration source expected")
	}
	var db *sql.DB
	if len(sources) == 0 {
		db = testutil.MigratedDatabase(t)
	} else {
		db = testutil.Database(t)
		if err := database.Migrate(ctx, db, sources[0]); err != nil {
			t.Fatal(err)
		}
	}
	clock := &atomic.Int64{}
	clock.Store(time.Date(2026, 11, 14, 2, 0, 0, 0, time.UTC).Unix())
	now := func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	auth, err := identity.New(identityinfra.Configure(db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("O", 32)), MerchantOrigin: "http://localhost:4300", AdminOrigin: "http://localhost:4301", OperatorRef: "synthetic-ops-fixture", Now: now}))
	if err != nil {
		t.Fatal(err)
	}
	enrollment, err := auth.ProvisionAdmin(ctx, "credit-ops@example.test", "synthetic-credit-ops-only", []string{"credits.read", "credits.adjust"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE admin_users SET email_verified_at=$1 WHERE id=$2`, now(), enrollment.UserID); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(enrollment.URI)
	if err != nil {
		t.Fatal(err)
	}
	code, err := totp.GenerateCode(parsed.Query().Get("secret"), now())
	if err != nil {
		t.Fatal(err)
	}
	session, _, err := auth.Login(ctx, identity.Admin, "credit-ops@example.test", "synthetic-credit-ops-only", code, "synthetic-ops")
	if err != nil {
		t.Fatal(err)
	}
	clock.Add(30)
	code, err = totp.GenerateCode(parsed.Query().Get("secret"), now())
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.Reauthenticate(ctx, session, "synthetic-credit-ops-only", code); err != nil {
		t.Fatal(err)
	}
	wid := kernel.NewID()
	if _, err := db.Exec(`INSERT INTO workspaces(id,name)VALUES($1,'合成运营额度空间')`, wid); err != nil {
		t.Fatal(err)
	}
	service, err := opsstore.NewService(identityinfra.Transactions{DB: db, Identity: auth}, now)
	if err != nil {
		t.Fatal(err)
	}
	return creditFixture{db: db, auth: auth, service: service, session: session, wid: wid, clock: clock, now: now}
}
func creditCommand(f creditFixture) ops.CreditInput {
	return ops.CreditInput{WorkspaceID: f.wid, BusinessRef: "synthetic:trial-42", Kind: "trial", Credits: "300", Reason: "合成受控试用批准", EvidenceRef: "approval:fixture-42"}
}
func TestOperationalCreditsPostOnceAndRevokePermissionImmediately(t *testing.T) {
	f := operationalCredits(t)
	ctx := context.Background()
	in := creditCommand(f)
	first, err := f.service.AdjustCredits(ctx, f.session, in)
	if err != nil {
		t.Fatal(err)
	}
	again, err := f.service.AdjustCredits(ctx, f.session, in)
	if err != nil || again.ID != first.ID {
		t.Fatal("duplicate posted again", again, err)
	}
	var available, reserved, count, requests, receipts int64
	if err := f.db.QueryRow(`SELECT available,reserved,(SELECT count(*) FROM billing_ledger),(SELECT count(*) FROM ops_credit_requests),(SELECT count(*) FROM ops_credit_receipts) FROM billing_wallets WHERE workspace_id=$1`, f.wid).Scan(&available, &reserved, &count, &requests, &receipts); err != nil || available != 300 || reserved != 0 || count != 1 || requests != 1 || receipts != 1 {
		t.Fatal("ledger/request/audit mismatch", available, reserved, count, requests, receipts, err)
	}
	changed := in
	changed.Credits = "301"
	if _, err := f.service.AdjustCredits(ctx, f.session, changed); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("business changed amount", err)
	}
	if _, err := f.db.Exec(`UPDATE admin_users SET permissions='["credits.read"]' WHERE id=$1`, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.AdjustCredits(ctx, f.session, in); !errors.Is(err, identity.ErrForbidden) {
		t.Fatal("old receipt bypassed current permission", err)
	}
}
func TestOperationalCreditsReceiptFailureRollsBackOriginalBusinessAndLedger(t *testing.T) {
	f := operationalCredits(t)
	ctx := context.Background()
	in := creditCommand(f)
	if _, err := f.db.Exec(`CREATE FUNCTION fail_ops_credit_receipt()RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic ops receipt fault';END $$;CREATE TRIGGER fail_ops_credit_receipt BEFORE INSERT ON ops_credit_receipts FOR EACH ROW EXECUTE FUNCTION fail_ops_credit_receipt()`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.AdjustCredits(ctx, f.session, in); err == nil {
		t.Fatal("failed transaction returned success")
	}
	var count int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM ops_credit_requests)+(SELECT count(*) FROM ops_credit_receipts)+(SELECT count(*) FROM billing_wallets)+(SELECT count(*) FROM billing_ledger)+(SELECT count(*) FROM billing_credit_grant_lots)`).Scan(&count); err != nil || count != 0 {
		t.Fatal("audit failure left credit facts", count, err)
	}
	if _, err := f.db.Exec(`DROP FUNCTION fail_ops_credit_receipt() CASCADE`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.AdjustCredits(ctx, f.session, in); err != nil {
		t.Fatal("same failed business could not recover", err)
	}
	for _, table := range []string{"ops_credit_requests", "ops_credit_receipts"} {
		for _, query := range []string{"DELETE FROM " + table, "UPDATE " + table + " SET document='{}'::jsonb", "TRUNCATE " + table + " CASCADE"} {
			if _, err := f.db.Exec(query); err == nil {
				t.Fatal("operational audit mutation accepted", query)
			}
		}
	}
}

func TestOperationalCreditsConcurrentBusinessAndAllPositiveKindsKeepOneOriginalGrant(t *testing.T) {
	f := operationalCredits(t)
	ctx := context.Background()
	in := creditCommand(f)
	results := make(chan error, 2)
	ids := make(chan string, 2)
	for n := 0; n < 2; n++ {
		go func() { r, err := f.service.AdjustCredits(ctx, f.session, in); results <- err; ids <- r.ID }()
	}
	for n := 0; n < 2; n++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if one, two := <-ids, <-ids; one == "" || one != two {
		t.Fatal("concurrent business got distinct receipts", one, two)
	}
	for _, kind := range []string{"compensation", "adjustment"} {
		command := in
		command.BusinessRef = "synthetic:" + kind
		command.Kind, command.Credits = kind, "20"
		if _, err := f.service.AdjustCredits(ctx, f.session, command); err != nil {
			t.Fatal(kind, err)
		}
	}
	var available, count, matched int
	if err := f.db.QueryRow(`SELECT available,(SELECT count(*) FROM billing_ledger),(SELECT count(*) FROM ops_credit_receipts r JOIN billing_ledger l ON l.id=r.ledger_id AND l.workspace_id=r.workspace_id AND l.grant_lot_id=r.lot_id AND l.amount=r.credits) FROM billing_wallets WHERE workspace_id=$1`, f.wid).Scan(&available, &count, &matched); err != nil || available != 340 || count != 3 || matched != 3 {
		t.Fatal("business/ledger/lot source mismatch", available, count, matched, err)
	}
	var updatable string
	if err := f.db.QueryRow(`SELECT is_updatable FROM information_schema.views WHERE table_schema=current_schema() AND table_name='billing_operational_grant_facts'`).Scan(&updatable); err != nil || updatable != "NO" {
		t.Fatal("billing facts projection became writable", updatable, err)
	}
}

func TestOperationalCreditsRechecksStepUpAfterWalletWait(t *testing.T) {
	f := operationalCredits(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	in := creditCommand(f)
	if _, err := f.service.AdjustCredits(ctx, f.session, in); err != nil {
		t.Fatal(err)
	}
	blocker, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback()
	var pid int
	if err := blocker.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := blocker.ExecContext(ctx, `SELECT id FROM billing_wallets WHERE workspace_id=$1 FOR UPDATE`, f.wid); err != nil {
		t.Fatal(err)
	}
	in.BusinessRef = "synthetic:wait"
	result := make(chan error, 1)
	go func() { _, err := f.service.AdjustCredits(ctx, f.session, in); result <- err }()
	for {
		var waiting bool
		if err := f.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	f.clock.Add(301)
	if err := blocker.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, identity.ErrReauthentication) {
		t.Fatal("old step-up survived wallet wait", err)
	}
	var available, count, requests int
	if err := f.db.QueryRowContext(ctx, `SELECT available,(SELECT count(*) FROM billing_ledger),(SELECT count(*) FROM ops_credit_requests) FROM billing_wallets WHERE workspace_id=$1`, f.wid).Scan(&available, &count, &requests); err != nil || available != 300 || count != 1 || requests != 1 {
		t.Fatal("late rejection committed grant", available, count, requests, err)
	}
}

func TestOperationalCreditsRejectReservedNamespacePostingWithoutRequestAndAudit(t *testing.T) {
	f := operationalCredits(t)
	ctx := context.Background()
	request := kernel.NewID()
	err := database.WithinTx(ctx, f.db, func(tx *sql.Tx) error {
		_, err := billing.ApplyOperationalCreditTx(ctx, billingstore.New(tx), f.wid, request, f.now, func(context.Context, string) (billing.OperationalCreditProof, error) {
			return billing.OperationalCreditProof{RequestID: request, WorkspaceID: f.wid, Kind: "trial", Amount: 300}, nil
		})
		return err
	})
	if err == nil {
		t.Fatal("reserved operational grant committed without request and audit")
	}
	var count int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_ledger)+(SELECT count(*) FROM billing_wallets)+(SELECT count(*) FROM billing_credit_grant_lots)+(SELECT count(*) FROM ops_credit_requests)`).Scan(&count); err != nil || count != 0 {
		t.Fatal("orphan posting left credit facts", count, err)
	}
	err = database.WithinTx(ctx, f.db, func(tx *sql.Tx) error {
		in := creditCommand(f)
		r := ops.CreditRequest{ID: request, ActorID: f.session.UserID, Input: in, CreatedAt: f.now()}
		if err := opsstore.New(tx).InsertCreditRequest(ctx, r); err != nil {
			return err
		}
		_, err := billing.ApplyOperationalCreditTx(ctx, billingstore.New(tx), f.wid, request, f.now, func(context.Context, string) (billing.OperationalCreditProof, error) {
			return billing.OperationalCreditProof{RequestID: request, WorkspaceID: f.wid, Kind: "trial", Amount: 300}, nil
		})
		return err
	})
	if err == nil {
		t.Fatal("operational request posted without result audit")
	}
	legacy := billing.New(func(ctx context.Context, _ identity.Session, _ string, fn func(billing.Store) error) error {
		return database.WithinTx(ctx, f.db, func(tx *sql.Tx) error { return fn(billingstore.New(tx)) })
	}, f.now)
	for _, key := range []string{"ops-credit:" + kernel.NewID(), "ops-credit:malformed"} {
		if err := legacy.Grant(ctx, identity.Session{}, f.wid, key, 300); err == nil {
			t.Fatal("legacy grant bypassed operational source", key)
		}
	}
	if err := legacy.Grant(ctx, identity.Session{}, f.wid, "ordinary-nonops-grant", 50); err != nil {
		t.Fatal("ordinary existing grant was affected", err)
	}
	var available int
	if err := f.db.QueryRow(`SELECT available,(SELECT count(*) FROM ops_credit_requests)+(SELECT count(*) FROM ops_credit_receipts) FROM billing_wallets WHERE workspace_id=$1`, f.wid).Scan(&available, &count); err != nil || available != 50 || count != 0 {
		t.Fatal("rejected source changed history", available, count, err)
	}
}

func TestOperationalCreditsMigrationStopsOnOrphanHistoryWithoutRewriting(t *testing.T) {
	old := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() < "0077_" {
			raw, err := fs.ReadFile(migrations.Files, entry.Name())
			if err != nil {
				t.Fatal(err)
			}
			old[entry.Name()] = &fstest.MapFile{Data: raw}
		}
	}
	f := operationalCredits(t, old)
	ctx := context.Background()
	legacy := billing.New(func(ctx context.Context, _ identity.Session, _ string, fn func(billing.Store) error) error {
		return database.WithinTx(ctx, f.db, func(tx *sql.Tx) error { return fn(billingstore.New(tx)) })
	}, f.now)
	if err := legacy.Grant(ctx, identity.Session{}, f.wid, "ops-credit:"+kernel.NewID(), 300); err != nil {
		t.Fatal(err)
	}
	var before string
	if err := f.db.QueryRow(`SELECT jsonb_build_object('wallet',(SELECT to_jsonb(w) FROM billing_wallets w),'ledger',(SELECT jsonb_agg(l) FROM billing_ledger l),'lots',(SELECT jsonb_agg(g) FROM billing_credit_grant_lots g))::text`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := database.Migrate(ctx, f.db, migrations.Files); err == nil || !strings.Contains(err.Error(), "BILLING_OPS_MAPPING_REQUIRED") {
		t.Fatal("unmapped operational history migrated", err)
	}
	var after string
	var audits int
	if err := f.db.QueryRow(`SELECT jsonb_build_object('wallet',(SELECT to_jsonb(w) FROM billing_wallets w),'ledger',(SELECT jsonb_agg(l) FROM billing_ledger l),'lots',(SELECT jsonb_agg(g) FROM billing_credit_grant_lots g))::text,(SELECT count(*) FROM ops_credit_requests)+(SELECT count(*) FROM ops_credit_receipts)`).Scan(&after, &audits); err != nil || before != after || audits != 0 {
		t.Fatal("failed migration rewrote historical source or fabricated audit", audits, err)
	}
}

// A debit must preserve its original grant and must never borrow another lot's
// balance. Removing lot-scoped availability or origin verification breaks this.
func TestOperationalCreditsDebitOriginalLotOnlyAndReplayOriginalReceipt(t *testing.T) {
	f := operationalCredits(t)
	ctx := context.Background()
	grant, err := f.service.AdjustCredits(ctx, f.session, creditCommand(f))
	if err != nil {
		t.Fatal(err)
	}
	in := creditCommand(f)
	in.BusinessRef, in.Kind, in.Credits, in.SourceLotID = "synthetic:debit", "adjustment", "-60", grant.Posting.LotID
	debit, err := f.service.AdjustCredits(ctx, f.session, in)
	if err != nil {
		t.Fatal(err)
	}
	again, err := f.service.AdjustCredits(ctx, f.session, in)
	if err != nil || again.ID != debit.ID || debit.Posting.Credits != "-60" || debit.Posting.LotID != grant.Posting.LotID {
		t.Fatal("debit replay", debit, again, err)
	}
	var available, original, free, ledgers, lots, requests int64
	var kind string
	if err := f.db.QueryRow(`SELECT w.available,g.amount,g.available_amount,(SELECT count(*) FROM billing_ledger),(SELECT count(*) FROM billing_credit_grant_lots),(SELECT count(*) FROM ops_credit_requests),l.kind FROM billing_wallets w JOIN billing_credit_grant_lots g ON g.workspace_id=w.workspace_id JOIN billing_ledger l ON l.id=$2 WHERE w.workspace_id=$1 AND g.id=$3`, f.wid, debit.Posting.LedgerID, grant.Posting.LotID).Scan(&available, &original, &free, &ledgers, &lots, &requests, &kind); err != nil || available != 240 || original != 300 || free != 240 || ledgers != 2 || lots != 1 || requests != 2 || kind != "adjustment_debit" {
		t.Fatal("source conservation", available, original, free, ledgers, lots, requests, kind, err)
	}
	other := creditCommand(f)
	other.BusinessRef, other.Kind, other.Credits = "synthetic:other", "compensation", "1000"
	if _, err := f.service.AdjustCredits(ctx, f.session, other); err != nil {
		t.Fatal(err)
	}
	in.BusinessRef, in.Credits = "synthetic:too-much", "-241"
	if _, err := f.service.AdjustCredits(ctx, f.session, in); !errors.Is(err, billing.ErrInsufficientCredits) {
		t.Fatal("borrowed other lot", err)
	}
	in.BusinessRef, in.Credits, in.SourceLotID = "synthetic:unknown", "-1", kernel.NewID()
	if _, err := f.service.AdjustCredits(ctx, f.session, in); !errors.Is(err, ops.ErrCreditSourceUnavailable) {
		t.Fatal("unknown origin accepted", err)
	}
	if err := f.db.QueryRow(`SELECT available,(SELECT count(*) FROM ops_credit_requests) FROM billing_wallets WHERE workspace_id=$1`, f.wid).Scan(&available, &requests); err != nil || available != 1240 || requests != 3 {
		t.Fatal("rejected debit left facts", available, requests, err)
	}
}

func TestOperationalCreditsDebitReceiptFailureRestoresOriginalAvailability(t *testing.T) {
	f := operationalCredits(t)
	ctx := context.Background()
	grant, err := f.service.AdjustCredits(ctx, f.session, creditCommand(f))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`CREATE FUNCTION fail_ops_debit_receipt()RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.credits<0 THEN RAISE EXCEPTION 'synthetic debit audit fault'; END IF; RETURN NEW; END $$;CREATE TRIGGER fail_ops_debit_receipt BEFORE INSERT ON ops_credit_receipts FOR EACH ROW EXECUTE FUNCTION fail_ops_debit_receipt()`); err != nil {
		t.Fatal(err)
	}
	in := creditCommand(f)
	in.BusinessRef, in.Kind, in.Credits, in.SourceLotID = "synthetic:debit-fault", "adjustment", "-60", grant.Posting.LotID
	if _, err := f.service.AdjustCredits(ctx, f.session, in); err == nil {
		t.Fatal("debit survived failed audit")
	}
	var wallet, free, count int
	if err := f.db.QueryRow(`SELECT w.available,g.available_amount,(SELECT count(*) FROM billing_ledger)+(SELECT count(*) FROM ops_credit_requests)+(SELECT count(*) FROM ops_credit_receipts) FROM billing_wallets w JOIN billing_credit_grant_lots g ON g.workspace_id=w.workspace_id WHERE w.workspace_id=$1`, f.wid).Scan(&wallet, &free, &count); err != nil || wallet != 300 || free != 300 || count != 3 {
		t.Fatal("failed debit changed source", wallet, free, count, err)
	}
	if _, err := f.db.Exec(`DROP FUNCTION fail_ops_debit_receipt() CASCADE`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.AdjustCredits(ctx, f.session, in); err != nil {
		t.Fatal("same failed business could not recover", err)
	}
}

func creditBilling(f creditFixture) *billing.Service {
	return billing.New(func(ctx context.Context, _ identity.Session, wid string, fn func(billing.Store) error) error {
		return database.WithinTx(ctx, f.db, func(tx *sql.Tx) error { return fn(billingstore.New(tx)) })
	}, f.now).WithLegacyTransactions(billing.LegacyTransactions{Generation: func(ctx context.Context, _ identity.Session, _ string, fn func(billing.GenerationSettlementStore) error) error {
		return database.WithinTx(ctx, f.db, func(tx *sql.Tx) error { return fn(billingstore.New(tx)) })
	}})
}

func TestOperationalCreditsDebitPreservesReservationsConsumptionAndRefundFreeze(t *testing.T) {
	f := operationalCredits(t)
	ctx := context.Background()
	money := creditBilling(f)
	grant, err := f.service.AdjustCredits(ctx, f.session, creditCommand(f))
	if err != nil {
		t.Fatal(err)
	}
	if err := money.Reserve(ctx, identity.Session{}, f.wid, "synthetic:generation", 100); err != nil {
		t.Fatal(err)
	}
	if err := money.Settle(ctx, identity.Session{}, f.wid, "synthetic:generation", 40); err != nil {
		t.Fatal(err)
	}
	if err := money.ReserveRefund(ctx, identity.Session{}, f.wid, "synthetic:refund-freeze", 50); err != nil {
		t.Fatal(err)
	}
	var before string
	if err := f.db.QueryRow(`SELECT jsonb_build_object('reservations',(SELECT jsonb_agg(r ORDER BY id) FROM billing_reservations r),'allocations',(SELECT jsonb_agg(a ORDER BY id) FROM billing_credit_allocations a))::text`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	in := creditCommand(f)
	in.BusinessRef, in.Kind, in.Credits, in.SourceLotID = "synthetic:debit-free-only", "adjustment", "-151", grant.Posting.LotID
	if _, err := f.service.AdjustCredits(ctx, f.session, in); !errors.Is(err, billing.ErrInsufficientCredits) {
		t.Fatal("debit spent reserved or consumed credits", err)
	}
	in.Credits = "-150"
	if _, err := f.service.AdjustCredits(ctx, f.session, in); err != nil {
		t.Fatal(err)
	}
	var after string
	var available, reserved, frozen, source, original int
	if err := f.db.QueryRow(`SELECT jsonb_build_object('reservations',(SELECT jsonb_agg(r ORDER BY id) FROM billing_reservations r),'allocations',(SELECT jsonb_agg(a ORDER BY id) FROM billing_credit_allocations a))::text`).Scan(&after); err != nil || after != before {
		t.Fatal("debit changed allocation facts", err)
	}
	if err := f.db.QueryRow(`SELECT w.available,w.reserved,w.refund_reserved,g.available_amount,g.amount FROM billing_wallets w JOIN billing_credit_grant_lots g ON g.workspace_id=w.workspace_id WHERE w.workspace_id=$1`, f.wid).Scan(&available, &reserved, &frozen, &source, &original); err != nil || available != 0 || reserved != 60 || frozen != 50 || source != 0 || original != 300 {
		t.Fatal("debit conservation", available, reserved, frozen, source, original, err)
	}
	if err := money.Release(ctx, identity.Session{}, f.wid, "synthetic:generation", 60); err != nil {
		t.Fatal("release after debit", err)
	}
	if err := money.ReleaseRefund(ctx, identity.Session{}, f.wid, "synthetic:refund-freeze", 50); err != nil {
		t.Fatal("unfreeze after debit", err)
	}
	if err := f.db.QueryRow(`SELECT available FROM billing_wallets WHERE workspace_id=$1`, f.wid).Scan(&available); err != nil || available != 110 {
		t.Fatal("source release after debit", available, err)
	}
}

func TestOperationalCreditsDebitAndGenerationCompeteForOneFreeSource(t *testing.T) {
	f := operationalCredits(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	grant, err := f.service.AdjustCredits(ctx, f.session, creditCommand(f))
	if err != nil {
		t.Fatal(err)
	}
	in := creditCommand(f)
	in.BusinessRef, in.Kind, in.Credits, in.SourceLotID = "synthetic:race-debit", "adjustment", "-200", grant.Posting.LotID
	results := make(chan error, 2)
	start := make(chan struct{})
	go func() { <-start; _, err := f.service.AdjustCredits(ctx, f.session, in); results <- err }()
	go func() {
		<-start
		results <- creditBilling(f).Reserve(ctx, identity.Session{}, f.wid, "synthetic:race-generation", 200)
	}()
	close(start)
	success, insufficient := 0, 0
	for i := 0; i < 2; i++ {
		err := <-results
		if err == nil {
			success++
		} else if errors.Is(err, billing.ErrInsufficientCredits) {
			insufficient++
		} else {
			t.Fatal(err)
		}
	}
	var available, free, reserved, debited int
	if err := f.db.QueryRow(`SELECT w.available,g.available_amount,w.reserved,(SELECT COALESCE(sum(amount),0) FROM billing_ledger WHERE kind='adjustment_debit') FROM billing_wallets w JOIN billing_credit_grant_lots g ON g.workspace_id=w.workspace_id WHERE w.workspace_id=$1`, f.wid).Scan(&available, &free, &reserved, &debited); err != nil || success != 1 || insufficient != 1 || available != 100 || free != 100 || reserved+debited != 200 {
		t.Fatal("race spent source twice", success, insufficient, available, free, reserved, debited, err)
	}
}

func TestOperationalCreditsDebitRejectsUnverifiedAndOtherWorkspaceSources(t *testing.T) {
	f := operationalCredits(t)
	ctx := context.Background()
	if err := creditBilling(f).Grant(ctx, identity.Session{}, f.wid, "synthetic:unclassified-source", 500); err != nil {
		t.Fatal(err)
	}
	var unknown string
	if err := f.db.QueryRow(`SELECT id FROM billing_credit_grant_lots WHERE workspace_id=$1`, f.wid).Scan(&unknown); err != nil {
		t.Fatal(err)
	}
	in := creditCommand(f)
	in.BusinessRef, in.Kind, in.Credits, in.SourceLotID = "synthetic:unverified-debit", "adjustment", "-1", unknown
	if _, err := f.service.AdjustCredits(ctx, f.session, in); !errors.Is(err, ops.ErrCreditSourceUnavailable) {
		t.Fatal("lot label proved free origin", err)
	}
	grant, err := f.service.AdjustCredits(ctx, f.session, creditCommand(f))
	if err != nil {
		t.Fatal(err)
	}
	other := kernel.NewID()
	if _, err := f.db.Exec(`INSERT INTO workspaces(id,name)VALUES($1,'合成其他空间')`, other); err != nil {
		t.Fatal(err)
	}
	in.WorkspaceID, in.SourceLotID, in.BusinessRef = other, grant.Posting.LotID, "synthetic:cross-space-debit"
	if _, err := f.service.AdjustCredits(ctx, f.session, in); !errors.Is(err, ops.ErrCreditSourceUnavailable) {
		t.Fatal("cross-space source accepted", err)
	}
}

func TestOperationalCreditsQueriesReadOriginalReceiptsAndFreeSourceAmounts(t *testing.T) {
	f := operationalCredits(t)
	ctx := context.Background()
	original, err := f.service.AdjustCredits(ctx, f.session, creditCommand(f))
	if err != nil {
		t.Fatal(err)
	}
	in := creditCommand(f)
	in.BusinessRef, in.Kind, in.Credits = "synthetic:query-comp", "compensation", "40"
	if _, err := f.service.AdjustCredits(ctx, f.session, in); err != nil {
		t.Fatal(err)
	}
	in.BusinessRef, in.Kind, in.Credits, in.SourceLotID = "synthetic:query-debit", "adjustment", "-60", original.Posting.LotID
	if _, err := f.service.AdjustCredits(ctx, f.session, in); err != nil {
		t.Fatal(err)
	}
	q := opsstore.NewCreditQueries(identityinfra.Transactions{DB: f.db, Identity: f.auth}, f.session, f.now)
	seen := map[string]bool{}
	cursor := ""
	for {
		page, err := q.ListHistory(ctx, f.wid, cursor, 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page.Items {
			if seen[r.ID] {
				t.Fatal("duplicate page receipt")
			}
			seen[r.ID] = true
		}
		if page.PageInfo.NextCursor == nil {
			break
		}
		cursor = *page.PageInfo.NextCursor
	}
	if len(seen) != 3 || !seen[original.ID] {
		t.Fatal("history lost original receipts", seen)
	}
	sources, err := q.ListSources(ctx, f.wid, "", 20)
	if err != nil || len(sources.Items) != 2 {
		t.Fatal(sources, err)
	}
	found := false
	for _, s := range sources.Items {
		if s.Receipt.ID == original.ID {
			found = true
			if s.AvailableCredits != "240" || s.Receipt.Posting.Credits != "300" {
				t.Fatal("current free amount replaced original grant", s)
			}
		}
	}
	if !found {
		t.Fatal("missing original source")
	}
	if _, err := f.db.Exec(`UPDATE admin_users SET permissions='["credits.adjust"]' WHERE id=$1`, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := q.ListHistory(ctx, f.wid, "", 20); !errors.Is(err, identity.ErrForbidden) {
		t.Fatal("read ignored current permission", err)
	}
}
