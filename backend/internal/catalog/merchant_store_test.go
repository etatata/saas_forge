package catalog

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/catalog/facts"
	catalogmerchantstore "dianying.local/backend/internal/catalog/store/merchant"
	"dianying.local/backend/internal/identity"
)

func TestMerchantCatalogTransactionsRevalidateAndRollback(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	actor, err := catalogtest.Admin(ctx, f.db, "merchant-catalog@example.test")
	if err != nil {
		t.Fatal(err)
	}
	skill, err := catalogtest.PublishSkill(ctx, f.db, actor, "merchant_catalog", "营销目录")
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := catalogtest.PublishTemplate(ctx, f.db, actor, "merchant_template", skill.SkillID, skill.VersionID)
	if err != nil {
		t.Fatal(err)
	}
	merchant, wid := f.merchant("catalog-owner@example.test")
	other, otherWid := f.merchant("catalog-other@example.test")
	for _, attempt := range []func() error{
		func() error { return f.svc.FavoriteTemplate(ctx, merchant, otherWid, tpl.TemplateID) },
		func() error { _, e := f.svc.UseTemplate(ctx, other, wid, tpl.TemplateID, "template"); return e },
		func() error { _, e := f.svc.PublishedSkill(ctx, other, wid, skill.SkillID); return e },
	} {
		if e := attempt(); !errors.Is(e, identity.ErrNotFound) {
			t.Fatalf("cross workspace must be hidden: %v", e)
		}
	}
	if err = f.transactions.WithWorkspaceTx(ctx, merchant, wid, func(tx *sql.Tx) error {
		_, found, err := catalogmerchantstore.New(tx).ReadTemplateSource(ctx, identity.NewID())
		if err != nil {
			return err
		}
		if found {
			return errors.New("missing source reported present")
		}
		return nil
	}); err != nil {
		t.Fatalf("source absence must not leak SQL error: %v", err)
	}
	// 外层用例在领域回调成功后失败，收藏必须随同一授权事务回滚。
	abort := errors.New("outer use case aborted")
	service, err := newCatalogService(f.transactions, Config{Now: func() time.Time { return *f.now }, MerchantTransactions: func(ctx context.Context, session identity.Session, wid string, fn func(facts.MerchantStore) error) error {
		return f.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
			if err := fn(catalogmerchantstore.New(tx)); err != nil {
				return err
			}
			return abort
		})
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err = service.FavoriteTemplate(ctx, merchant, wid, tpl.TemplateID); !errors.Is(err, abort) {
		t.Fatalf("outer failure lost: %v", err)
	}
	var n int
	if err = f.db.QueryRow(`SELECT count(*) FROM merchant_template_favorites WHERE workspace_id=$1 AND user_id=$2`, wid, merchant.UserID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("independent favorite commit: %d %v", n, err)
	}
	for i := 0; i < 2; i++ {
		if err = f.svc.FavoriteTemplate(ctx, merchant, wid, tpl.TemplateID); err != nil {
			t.Fatal(err)
		}
	}
	if err = f.db.QueryRow(`SELECT count(*) FROM merchant_template_favorites WHERE workspace_id=$1 AND user_id=$2`, wid, merchant.UserID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("favorite idempotency: %d %v", n, err)
	}
	if _, err = f.db.Exec(`UPDATE merchant_sessions SET revoked_at=$2 WHERE user_id=$1`, merchant.UserID, *f.now); err != nil {
		t.Fatal(err)
	}
	for _, attempt := range []func() error{
		func() error { return f.svc.FavoriteTemplate(ctx, merchant, wid, tpl.TemplateID) },
		func() error { return f.svc.FavoriteSkill(ctx, merchant, wid, skill.SkillID) },
		func() error { _, e := f.svc.UseTemplate(ctx, merchant, wid, tpl.TemplateID, "reference"); return e },
		func() error { _, e := f.svc.SearchSkills(ctx, merchant, wid, ""); return e },
		func() error { _, e := f.svc.ListExplore(ctx, merchant, wid, "", ""); return e },
		func() error { _, e := f.svc.ListTemplateFavorites(ctx, merchant, wid); return e },
		func() error { _, e := f.svc.PublishedSkill(ctx, merchant, wid, skill.SkillID); return e },
		func() error { _, e := f.svc.PublishedSkillVersion(ctx, merchant, wid, skill.VersionID); return e },
	} {
		if e := attempt(); !errors.Is(e, identity.ErrUnauthenticated) {
			t.Fatalf("revoked merchant session accepted: %v", e)
		}
	}
	if err = f.db.QueryRow(`SELECT count(*) FROM merchant_explore_actions WHERE workspace_id=$1`, wid).Scan(&n); err != nil || n != 0 {
		t.Fatalf("unauthorized action was recorded: %d %v", n, err)
	}
}
