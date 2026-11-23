package assets

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"

	assetmerchant "dianying.local/backend/internal/assets/store/merchant"

	"dianying.local/backend/internal/identity"
)

func adoptionFixture(t *testing.T) (uploadFixture, ProfileAdoptionInput) {
	t.Helper()
	f := fixture(t)
	ctx := context.Background()
	p, err := f.s.CreateProfile(ctx, f.session, f.wid, "product", "事务测试商品")
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.s.CreateProfileVersion(ctx, f.session, f.wid, p.ID, []byte(`{"name":"事务测试商品"}`))
	if err != nil {
		t.Fatal(err)
	}
	project, err := f.s.CreateProfileProject(ctx, f.session, f.wid, "事务测试项目", "transaction-project")
	if err != nil {
		t.Fatal(err)
	}
	return f, ProfileAdoptionInput{ProjectRef: project.ID, ProfileID: p.ID, ProfileVersionID: v.ID, ExpectedProjectRevision: "0", ConfirmChanges: true}
}

func TestCreationRevisionFailureRollsBackSnapshotReceiptAndAudit(t *testing.T) {
	f, in := adoptionFixture(t)
	ctx := context.Background()
	if _, err := f.db.Exec(`CREATE FUNCTION reject_project_revision() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'injected revision failure'; END $$;
CREATE TRIGGER reject_revision BEFORE UPDATE ON projects FOR EACH ROW EXECUTE FUNCTION reject_project_revision()`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.AdoptProfileVersion(ctx, f.session, f.wid, in, "atomic-adoption"); err == nil {
		t.Fatal("injected revision failure accepted")
	}
	for _, query := range []string{
		`SELECT count(*) FROM asset_project_snapshots`,
		`SELECT count(*) FROM asset_project_selections`,
		`SELECT count(*) FROM asset_profile_write_receipts WHERE operation='profile.adopt'`,
		`SELECT count(*) FROM identity_audit WHERE action='profile_adopted'`,
	} {
		var count int
		if err := f.db.QueryRow(query).Scan(&count); err != nil || count != 0 {
			t.Fatalf("failed adoption left facts: %s count=%d err=%v", query, count, err)
		}
	}
	if _, err := f.db.Exec(`DROP TRIGGER reject_revision ON projects`); err != nil {
		t.Fatal(err)
	}
	snap, err := f.s.AdoptProfileVersion(ctx, f.session, f.wid, in, "atomic-adoption")
	if err != nil || snap.ProjectRevision != "1" {
		t.Fatal("same-key recovery failed", snap, err)
	}
	again, err := f.s.AdoptProfileVersion(ctx, f.session, f.wid, in, "atomic-adoption")
	if err != nil || again.ID != snap.ID {
		t.Fatal("receipt replay changed snapshot", again, err)
	}
	project, err := f.s.GetProfileProject(ctx, f.session, f.wid, in.ProjectRef)
	if err != nil || project.Revision != "1" {
		t.Fatal("receipt replay advanced project revision", project, err)
	}
}

func TestConcurrentAdoptionHasOneSnapshotAndRevisionWinner(t *testing.T) {
	f, in := adoptionFixture(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	start := make(chan struct{})
	for _, key := range []string{"race-a", "race-b"} {
		wg.Add(1)
		go func(key string) {
			defer wg.Done()
			<-start
			_, err := f.s.AdoptProfileVersion(ctx, f.session, f.wid, in, key)
			errs <- err
		}(key)
	}
	close(start)
	wg.Wait()
	close(errs)
	passed, conflict := 0, 0
	for err := range errs {
		if err == nil {
			passed++
		} else if errors.Is(err, identity.ErrConflict) {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	if passed != 1 || conflict != 1 {
		t.Fatalf("adoption winners=%d conflicts=%d", passed, conflict)
	}
	var revision, count int
	if err := f.db.QueryRow(`SELECT revision,(SELECT count(*) FROM asset_project_snapshots) FROM projects WHERE id=$1`, in.ProjectRef).Scan(&revision, &count); err != nil || revision != 1 || count != 1 {
		t.Fatal("concurrent adoption duplicated facts", revision, count, err)
	}
}

func TestAssetsProjectQueriesRequireExplicitDomainAssembly(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	s := f.s.WithConfig(assetConfig(f.auth, f.transactions, nil))
	if _, err := s.CreateProfileProject(ctx, f.session, f.wid, "missing assembly", "missing"); !errors.Is(err, ErrUnavailable) {
		t.Fatal("missing project service accepted", err)
	}
	if _, err := s.ListProfileProjects(ctx, f.session, f.wid, "", "", 10); !errors.Is(err, ErrUnavailable) {
		t.Fatal("missing project query accepted", err)
	}
	// A read-only project query remains in the caller's original authorized tx.
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		_, err := s.projectRevision(ctx, assetmerchant.New(tx, nil), f.wid, identity.NewID(), false)
		return err
	}); !errors.Is(err, ErrUnavailable) {
		t.Fatal("missing interface fell back to direct SQL", err)
	}
}
