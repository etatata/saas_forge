package catalog

import (
	"dianying.local/backend/internal/catalog/facts"
	catalogperms "dianying.local/backend/internal/catalog/permissions"
	platformconfigperms "dianying.local/backend/internal/platformconfig/permissions"

	"context"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"dianying.local/backend/internal/identity"
)

type PackagePriceDraft = facts.PackagePriceDraft
type PackagePrice = facts.PackagePrice

func (s *Service) SavePackagePriceDraft(ctx context.Context, session identity.Session, expected string, d PackagePriceDraft) (PackagePrice, error) {
	if expected != "" && !revisionPattern.MatchString(expected) {
		return PackagePrice{}, identity.ErrInvalid
	}
	d.EvidenceRef = strings.TrimSpace(d.EvidenceRef)
	if !skillCodePattern.MatchString(d.Code) || d.EvidenceRef == "" || len(d.EvidenceRef) > 255 {
		return PackagePrice{}, identity.ErrInvalid
	}
	for _, value := range []string{d.ExchangeRateCNY, d.ChannelFeeRatio} {
		n, err := decimalRat(value, true)
		if err != nil {
			return PackagePrice{}, err
		}
		if !new(big.Rat).Mul(n, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil))).IsInt() {
			return PackagePrice{}, identity.ErrInvalid
		}
	}
	if _, err := packageNetRat(d.Currency, d.AmountMinor, d.Credits, d.ExchangeRateCNY, d.ChannelFeeRatio); err != nil {
		return PackagePrice{}, err
	}
	var out PackagePrice
	err := s.withAdmin(ctx, session, catalogperms.CatalogConfigure, func(store AdminStore, actor string) error {
		if err := s.parameters.Lock(ctx, store); err != nil {
			return err
		}
		versions, err := store.ReadPackageVersions(ctx, d.Code, d.Currency)
		if err != nil {
			return err
		}
		base, next := versions.Base, versions.Latest+1
		if (base == 0 && expected != "") || (base != 0 && expected != strconv.Itoa(base)) {
			return identity.ErrConflict
		}
		id, now := identity.NewID(), s.stamp()
		if err := store.InsertPackageDraft(ctx, id, next, base, d, actor, now); err != nil {
			return err
		}
		if err := store.Audit(ctx, actor, id, "catalog_package_price_draft_saved", map[string]any{"code": d.Code, "version": next, "currency": d.Currency, "amountMinor": d.AmountMinor, "credits": d.Credits, "exchangeRateCny": d.ExchangeRateCNY, "channelFeeRatio": d.ChannelFeeRatio, "evidenceRef": d.EvidenceRef}); err != nil {
			return err
		}
		out, err = store.ReadPackage(ctx, id, false)
		return err
	})
	return out, err
}
func (s *Service) ListPackagePrices(ctx context.Context, session identity.Session) ([]PackagePrice, error) {
	out := []PackagePrice{}
	err := s.withAdmin(ctx, session, catalogperms.CatalogRead, func(store AdminStore, _ string) error {
		var err error
		out, err = store.ReadPackagePrices(ctx)
		return err
	})
	return out, err
}
func (s *Service) PublishPackagePrice(ctx context.Context, session identity.Session, id, exceptionReason string) (PackagePrice, error) {
	if !validUUID(id) || len([]rune(exceptionReason)) > 500 {
		return PackagePrice{}, identity.ErrInvalid
	}
	exceptionReason = strings.TrimSpace(exceptionReason)
	var out PackagePrice
	err := s.withAdmin(ctx, session, "price.publish", func(store AdminStore, actor string) error {
		if exceptionReason != "" {
			if err := requirePricingPermission(ctx, store, actor, platformconfigperms.FinanceConfigure); err != nil {
				return err
			}
		}
		if err := s.parameters.Lock(ctx, store); err != nil {
			return err
		}
		p, err := store.ReadPackage(ctx, id, true)
		if err != nil {
			return err
		}
		if !slices.Contains(s.priceCurrencies, p.Draft.Currency) {
			return &PublishBlockedError{Missing: []MissingItem{{Code: "package_currency_not_enabled", Field: p.Draft.Currency}}}
		}
		versions, err := store.ReadPackageVersions(ctx, p.Draft.Code, p.Draft.Currency)
		if err != nil {
			return err
		}
		base, latest := versions.Base, versions.Latest
		if p.State != "draft" || p.Version != strconv.Itoa(latest) || p.BaseVersion != strconv.Itoa(base) {
			return identity.ErrConflict
		}
		// Include every active tier. A historic fixture without a validated release
		// cannot silently bypass package-price publication checks.
		missing, err := store.HasUnreleasedActiveTier(ctx)
		if err != nil {
			return err
		}
		if missing {
			return ErrCostUnverified
		}
		ids, err := store.ReadActiveReleaseIDs(ctx)
		if err != nil {
			return err
		}
		checks := map[string]MarginCheck{}
		for _, rid := range ids {
			r, err := loadTierRelease(ctx, store, rid)
			if err != nil {
				return err
			}
			check, err := s.releaseMargin(ctx, store, r, &p.Draft)
			if err != nil {
				return err
			}
			checks[r.TierID] = check
			if !check.Passed && exceptionReason == "" {
				return &MarginBlockedError{Check: check, TierID: r.TierID}
			}
		}
		var previous *PackagePriceDraft
		if base > 0 {
			old, err := store.ReadPackageVersion(ctx, p.Draft.Code, p.Draft.Currency, base)
			if err != nil {
				return err
			}
			previous = &old.Draft
		}
		policy, err := s.parameters.Snapshot(ctx, store)
		if err != nil {
			return err
		}
		now := s.stamp()
		if err := store.MarkPackagePublished(ctx, id, actor, now); err != nil {
			return err
		}
		action := "catalog_package_price_published"
		if exceptionReason != "" {
			action = "catalog_package_price_exception"
		}
		if err := store.Audit(ctx, actor, id, action, map[string]any{"code": p.Draft.Code, "currency": p.Draft.Currency, "fromVersion": base, "toVersion": p.Version, "reason": exceptionReason, "tierChecks": checks, "evidenceRef": p.Draft.EvidenceRef, "previousValue": previous, "value": p.Draft, "parameters": policy, "enabledCurrencies": s.priceCurrencies}); err != nil {
			return err
		}
		out, err = store.ReadPackage(ctx, id, false)
		return err
	})
	return out, err
}
