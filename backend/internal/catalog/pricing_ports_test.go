package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/platformconfig"
)

const priceCapVersion = "55555555-5555-5555-5555-555555555555"
const priceTierVersion = "66666666-6666-6666-6666-666666666666"
const priceVersion = "77777777-7777-7777-7777-777777777777"
const priceAssignmentVersion = "88888888-8888-8888-8888-888888888888"
const priceRouteVersion = "99999999-9999-9999-9999-999999999999"

type pricingParameters struct{ platformconfig.Operations }

func (pricingParameters) Lock(ctx context.Context, s platformconfig.ReadStore) error {
	return platformconfig.LockParameters(ctx, s)
}
func (pricingParameters) Snapshot(ctx context.Context, s platformconfig.ReadStore) (platformconfig.OperationParameterSnapshot, error) {
	return platformconfig.ReadSnapshot(ctx, s)
}

// 只模拟本组用例需要的事实/持久化端口；真实行锁、JSONB比较与约束由PG回归验证。
type pricingMemory struct {
	extraEvidence        map[string]facts.CostEvidence
	pkg, previousPackage PackagePrice
	packageVersions      facts.PackageVersions
	missingRelease       bool
	AdminStore
	release                               TierRelease
	evidence                              facts.CostEvidence
	packages                              []PackagePriceDraft
	params                                []platformconfig.OperationParameter
	heads                                 map[facts.PriceRecordKind]facts.PricingVersionHead
	versions                              map[facts.PriceRecordKind]string
	allowPrice, allowFinance              bool
	otherTiers, specMatches, routeMatches bool
	auditErr                              error
	audits                                []json.RawMessage
	removed                               bool
}

func (m *pricingMemory) AcquireParameterLock(context.Context) error { return nil }
func (m *pricingMemory) ReadPublishedParameters(context.Context) ([]platformconfig.OperationParameter, error) {
	return m.params, nil
}
func (m *pricingMemory) HasPermission(_ context.Context, _, permission string) (bool, error) {
	switch permission {
	case "price.publish":
		return m.allowPrice, nil
	case "finance.configure":
		return m.allowFinance, nil
	}
	return false, nil
}
func (m *pricingMemory) ReadTierRelease(_ context.Context, id string) (TierRelease, error) {
	if id != m.release.ID {
		return TierRelease{}, identity.ErrNotFound
	}
	return m.release, nil
}
func (m *pricingMemory) ReadCostEvidence(_ context.Context, id string, _, _ json.RawMessage) (facts.CostEvidence, bool, error) {
	if id == memoryContentVersionID {
		return m.evidence, true, nil
	}
	e, found := m.extraEvidence[id]
	return e, found, nil
}

