package billing

import (
	"context"
	"database/sql"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/testutil"
	"dianying.local/backend/migrations"
)

func TestUnmappedHistoricalReservationBlocksMigrationWithoutChangingBalance(t *testing.T) {
	ctx := context.Background()
	db := testutil.Database(t)
	old := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() > "0043_billing_canonical.sql" {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		old[entry.Name()] = &fstest.MapFile{Data: raw}
	}
	if err := database.Migrate(ctx, db, old); err != nil {
		t.Fatal(err)
	}
	wid := "00000000-0000-0000-0000-000000000001"
	for _, q := range []string{
		`INSERT INTO workspaces(id,name) VALUES($1,'migration fixture')`,
		`INSERT INTO billing_wallets(id,workspace_id,available,reserved) VALUES('00000000-0000-0000-0000-000000000002',$1,70,30)`,
		`INSERT INTO billing_ledger(id,workspace_id,business_key,kind,amount,available_delta,reserved_delta) VALUES('00000000-0000-0000-0000-000000000003',$1,'historical-grant','grant',100,100,0)`,
		`INSERT INTO billing_reservations(id,workspace_id,business_key,kind,amount) VALUES('00000000-0000-0000-0000-000000000004',$1,'historical-reserve','generation',30)`,
		`INSERT INTO billing_ledger(id,workspace_id,business_key,kind,amount,available_delta,reserved_delta,reservation_id) VALUES('00000000-0000-0000-0000-000000000005',$1,'historical-reserve','generation_reserve',30,-30,30,'00000000-0000-0000-0000-000000000004')`,
	} {
		if _, err := db.Exec(q, wid); err != nil {
			t.Fatal(err)
		}
	}
	err = database.Migrate(ctx, db, migrations.Files)
	if err == nil || !strings.Contains(err.Error(), "BILLING_SOURCE_MAPPING_REQUIRED") {
		t.Fatalf("unmapped historical money was accepted: %v", err)
	}
	var available, reserved int64
	if err := db.QueryRow(`SELECT available,reserved FROM billing_wallets WHERE workspace_id=$1`, wid).Scan(&available, &reserved); err != nil {
		t.Fatal(err)
	}
	if available != 70 || reserved != 30 {
		t.Fatalf("migration changed money: %d/%d", available, reserved)
	}
	var applied int
	if err := db.QueryRow(`SELECT count(*) FROM schema_migrations WHERE version>'0043_billing_canonical.sql'`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != 0 {
		t.Fatalf("failed migration committed %d steps", applied)
	}
}

func TestCorruptedRefundAllocationBlocksUpgrade(t *testing.T) {
	ctx := context.Background()
	db := testutil.Database(t)
	old := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() > "0044_billing_lots_allocations.sql" {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		old[entry.Name()] = &fstest.MapFile{Data: raw}
	}
	if err := database.Migrate(ctx, db, old); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO workspaces(id,name) VALUES('00000000-0000-0000-0000-000000000001','corrupt refund fixture')`,
		`INSERT INTO billing_wallets(id,workspace_id,available,reserved,refund_reserved) VALUES('00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000001',0,0,80)`,
		`INSERT INTO billing_credit_grant_lots(id,workspace_id,source_kind,source_ref,amount,available_amount) VALUES('00000000-0000-0000-0000-000000000003','00000000-0000-0000-0000-000000000001','grant','grant',100,0)`,
		`INSERT INTO billing_reservations(id,workspace_id,business_key,kind,amount) VALUES('00000000-0000-0000-0000-000000000004','00000000-0000-0000-0000-000000000001','refund','refund',100)`,
		`INSERT INTO billing_credit_allocations(id,workspace_id,grant_lot_id,reservation_id,amount,settled_amount) VALUES('00000000-0000-0000-0000-000000000005','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000003','00000000-0000-0000-0000-000000000004',100,40)`,
		`INSERT INTO billing_ledger(id,workspace_id,business_key,kind,amount,available_delta,reserved_delta,refund_reserved_delta) VALUES('00000000-0000-0000-0000-000000000006','00000000-0000-0000-0000-000000000001','grant','grant',100,100,0,0)`,
		`INSERT INTO billing_ledger(id,workspace_id,business_key,kind,amount,available_delta,reserved_delta,refund_reserved_delta,reservation_id) VALUES('00000000-0000-0000-0000-000000000007','00000000-0000-0000-0000-000000000001','refund','refund_reserve',100,-100,0,100,'00000000-0000-0000-0000-000000000004'),('00000000-0000-0000-0000-000000000008','00000000-0000-0000-0000-000000000001','refund:commit','refund_commit',20,0,0,-20,'00000000-0000-0000-0000-000000000004')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.Migrate(ctx, db, migrations.Files); err == nil || !strings.Contains(err.Error(), "BILLING_SOURCE_MAPPING_REQUIRED") {
		t.Fatalf("corrupt allocation accepted: %v", err)
	}
}

func migrationPrefix(t *testing.T, last string) fstest.MapFS {
	t.Helper()
	files := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() > last {
			continue
		}
		raw, err := fs.ReadFile(migrations.Files, entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = &fstest.MapFile{Data: raw}
	}
	return files
}

func TestPrototypeMoneyIsPreservedAndBlocksRebuild(t *testing.T) {
	ctx := context.Background()
	db := testutil.Database(t)
	if err := database.Migrate(ctx, db, migrationPrefix(t, "0041_storyboard_revision_history.sql")); err != nil {
		t.Fatal(err)
	}
	wid := "00000000-0000-0000-0000-000000000011"
	if _, err := db.Exec(`INSERT INTO workspaces(id,name) VALUES($1,'unmapped prototype')`, wid); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO credits_wallets(id,workspace_id,available,reserved) VALUES('00000000-0000-0000-0000-000000000012',$1,17,3)`, wid); err != nil {
		t.Fatal(err)
	}
	err := database.Migrate(ctx, db, migrations.Files)
	if err == nil || !strings.Contains(err.Error(), "BILLING_LEGACY_DATA_PRESENT") {
		t.Fatalf("unknown prototype money accepted: %v", err)
	}
	var available, reserved int64
	if err := db.QueryRow(`SELECT available,reserved FROM credits_wallets WHERE workspace_id=$1`, wid).Scan(&available, &reserved); err != nil {
		t.Fatal(err)
	}
	if available != 17 || reserved != 3 {
		t.Fatalf("prototype balance rewritten: %d/%d", available, reserved)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM schema_migrations WHERE version>='0042_billing_rebuild.sql'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("failed upgrade committed %d migrations", count)
	}
}

func TestHistoricalGroupsAreNotInventedDuringAssociationUpgrade(t *testing.T) {
	ctx := context.Background()
	db := testutil.Database(t)
	if err := database.Migrate(ctx, db, migrationPrefix(t, "0046_quote_workflow_orchestration.sql")); err != nil {
		t.Fatal(err)
	}
	wid := "00000000-0000-0000-0000-000000000021"
	for _, q := range []string{
		`INSERT INTO workspaces(id,name) VALUES($1,'historical group unknown')`,
		`INSERT INTO billing_wallets(id,workspace_id,available) VALUES('00000000-0000-0000-0000-000000000022',$1,100)`,
		`INSERT INTO billing_credit_grant_lots(id,workspace_id,source_kind,source_ref,amount,available_amount) VALUES('00000000-0000-0000-0000-000000000023',$1,'grant','historical-grant',100,100)`,
		`INSERT INTO billing_ledger(id,workspace_id,business_key,kind,amount,available_delta,reserved_delta,grant_lot_id) VALUES('00000000-0000-0000-0000-000000000024',$1,'historical-grant','grant',100,100,0,'00000000-0000-0000-0000-000000000023')`,
	} {
		if _, err := db.Exec(q, wid); err != nil {
			t.Fatal(err)
		}
	}
	err := database.Migrate(ctx, db, migrations.Files)
	if err == nil || !strings.Contains(err.Error(), "BILLING_ASSOCIATION_MAPPING_REQUIRED") {
		t.Fatalf("historical group invented: %v", err)
	}
	var amount int64
	var group sql.NullString
	if err := db.QueryRow(`SELECT amount,transaction_group_id::text FROM billing_ledger WHERE business_key='historical-grant'`).Scan(&amount, &group); err != nil {
		t.Fatal(err)
	}
	if amount != 100 || group.Valid {
		t.Fatalf("historical fact rewritten: %d %v", amount, group)
	}
}
