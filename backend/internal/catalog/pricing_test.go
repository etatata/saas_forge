package catalog

import (
	"context"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
)

func pricingAdmin(f *fixture) identity.Session {
	return f.admin("pricing@example.test", identity.PermissionCatalogRead, identity.PermissionCatalogConfigure, "route.publish", "price.publish", identity.PermissionFinanceConfigure)
}
func pricingDraft() TierConfigDraft {
	return TierConfigDraft{CapabilityCode: "video.image_to_video", CapabilityName: "图生视频", TierCode: "standard", TierName: "标准", CapabilitySpec: json.RawMessage(`{"video":"720p"}`), TierSpec: json.RawMessage(`{"resolution":"720p"}`), CreditsPerUnit: "20", Unit: "second", Models: []TierModelDraft{{Provider: "bailian", Model: "wan-cheap", AccountRef: "bailian-m1-cn-beijing", Region: "cn-beijing", Priority: 0}}}
}
func pricingVerification(t *testing.T, f *fixture, op identity.Session, release TierRelease, model, cost string) string {
	t.Helper()
	covered := map[string]any{}
	if err := json.Unmarshal(release.Draft.CapabilitySpec, &covered); err != nil {
		t.Fatal(err)
	}
	tierSpec := map[string]any{}
	if err := json.Unmarshal(release.Draft.TierSpec, &tierSpec); err != nil {
		t.Fatal(err)
	}
	for k, v := range tierSpec {
		covered[k] = v
	}
	spec, _ := json.Marshal(covered)
	v, err := f.svc.RecordVerification(context.Background(), op, VerificationInput{ObjectKind: "capability", ObjectID: release.CapabilityID, Capability: "video.image_to_video", Provider: "bailian", AccountRef: "bailian-m1-cn-beijing", Region: "cn-beijing", Model: model, RequestID: identity.NewID(), ExternalID: identity.NewID(), InputSpec: spec, OutputSpec: spec, RecoverySpec: json.RawMessage(`{"polling":true}`), Usage: json.RawMessage(`{"seconds":2}`), Cost: json.RawMessage(`{"currency":"CNY","unit":"second","unitCostCny":"` + cost + `","source":"verified_rate"}`), State: "verified", EvidenceRef: "test:pricing-fixture"})
	if err != nil {
		t.Fatal(err)
	}
	return v.ID
}
func TestTierReleaseRequiresCostAndPublishesAtomically(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	op := pricingAdmin(f)
	draft := pricingDraft()
	r, err := f.svc.SaveTierDraft(ctx, op, "", "", draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishTierRelease(ctx, op, r.ID, r.Revision, ""); !errors.Is(err, ErrCostUnverified) {
		t.Fatalf("unverified cost published: %v", err)
	}
	draft.Models[0].VerificationID = pricingVerification(t, f, op, r, "wan-cheap", "1")
	r, err = f.svc.SaveTierDraft(ctx, op, r.TierID, r.Revision, draft)
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.svc.PublishTierRelease(ctx, op, r.ID, r.Revision, "")
	if err != nil || p.State != "published" || p.Margin == nil || !p.Margin.Passed || p.Margin.SuggestedCredits != "19" {
		t.Fatalf("publish: %#v %v", p, err)
	}
	if _, err = f.svc.PublishTierRelease(ctx, op, r.ID, r.Revision, ""); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("duplicate publish: %v", err)
	}
	var count int
	if err = f.db.QueryRow(`SELECT count(*) FROM platform_catalog_publications WHERE object_kind IN ('capability','capability_tier','model_tier_assignment','route','tier_price')`).Scan(&count); err != nil || count != 5 {
		t.Fatalf("atomic publication history %d: %v", count, err)
	}
}
func TestTierMoreExpensiveModelKeepsCreditsAndRequiresFinanceException(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	op := pricingAdmin(f)
	draft := pricingDraft()
	r, err := f.svc.SaveTierDraft(ctx, op, "", "", draft)
	if err != nil {
		t.Fatal(err)
	}
	draft.Models[0].VerificationID = pricingVerification(t, f, op, r, "wan-cheap", "1")
	r, err = f.svc.SaveTierDraft(ctx, op, r.TierID, r.Revision, draft)
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.svc.PublishTierRelease(ctx, op, r.ID, r.Revision, "")
	if err != nil {
		t.Fatal(err)
	}
	oldPrice := p.PriceVersionID
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	before, err := ReadTierPriceSnapshot(ctx, catalogreadmodel.New(tx), r.TierID)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	draft.Models[0].Priority = 1
	draft.Models = append(draft.Models, TierModelDraft{Provider: "bailian", Model: "wan-costlier", AccountRef: "bailian-m1-cn-beijing", Region: "cn-beijing", Priority: 0})
	draft.Models[1].VerificationID = pricingVerification(t, f, op, r, "wan-costlier", "2")
	r, err = f.svc.SaveTierDraft(ctx, op, r.TierID, p.Revision, draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishTierRelease(ctx, op, r.ID, r.Revision, ""); !errors.Is(err, ErrMarginBlocked) {
		t.Fatalf("low margin published: %v", err)
	}
	nonfinance := f.admin("pricing-nonfinance@example.test", identity.PermissionCatalogRead, "route.publish", "price.publish")
	if _, err = f.svc.PublishTierRelease(ctx, nonfinance, r.ID, r.Revision, "approved"); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("non-finance exception: %v", err)
	}
	p, err = f.svc.PublishTierRelease(ctx, op, r.ID, r.Revision, "财务批准内部测试例外")
	if err != nil {
		t.Fatal(err)
	}
	tx, err = f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	after, err := ReadTierPriceSnapshot(ctx, catalogreadmodel.New(tx), r.TierID)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if before.PriceVersionID != oldPrice || before.CreditsPerUnit != "20" || after.CreditsPerUnit != before.CreditsPerUnit {
		t.Fatalf("model switch changed the published credit price: before=%#v after=%#v", before, after)
	}
	if p.Draft.CreditsPerUnit != "20" || p.Draft.Models[0].Model != "wan-costlier" {
		t.Fatalf("model changed Credits: %#v", p.Draft)
	}
	var old string
	if err = f.db.QueryRow(`SELECT credits_per_unit::text FROM platform_tier_price_versions WHERE id=$1`, oldPrice).Scan(&old); err != nil || old != "20" {
		t.Fatalf("old price rewritten: %s %v", old, err)
	}
	var count int
	if err = f.db.QueryRow(`SELECT count(*) FROM identity_audit WHERE action='catalog_tier_release_exception' AND details->>'reason'='财务批准内部测试例外'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("finance audit %d %v", count, err)
	}
	var from, to string
	if err = f.db.QueryRow(`SELECT details->>'fromCreditsPerUnit',details->>'toCreditsPerUnit' FROM identity_audit WHERE action='catalog_tier_release_exception'`).Scan(&from, &to); err != nil || from != "20" || to != "20" {
		t.Fatalf("before/after price audit: %s -> %s %v", from, to, err)
	}

}

func TestPackagePricePublicationRechecksEveryTier(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	op := pricingAdmin(f)
	d := pricingDraft()
	r, err := f.svc.SaveTierDraft(ctx, op, "", "", d)
	if err != nil {
		t.Fatal(err)
	}
	d.Models[0].VerificationID = pricingVerification(t, f, op, r, "wan-cheap", "1")
	r, err = f.svc.SaveTierDraft(ctx, op, r.TierID, r.Revision, d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishTierRelease(ctx, op, r.ID, r.Revision, ""); err != nil {
		t.Fatal(err)
	}
	input := PackagePriceDraft{Code: "internal", Currency: "CNY", AmountMinor: "1000", Credits: "100", ExchangeRateCNY: "1", ChannelFeeRatio: "0", EvidenceRef: "test:financial-rate"}
	previous, err := f.svc.SavePackagePriceDraft(ctx, op, "", input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishPackagePrice(ctx, op, previous.ID, ""); err != nil {
		t.Fatal(err)
	}
	input.AmountMinor = "500"
	p, err := f.svc.SavePackagePriceDraft(ctx, op, previous.Version, input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishPackagePrice(ctx, op, p.ID, ""); !errors.Is(err, ErrMarginBlocked) {
		t.Fatalf("losing package published: %v", err)
	}
	unchanged, err := f.svc.ListTierReleases(ctx, op)
	if err != nil || len(unchanged) != 1 || unchanged[0].Margin.RevenuePerCreditCNY != "0.100000000000" {
		t.Fatalf("blocked repricing changed effective package: %#v %v", unchanged, err)
	}
	if _, err = f.svc.PublishPackagePrice(ctx, op, p.ID, "财务批准测试套餐"); err != nil {
		t.Fatal(err)
	}
	items, err := f.svc.ListTierReleases(ctx, op)
	if err != nil || len(items) != 1 || items[0].Margin.RevenuePerCreditCNY != "0.050000000000" || items[0].Margin.SuggestedCredits != "38" {
		t.Fatalf("package revenue not used: %#v %v", items, err)
	}
}

func TestTierCostEvidenceCannotBeReusedAcrossDifferentSpecifications(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	op := pricingAdmin(f)
	d := pricingDraft()
	r, err := f.svc.SaveTierDraft(ctx, op, "", "", d)
	if err != nil {
		t.Fatal(err)
	}
	d.Models[0].VerificationID = pricingVerification(t, f, op, r, "wan-cheap", "1")
	d.TierSpec = json.RawMessage(`{"resolution":"1080p"}`)
	r, err = f.svc.SaveTierDraft(ctx, op, r.TierID, r.Revision, d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishTierRelease(ctx, op, r.ID, r.Revision, ""); !errors.Is(err, ErrCostUnverified) {
		t.Fatalf("720p evidence published1080p: %v", err)
	}
}
func TestSiblingTierDraftDoesNotInvalidateUnchangedSharedCapability(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	op := pricingAdmin(f)
	d := pricingDraft()
	r, err := f.svc.SaveTierDraft(ctx, op, "", "", d)
	if err != nil {
		t.Fatal(err)
	}
	d.Models[0].VerificationID = pricingVerification(t, f, op, r, "wan-cheap", "1")
	r, err = f.svc.SaveTierDraft(ctx, op, r.TierID, r.Revision, d)
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.svc.PublishTierRelease(ctx, op, r.ID, r.Revision, "")
	if err != nil {
		t.Fatal(err)
	}
	d.CreditsPerUnit = "30"
	r, err = f.svc.SaveTierDraft(ctx, op, p.TierID, p.Revision, d)
	if err != nil {
		t.Fatal(err)
	}
	sibling := d
	sibling.TierCode = "premium"
	sibling.TierName = "高规格"
	if _, err = f.svc.SaveTierDraft(ctx, op, "", "", sibling); err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishTierRelease(ctx, op, r.ID, r.Revision, ""); err != nil {
		t.Fatalf("sibling invalidated unchanged capability: %v", err)
	}
}

func TestTierLocalPublicationCannotChangeSiblingSharedSpecification(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	op := pricingAdmin(f)
	d := pricingDraft()
	r, err := f.svc.SaveTierDraft(ctx, op, "", "", d)
	if err != nil {
		t.Fatal(err)
	}
	d.Models[0].VerificationID = pricingVerification(t, f, op, r, "wan-cheap", "1")
	r, err = f.svc.SaveTierDraft(ctx, op, r.TierID, r.Revision, d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishTierRelease(ctx, op, r.ID, r.Revision, ""); err != nil {
		t.Fatal(err)
	}
	d.TierCode = "premium"
	d.CapabilitySpec = json.RawMessage(`{"video":"1080p"}`)
	sibling, err := f.svc.SaveTierDraft(ctx, op, "", "", d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishTierRelease(ctx, op, sibling.ID, sibling.Revision, ""); !errors.Is(err, ErrPublishBlocked) {
		t.Fatalf("changed shared capability via sibling: %v", err)
	}
}

func TestTierPublicationAuditFailureRollsBackEveryObject(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	op := pricingAdmin(f)
	d := pricingDraft()
	r, err := f.svc.SaveTierDraft(ctx, op, "", "", d)
	if err != nil {
		t.Fatal(err)
	}
	d.Models[0].VerificationID = pricingVerification(t, f, op, r, "wan-cheap", "1")
	r, err = f.svc.SaveTierDraft(ctx, op, r.TierID, r.Revision, d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`CREATE FUNCTION reject_tier_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action='catalog_tier_release_published' THEN RAISE EXCEPTION 'audit unavailable';END IF;RETURN NEW;END $$;CREATE TRIGGER reject_tier_audit BEFORE INSERT ON identity_audit FOR EACH ROW EXECUTE FUNCTION reject_tier_audit()`); err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishTierRelease(ctx, op, r.ID, r.Revision, ""); err == nil {
		t.Fatal("audit failure published release")
	}
	for _, table := range []string{"platform_capabilities", "platform_capability_tiers", "platform_model_tier_assignments", "platform_routes", "platform_tier_prices"} {
		var count int
		if err = f.db.QueryRow(`SELECT count(*) FROM ` + table + ` WHERE published_version_id IS NOT NULL`).Scan(&count); err != nil || count != 0 {
			t.Errorf("partial publication %s: %d %v", table, count, err)
		}
	}
	var count int
	if err = f.db.QueryRow(`SELECT count(*) FROM platform_catalog_publications`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial history: %d %v", count, err)
	}
}
func TestTierConcurrentPublicationWinsOnce(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	op := pricingAdmin(f)
	d := pricingDraft()
	r, err := f.svc.SaveTierDraft(ctx, op, "", "", d)
	if err != nil {
		t.Fatal(err)
	}
	d.Models[0].VerificationID = pricingVerification(t, f, op, r, "wan-cheap", "1")
	r, err = f.svc.SaveTierDraft(ctx, op, r.TierID, r.Revision, d)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { _, err := f.svc.PublishTierRelease(ctx, op, r.ID, r.Revision, ""); results <- err }()
	}
	success, conflicts := 0, 0
	for i := 0; i < 2; i++ {
		err := <-results
		if err == nil {
			success++
		} else if errors.Is(err, identity.ErrConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatalf("publication race success=%d conflicts=%d", success, conflicts)
	}
}
func TestTierUsesLowestNetRevenueAcrossAllCurrentPackages(t *testing.T) {
	f := newFixture(t)
	configured, configErr := newCatalogService(f.transactions, Config{EnabledPackageCurrencies: []string{"CNY", "USD"}, Now: func() time.Time { return *f.now }})
	if configErr != nil {
		t.Fatal(configErr)
	}
	f.svc = configured
	ctx := context.Background()
	op := pricingAdmin(f)
	for _, d := range []PackagePriceDraft{{Code: "cny_pack", Currency: "CNY", AmountMinor: "1000", Credits: "100", ExchangeRateCNY: "1", ChannelFeeRatio: "0", EvidenceRef: "test:cny"}, {Code: "usd_pack", Currency: "USD", AmountMinor: "100", Credits: "100", ExchangeRateCNY: "7.2", ChannelFeeRatio: "0.05", EvidenceRef: "test:usd"}} {
		p, err := f.svc.SavePackagePriceDraft(ctx, op, "", d)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.svc.PublishPackagePrice(ctx, op, p.ID, ""); err != nil {
			t.Fatal(err)
		}
	}
	d := pricingDraft()
	d.CreditsPerUnit = "40"
	r, err := f.svc.SaveTierDraft(ctx, op, "", "", d)
	if err != nil {
		t.Fatal(err)
	}
	d.Models[0].VerificationID = pricingVerification(t, f, op, r, "wan-cheap", "1")
	r, err = f.svc.SaveTierDraft(ctx, op, r.TierID, r.Revision, d)
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.svc.PublishTierRelease(ctx, op, r.ID, r.Revision, "")
	if err != nil || p.Margin.RevenuePerCreditCNY != "0.068400000000" || p.Margin.SuggestedCredits != "28" {
		t.Fatalf("wrong package revenue: %#v %v", p.Margin, err)
	}
}

func TestPackageUSDCurrencyRemainsClosedInM1(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	op := pricingAdmin(f)
	p, err := f.svc.SavePackagePriceDraft(ctx, op, "", PackagePriceDraft{Code: "usd_closed", Currency: "USD", AmountMinor: "1000", Credits: "1000", ExchangeRateCNY: "7.2", ChannelFeeRatio: "0.05", EvidenceRef: "test:usd-candidate"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishPackagePrice(ctx, op, p.ID, "finance exception"); !errors.Is(err, ErrPublishBlocked) {
		t.Fatalf("M1 USD published without collection approval: %v", err)
	}
}

func TestTierQuoteSnapshotFreezesCapabilityAndTierSpecifications(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	op := pricingAdmin(f)
	d := pricingDraft()
	r, err := f.svc.SaveTierDraft(ctx, op, "", "", d)
	if err != nil {
		t.Fatal(err)
	}
	d.Models[0].VerificationID = pricingVerification(t, f, op, r, "wan-cheap", "1")
	r, err = f.svc.SaveTierDraft(ctx, op, r.TierID, r.Revision, d)
	if err != nil {
		t.Fatal(err)
	}
	p, err := f.svc.PublishTierRelease(ctx, op, r.ID, r.Revision, "")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	before, err := ReadTierPriceSnapshot(ctx, catalogreadmodel.New(tx), p.TierID)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	d.CapabilitySpec = json.RawMessage(`{"video":"720p","fps":24}`)
	r, err = f.svc.SaveTierDraft(ctx, op, p.TierID, p.Revision, d)
	if err != nil {
		t.Fatal(err)
	}
	d.Models[0].VerificationID = pricingVerification(t, f, op, r, "wan-cheap", "1")
	r, err = f.svc.SaveTierDraft(ctx, op, r.TierID, r.Revision, d)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishTierRelease(ctx, op, r.ID, r.Revision, ""); err != nil {
		t.Fatal(err)
	}
	tx, err = f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	after, err := ReadTierPriceSnapshot(ctx, catalogreadmodel.New(tx), r.TierID)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var old, newSpec map[string]any
	if err = json.Unmarshal(before.CapabilitySpec, &old); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(after.CapabilitySpec, &newSpec); err != nil {
		t.Fatal(err)
	}
	if _, exists := old["fps"]; exists {
		t.Fatal("old capability snapshot mutated")
	}
	if newSpec["fps"] != float64(24) || before.CapabilityVersionID == after.CapabilityVersionID || before.PriceVersionID == after.PriceVersionID {
		t.Fatalf("spec versions not frozen: %#v %#v", before, after)
	}
}