func (m *pricingMemory) RouteEvidenceMatches(context.Context, string, string, string) (bool, error) {
	return m.routeMatches, nil
}
func (m *pricingMemory) ReadPublishedPackages(context.Context, []string) ([]PackagePriceDraft, error) {
	return m.packages, nil
}
func (m *pricingMemory) LockCapabilityPublication(context.Context, string) (facts.CapabilityPublication, error) {
	return facts.CapabilityPublication{Revision: 3}, nil
}
func (m *pricingMemory) ReadReleaseCapability(context.Context, string) (facts.VersionRef, error) {
	return facts.VersionRef{Revision: 3, VersionID: priceCapVersion}, nil
}
func (m *pricingMemory) ReadSharedCapabilityFacts(context.Context, string, string, json.RawMessage) (bool, bool, error) {
	return m.otherTiers, m.specMatches, nil
}
func (m *pricingMemory) LockTierRevision(context.Context, string) (int64, error) { return 7, nil }
func (m *pricingMemory) LockTierRoutingAndPrices(context.Context, string) error  { return nil }
func (m *pricingMemory) ReadCurrentTierPrice(context.Context, string) (facts.CurrentTierPrice, error) {
	return facts.CurrentTierPrice{}, nil
}
func (m *pricingMemory) ReadReleaseModelVersions(context.Context, string) ([]facts.ReleaseModelVersions, error) {
	return []facts.ReleaseModelVersions{{AssignmentVersionID: priceAssignmentVersion, RouteVersionID: priceRouteVersion}}, nil
}
func (m *pricingMemory) ReadPricingVersion(_ context.Context, kind facts.PriceRecordKind, id string) (facts.PricingVersionHead, error) {
	if m.versions[kind] != id {
		return facts.PricingVersionHead{}, identity.ErrNotFound
	}
	return m.heads[kind], nil
}
func (m *pricingMemory) PublishPricingVersion(_ context.Context, kind facts.PriceRecordKind, _ string, head facts.PricingVersionHead, _ string, _ time.Time) error {
	head.State = "published"
	m.heads[kind] = head
	return nil
}
func (m *pricingMemory) DisableRemovedCandidates(context.Context, string, string, time.Time) error {
	m.removed = true
	return nil
}
func (m *pricingMemory) MarkReleasePublished(_ context.Context, _, _ string, at time.Time) error {
	m.release.State = "published"
	m.release.PublishedAt = &at
	return nil
}
func (m *pricingMemory) Audit(_ context.Context, actor, target, action string, details map[string]any) error {
	if m.auditErr != nil {
		return m.auditErr
	}
	raw, err := json.Marshal(map[string]any{"actor": actor, "target": target, "action": action, "details": details})
	if err == nil {
		m.audits = append(m.audits, raw)
	}
	return err
}
func newPricingMemory() *pricingMemory {
	m := &pricingMemory{release: TierRelease{ID: memorySkillID, CapabilityID: memoryVersionID, TierID: memoryContentID, Revision: "7", TierVersionID: priceTierVersion, PriceVersionID: priceVersion, State: "draft", Draft: TierConfigDraft{CapabilityCode: "video.image_to_video", CapabilitySpec: json.RawMessage(`{"type":"video"}`), TierSpec: json.RawMessage(`{"duration":5}`), CreditsPerUnit: "10", Unit: "second", Models: []TierModelDraft{{Provider: "bailian", Model: "wan2", AccountRef: "bailian-m1-cn-beijing", Region: "cn-beijing", VerificationID: memoryContentVersionID}}}}, allowPrice: true, routeMatches: true}
	m.evidence = facts.CostEvidence{Cost: json.RawMessage(`{"currency":"CNY","unit":"second","unitCostCny":"2","source":"verified_rate"}`), TargetID: memoryVersionID, Kind: "capability", State: "verified", Capability: "video.image_to_video", Provider: "bailian", Model: "wan2", AccountRef: "bailian-m1-cn-beijing", Region: "cn-beijing", InputCapabilityContains: true, OutputCapabilityContains: true, InputTierContains: true, OutputTierContains: true}
	m.params = []platformconfig.OperationParameter{{Key: "minimum_margin_ratio", Version: "1", Value: json.RawMessage(`0.5`)}, {Key: "retry_multiplier", Version: "1", Value: json.RawMessage(`1.5`)}, {Key: "credit_reference_price_cny", Version: "1", Value: json.RawMessage(`0.2`)}}
	m.packages = []PackagePriceDraft{{Code: "standard", Currency: "CNY", AmountMinor: "10000", Credits: "100", ExchangeRateCNY: "1", ChannelFeeRatio: "0"}, {Code: "discount", Currency: "CNY", AmountMinor: "6000", Credits: "200", ExchangeRateCNY: "1", ChannelFeeRatio: "0.1"}}
	m.versions = map[facts.PriceRecordKind]string{facts.CapabilityRecord: priceCapVersion, facts.TierRecord: priceTierVersion, facts.PriceRecord: priceVersion, facts.AssignmentRecord: priceAssignmentVersion, facts.RouteRecord: priceRouteVersion}
	m.heads = map[facts.PriceRecordKind]facts.PricingVersionHead{}
	for kind := range m.versions {
		m.heads[kind] = facts.PricingVersionHead{ObjectID: memoryContentID, State: "draft", Version: 1, Latest: 1}
	}
	return m
}
func pricingDomain(m *pricingMemory) *Service {
	return &Service{parameters: pricingParameters{}, priceCurrencies: []string{"CNY"}, now: func() time.Time { return time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC) }, admin: func(ctx context.Context, session identity.Session, _ string, fn func(AdminStore, string) error) error {
		if session.UserID != "admin" {
			return identity.ErrForbidden
		}
		release, removed, pkg := m.release, m.removed, m.pkg
		heads := map[facts.PriceRecordKind]facts.PricingVersionHead{}
		for k, v := range m.heads {
			heads[k] = v
		}
		audits := append([]json.RawMessage{}, m.audits...)
		err := fn(m, "actual-finance-admin")
		if err != nil {
			m.pkg = pkg
			m.release = release
			m.removed = removed
			m.heads = heads
			m.audits = audits
		}
		return err
	}}
}
func TestPricingDomainUsesLowestNetRevenueAndVerifiedWorstCost(t *testing.T) {
	ctx := context.Background()
	m := newPricingMemory()
	svc := pricingDomain(m)
	check, err := svc.releaseMargin(ctx, m, m.release, nil)
	if err != nil || check.RevenuePerCreditCNY != "0.270000000000" || check.CostPerUnitCNY != "2.000000000000" || check.SuggestedCredits != "23" || check.Passed {
		t.Fatalf("published package economics: %+v %v", check, err)
	}
	higher := m.evidence
	higher.Model = "wan3"
	higher.Cost = json.RawMessage(`{"currency":"CNY","unit":"second","unitCostCny":"3","source":"reconciled"}`)
	m.extraEvidence = map[string]facts.CostEvidence{priceAssignmentVersion: higher}
	second := m.release.Draft.Models[0]
	second.Model = "wan3"
	second.VerificationID = priceAssignmentVersion
	m.release.Draft.Models = append(m.release.Draft.Models, second)
	check, err = svc.releaseMargin(ctx, m, m.release, nil)
	if err != nil || check.CostPerUnitCNY != "3.000000000000" || check.SuggestedCredits != "34" {
		t.Fatalf("worst candidate cost: %+v %v", check, err)
	}
	m.release.Draft.Models = m.release.Draft.Models[:1]
	override := PackagePriceDraft{Code: "discount", Currency: "CNY", AmountMinor: "20000", Credits: "100", ExchangeRateCNY: "1", ChannelFeeRatio: "0"}
	check, err = svc.releaseMargin(ctx, m, m.release, &override)
	if err != nil || check.RevenuePerCreditCNY != "1.000000000000" || check.SuggestedCredits != "6" || !check.Passed {
		t.Fatalf("override must replace only its own package: %+v %v", check, err)
	}
	m.packages = nil
	check, err = svc.releaseMargin(ctx, m, m.release, nil)
	if err != nil || check.RevenuePerCreditCNY != "0.200000000000" || check.SuggestedCredits != "30" {
		t.Fatalf("reference fallback: %+v %v", check, err)
	}
}
func TestPricingDomainChecksEveryCostEvidenceMatch(t *testing.T) {
	for _, test := range []struct {
		name       string
		breakMatch func(*facts.CostEvidence)
	}{
		{"state", func(e *facts.CostEvidence) { e.State = "rejected" }},
		{"capability", func(e *facts.CostEvidence) { e.Capability = "audio.tts" }},
		{"provider", func(e *facts.CostEvidence) { e.Provider = "other" }},
		{"model", func(e *facts.CostEvidence) { e.Model = "other" }},
		{"account", func(e *facts.CostEvidence) { e.AccountRef = "other-account" }},
		{"region", func(e *facts.CostEvidence) { e.Region = "cn-shanghai" }},
		{"input capability", func(e *facts.CostEvidence) { e.InputCapabilityContains = false }},
		{"output capability", func(e *facts.CostEvidence) { e.OutputCapabilityContains = false }},
		{"input tier", func(e *facts.CostEvidence) { e.InputTierContains = false }},
		{"output tier", func(e *facts.CostEvidence) { e.OutputTierContains = false }},
		{"target", func(e *facts.CostEvidence) { e.TargetID = memoryContentID }},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := newPricingMemory()
			test.breakMatch(&m.evidence)
			if _, err := verifiedReleaseCost(context.Background(), m, m.release); !errors.Is(err, ErrCostUnverified) {
				t.Fatalf("mismatched evidence accepted: %v", err)
			}
		})
	}
	m := newPricingMemory()
	m.evidence.Kind = "route"
	m.routeMatches = false
	if _, err := verifiedReleaseCost(context.Background(), m, m.release); !errors.Is(err, ErrCostUnverified) {
		t.Fatalf("unbound route evidence accepted: %v", err)
	}
}
func TestTierPublicationKeepsFinanceHeadAndAuditGatesWithoutSQL(t *testing.T) {
	ctx := context.Background()
	session := identity.Session{UserID: "admin"}
	m := newPricingMemory()
	svc := pricingDomain(m)
	publish := func(reason string) (TierRelease, error) {
		return svc.PublishTierRelease(ctx, session, m.release.ID, "7", reason)
	}
	if _, err := publish(""); !errors.Is(err, ErrMarginBlocked) {
		t.Fatalf("margin gate: %v", err)
	}
	m.allowPrice = false
	if _, err := publish(""); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("separate price.publish permission: %v", err)
	}
	m.allowPrice = true
	if _, err := publish("finance exception"); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("finance gate: %v", err)
	}
	m.allowFinance = true
	m.otherTiers = true
	if _, err := publish("finance exception"); !errors.Is(err, ErrPublishBlocked) {
		t.Fatalf("finance bypassed shared spec gate: %v", err)
	}
	m.otherTiers = false
	priceHead := m.heads[facts.PriceRecord]
	priceHead.Latest = 2
	m.heads[facts.PriceRecord] = priceHead
	if _, err := publish("finance exception"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("component parent head gate: %v", err)
	}
	for _, head := range m.heads {
		if head.State != "draft" {
			t.Fatal("component failure committed earlier publication")
		}
	}
	priceHead.Latest = 1
	m.heads[facts.PriceRecord] = priceHead
	m.auditErr = errors.New("audit rejected")
	if _, err := publish("finance exception"); !errors.Is(err, m.auditErr) {
		t.Fatalf("audit gate: %v", err)
	}
	if m.release.State != "draft" || m.removed || len(m.audits) != 0 {
		t.Fatal("audit failure escaped transaction")
	}
	for _, head := range m.heads {
		if head.State != "draft" {
			t.Fatal("audit failure committed component publication")
		}
	}
	m.auditErr = nil
	out, err := publish("finance exception")
	if err != nil || out.State != "published" || out.Margin == nil || out.Margin.Passed || !out.CostVerified || len(m.audits) != 1 {
		t.Fatalf("audited exception publication: %+v %v", out, err)
	}
	var audit struct {
		Actor, Action string
		Details       struct {
			Reason     string
			Parameters map[string]struct {
				Version string
				Value   json.RawMessage
			}
		}
	}
	if err = json.Unmarshal(m.audits[0], &audit); err != nil || audit.Actor != "actual-finance-admin" || audit.Action != "catalog_tier_release_exception" || audit.Details.Reason != "finance exception" || audit.Details.Parameters["minimum_margin_ratio"].Version != "1" {
		t.Fatalf("exception audit: %s %v", m.audits[0], err)
	}
}

