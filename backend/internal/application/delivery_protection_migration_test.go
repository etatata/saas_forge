package application

import (
	"context"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/migrations"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

func beforeDeliveryProtection(t *testing.T) fs.FS {
	return deliveryMigrationsBefore(t, "0066_")
}

func deliveryMigrationsBefore(t *testing.T, cutoff string) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	entries, e := fs.ReadDir(migrations.Files, ".")
	if e != nil {
		t.Fatal(e)
	}
	for _, entry := range entries {
		if entry.Name() >= cutoff {
			continue
		}
		b, e := fs.ReadFile(migrations.Files, entry.Name())
		if e != nil {
			t.Fatal(e)
		}
		out[entry.Name()] = &fstest.MapFile{Data: b}
	}
	return out
}

func TestExactDeliveryIncrementMigrationKeepsOpenBaseProtection(t *testing.T) {
	f, quote, _, _ := confirmationFixture(t, deliveryMigrationsBefore(t, "0117_"))
	d := deliveryFixtureForGraph(t, f, prepareDeliveryFixtureGraph(t, f, quote))
	before, err := d.protect(kernel.NewID())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := database.Migrate(ctx, d.f.db, migrations.Files); err != nil {
		t.Fatal(err)
	}
	after, err := d.protect(before.OriginalActionID)
	if err != nil || after.ID != before.ID || !after.Deadline.Equal(before.Deadline) || after.ReservationID != before.ReservationID {
		t.Fatal("migration changed the active receipt", after, err)
	}
	if err := d.within(func(store billing.DeliveryProtectionStore) error {
		receipt, err := d.f.service.billing.ReconcileDeliveryTx(ctx, store, d.f.wid, d.fact.ProofID, d.fees)
		if err == nil && (receipt.ActionID != before.OriginalActionID || receipt.Charged != before.Expected.Charged || len(receipt.GrantPostings) != 0) {
			t.Fatal("old single-reservation protection consumed a different allocation", receipt)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
func TestExactDeliveryMigrationRefusesUnmappedOpenHistory(t *testing.T) {
	f := admissionFixtureFor(t, beforeDeliveryProtection(t))
	id := kernel.NewID()
	if _, e := f.db.Exec(`INSERT INTO billing_delivery_protections(id,workspace_id,business_key,amount) VALUES($1,$2,'unmapped-historical',7)`, id, f.wid); e != nil {
		t.Fatal(e)
	}
	e := database.Migrate(context.Background(), f.db, migrations.Files)
	if e == nil || !strings.Contains(e.Error(), "BILLING_DELIVERY_MAPPING_REQUIRED") {
		t.Fatal("unmapped history upgraded", e)
	}
	var status string
	var amount int64
	if e = f.db.QueryRow(`SELECT status,amount FROM billing_delivery_protections WHERE id=$1`, id).Scan(&status, &amount); e != nil || status != "open" || amount != 7 {
		t.Fatal("history changed", status, amount, e)
	}
}
func TestExactDeliveryMigrationPreservesClosedHistoryAndRetiresWrites(t *testing.T) {
	f := admissionFixtureFor(t, beforeDeliveryProtection(t))
	id := kernel.NewID()
	if _, e := f.db.Exec(`INSERT INTO billing_delivery_protections(id,workspace_id,business_key,amount,status) VALUES($1,$2,'closed-historical',7,'closed')`, id, f.wid); e != nil {
		t.Fatal(e)
	}
	if e := database.Migrate(context.Background(), f.db, migrations.Files); e != nil {
		t.Fatal(e)
	}
	var amount int64
	if e := f.db.QueryRow(`SELECT amount FROM billing_delivery_protections WHERE id=$1`, id).Scan(&amount); e != nil || amount != 7 {
		t.Fatal(amount, e)
	}
	if _, e := f.db.Exec(`INSERT INTO billing_delivery_protections(id,workspace_id,business_key,amount) VALUES($1,$2,'new-broad',8)`, kernel.NewID(), f.wid); e == nil {
		t.Fatal("retired broad write accepted")
	}
}