func (m *pricingMemory) ReadPackage(_ context.Context, id string, _ bool) (PackagePrice, error) {
	if id != m.pkg.ID {
		return PackagePrice{}, identity.ErrNotFound
	}
	return m.pkg, nil
}
func (m *pricingMemory) ReadPackageVersions(context.Context, string, string) (facts.PackageVersions, error) {
	return m.packageVersions, nil
}
func (m *pricingMemory) HasUnreleasedActiveTier(context.Context) (bool, error) {
	return m.missingRelease, nil
}
func (m *pricingMemory) ReadActiveReleaseIDs(context.Context) ([]string, error) {
	return []string{m.release.ID}, nil
}
func (m *pricingMemory) ReadPackageVersion(_ context.Context, _, _ string, version int) (PackagePrice, error) {
	if m.previousPackage.Version != "1" || version != 1 {
		return PackagePrice{}, identity.ErrNotFound
	}
	return m.previousPackage, nil
}
func (m *pricingMemory) MarkPackagePublished(_ context.Context, _, _ string, at time.Time) error {
	m.pkg.State = "published"
	m.pkg.PublishedAt = &at
	return nil
}
func TestPackagePublicationKeepsCurrencyVersionCostAndAuditGates(t *testing.T) {
	ctx := context.Background()
	session := identity.Session{UserID: "admin"}
	m := newPricingMemory()
	m.release.State = "published"
	m.pkg = PackagePrice{ID: memoryContentVersionID, Version: "2", BaseVersion: "1", State: "draft", Draft: PackagePriceDraft{Code: "new_package", Currency: "USD", AmountMinor: "10000", Credits: "100", ExchangeRateCNY: "1", ChannelFeeRatio: "0", EvidenceRef: "evidence:current"}}
	m.previousPackage = PackagePrice{Version: "1", State: "published", Draft: PackagePriceDraft{Code: "new_package", Currency: "CNY", AmountMinor: "5000", Credits: "100", ExchangeRateCNY: "1", ChannelFeeRatio: "0", EvidenceRef: "evidence:previous"}}
	m.packages = []PackagePriceDraft{m.previousPackage.Draft}
	m.packageVersions = facts.PackageVersions{Base: 1, Latest: 2}
	svc := pricingDomain(m)
	publish := func() (PackagePrice, error) { return svc.PublishPackagePrice(ctx, session, m.pkg.ID, "") }
	if _, err := publish(); !errors.Is(err, ErrPublishBlocked) {
		t.Fatalf("disabled currency accepted: %v", err)
	}
	m.pkg.Draft.Currency = "CNY"
	m.pkg.BaseVersion = "0"
	if _, err := publish(); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("stale base accepted: %v", err)
	}
	m.pkg.BaseVersion = "1"
	m.missingRelease = true
	if _, err := publish(); !errors.Is(err, ErrCostUnverified) {
		t.Fatalf("unverified active tier bypassed: %v", err)
	}
	m.missingRelease = false
	m.pkg.Draft.AmountMinor = "1000"
	if _, err := publish(); !errors.Is(err, ErrMarginBlocked) {
		t.Fatalf("package margin gate: %v", err)
	}
	m.pkg.Draft.AmountMinor = "10000"
	m.auditErr = errors.New("package audit rejected")
	if _, err := publish(); !errors.Is(err, m.auditErr) {
		t.Fatalf("package audit error: %v", err)
	}
	if m.pkg.State != "draft" || len(m.audits) != 0 {
		t.Fatal("package publication committed without audit")
	}
	m.auditErr = nil
	out, err := publish()
	if err != nil || out.State != "published" || out.PublishedAt == nil || len(m.audits) != 1 {
		t.Fatalf("published package: %+v %v", out, err)
	}
	var audit struct {
		Action  string
		Details struct {
			FromVersion   int
			ToVersion     string
			PreviousValue PackagePriceDraft
			TierChecks    map[string]MarginCheck
		}
	}
	if err = json.Unmarshal(m.audits[0], &audit); err != nil || audit.Action != "catalog_package_price_published" || audit.Details.FromVersion != 1 || audit.Details.ToVersion != "2" || audit.Details.PreviousValue.AmountMinor != "5000" || !audit.Details.TierChecks[m.release.TierID].Passed {
		t.Fatalf("package audit snapshot: %s %v", m.audits[0], err)
	}
}
