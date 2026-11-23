package catalog

import (
	"dianying.local/backend/internal/catalog/facts"
	catalogperms "dianying.local/backend/internal/catalog/permissions"
	"dianying.local/backend/internal/platformconfig"
	platformconfigperms "dianying.local/backend/internal/platformconfig/permissions"

	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"dianying.local/backend/internal/identity"
)

var ErrMarginBlocked = errors.New("publication below minimum margin")

type MarginBlockedError struct {
	Check  MarginCheck `json:"check"`
	TierID string      `json:"tierId"`
}

func (e *MarginBlockedError) Error() string        { return ErrMarginBlocked.Error() }
func (e *MarginBlockedError) Is(target error) bool { return target == ErrMarginBlocked }

type TierModelDraft = facts.TierModelDraft
type TierConfigDraft = facts.TierConfigDraft
type TierRelease = facts.TierRelease

var tierCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
var providerPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
var modelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,99}$`)
var accountPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)
var regionPattern = regexp.MustCompile(`^[a-z]{2}(-[a-z0-9]+)+$`)
var unitPattern = regexp.MustCompile(`^[a-z][a-z_]{0,31}$`)

func normalizeTierDraft(d TierConfigDraft) (TierConfigDraft, error) {
	if !capabilityPattern.MatchString(d.CapabilityCode) || !tierCodePattern.MatchString(d.TierCode) || len([]rune(strings.TrimSpace(d.CapabilityName))) == 0 || len([]rune(d.CapabilityName)) > 100 || len([]rune(strings.TrimSpace(d.TierName))) == 0 || len([]rune(d.TierName)) > 100 || !unitPattern.MatchString(d.Unit) || len(d.Models) == 0 || len(d.Models) > 30 {
		return d, identity.ErrInvalid
	}
	if _, err := creditRat(d.CreditsPerUnit); err != nil {
		return d, err
	}
	if len(d.CapabilitySpec) == 0 {
		d.CapabilitySpec = json.RawMessage(`{}`)
	}
	if len(d.TierSpec) == 0 {
		d.TierSpec = json.RawMessage(`{}`)
	}
	if !validEvidenceJSON(d.CapabilitySpec) || !validEvidenceJSON(d.TierSpec) {
		return d, identity.ErrInvalid
	}
	seen := map[string]bool{}
	for _, m := range d.Models {
		if !providerPattern.MatchString(m.Provider) || !modelPattern.MatchString(m.Model) || !accountPattern.MatchString(m.AccountRef) || !regionPattern.MatchString(m.Region) || m.Priority < 0 || m.Priority > 1000 || (m.VerificationID != "" && !validUUID(m.VerificationID)) {
			return d, identity.ErrInvalid
		}
		key := m.Provider + "/" + m.Model
		if seen[key] {
			return d, identity.ErrInvalid
		}
		seen[key] = true
	}
	return d, nil
}
func requirePricingPermission(ctx context.Context, store AdminStore, actor, permission string) error {
	allowed, err := store.HasPermission(ctx, actor, permission)
	if err != nil {
		return err
	}
	if !allowed {
		return identity.ErrForbidden
	}
	return nil
}
func (s *Service) SaveTierDraft(ctx context.Context, session identity.Session, tierID, expected string, draft TierConfigDraft) (TierRelease, error) {
	d, err := normalizeTierDraft(draft)
	if err != nil {
		return TierRelease{}, err
	}
	if tierID != "" && (!validUUID(tierID) || !revisionPattern.MatchString(expected)) {
		return TierRelease{}, identity.ErrInvalid
	}
	var out TierRelease
	err = s.withAdmin(ctx, session, catalogperms.CatalogConfigure, func(store AdminStore, actor string) error {
		if err := s.parameters.Lock(ctx, store); err != nil {
			return err
		}
		if tierID != "" {
			fact, err := store.ReadTierIdentity(ctx, tierID)
			if err != nil {
				return err
			}
			revision, code, tierCode := fact.Revision, fact.CapabilityCode, fact.TierCode
			if strconv.FormatInt(revision, 10) != expected {
				return identity.ErrConflict
			}
			if code != d.CapabilityCode || tierCode != d.TierCode {
				return identity.ErrInvalid
			}
		} else {
			exists, err := store.TierCodeExists(ctx, d.CapabilityCode, d.TierCode)
			if err != nil {
				return err
			}
			if exists {
				return ErrCodeTaken
			}
		}
		now := s.stamp()
		cap, err := saveSharedCapability(ctx, store, d, actor, now)
		if err != nil {
			return err
		}
		tier, err := store.AppendTierDraft(ctx, cap.ID, d.TierCode, strings.TrimSpace(d.TierName), d.TierSpec, actor, now)
		if err != nil {
			return err
		}
		price, err := store.AppendTierPriceDraft(ctx, tier.ID, d.CreditsPerUnit, d.Unit, actor, now)
		if err != nil {
			return err
		}
		id := tier.ID
		releaseID := identity.NewID()
		if err := store.InsertTierRelease(ctx, releaseID, cap, tier, price, actor, now); err != nil {
			return err
		}
		for _, m := range d.Models {
			if m.VerificationID != "" {
				exists, err := store.VerificationExists(ctx, m.VerificationID)
				if err != nil {
					return err
				}
				if !exists {
					return identity.ErrNotFound
				}
			}
			assignment, err := store.AppendAssignmentDraft(ctx, id, m, actor, now)
			if err != nil {
				return err
			}
			digest := sha256.Sum256([]byte(m.Provider + "\x00" + m.Model + "\x00" + m.AccountRef + "\x00" + m.Region))
			route, err := store.AppendRouteDraft(ctx, cap.ID, id, assignment.ID, fmt.Sprintf("model-%x", digest[:12]), m, actor, now)
			if err != nil {
				return err
			}
			if err := store.AttachReleaseModel(ctx, releaseID, assignment.VersionID, route.VersionID, m.VerificationID); err != nil {
				return err
			}
		}
		if err := store.Audit(ctx, actor, id, "catalog_tier_draft_saved", map[string]any{"releaseId": releaseID, "creditsPerUnit": d.CreditsPerUnit, "models": len(d.Models)}); err != nil {
			return err
		}
		out, err = loadTierRelease(ctx, store, releaseID)
		return err
	})
	return out, err
}
func loadTierRelease(ctx context.Context, store AdminStore, id string) (TierRelease, error) {
	return store.ReadTierRelease(ctx, id)
}

// This is the implemented provider protocol set, not an environment readiness
// claim. A candidate still needs matching actual output, cost and margin proof.
func generationCapabilityUnit(capability, unit string) bool {
	switch capability {
	case "video.image_to_video":
		return unit == "second"
	case "script.generate":
		return unit == "request"
	case "image.generate":
		return unit == "image"
	default:
		return false
	}
}

func verifiedReleaseCost(ctx context.Context, store AdminStore, release TierRelease) (*big.Rat, error) {
	worst := new(big.Rat)
	for _, m := range release.Draft.Models {
		if m.Provider != "bailian" || m.Region != "cn-beijing" || m.AccountRef != "bailian-m1-cn-beijing" || !generationCapabilityUnit(release.Draft.CapabilityCode, release.Draft.Unit) {
			return nil, &PublishBlockedError{Missing: []MissingItem{{Code: "adapter_not_enabled", Field: m.Provider + "/" + release.Draft.CapabilityCode}}}
		}
		if m.VerificationID == "" {
			return nil, ErrCostUnverified
		}
		evidence, found, err := store.ReadCostEvidence(ctx, m.VerificationID, release.Draft.CapabilitySpec, release.Draft.TierSpec)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, ErrCostUnverified
		}
		if evidence.State != "verified" || evidence.Capability != release.Draft.CapabilityCode || evidence.Provider != m.Provider || evidence.Model != m.Model || evidence.AccountRef != m.AccountRef || evidence.Region != m.Region || !evidence.InputCapabilityContains || !evidence.OutputCapabilityContains || !evidence.InputTierContains || !evidence.OutputTierContains {
			return nil, ErrCostUnverified
		}
		raw, objectID, objectKind := evidence.Cost, evidence.TargetID, evidence.Kind
		var matches bool
		if objectKind == "capability" {
			matches = objectID == release.CapabilityID
		} else if objectKind == "route" {
			var err error
			matches, err = store.RouteEvidenceMatches(ctx, release.ID, m.VerificationID, objectID)
			if err != nil {
				return nil, err
			}
		}
		if !matches {
			return nil, ErrCostUnverified
		}
		var cost struct {
			Currency string `json:"currency"`
			Unit     string `json:"unit"`
			UnitCost string `json:"unitCostCny"`
			Source   string `json:"source"`
		}
		if json.Unmarshal(raw, &cost) != nil || cost.Currency != "CNY" || cost.Unit != release.Draft.Unit || (cost.Source != "verified_rate" && cost.Source != "provider_reported" && cost.Source != "reconciled") {
			return nil, ErrCostUnverified
		}
		c, err := decimalRat(cost.UnitCost, false)
		if err != nil {
			return nil, ErrCostUnverified
		}
		if c.Cmp(worst) > 0 {
			worst = c
		}
	}
	if worst.Sign() == 0 {
		return nil, ErrCostUnverified
	}
	return worst, nil
}
func currentCreditRevenue(ctx context.Context, store AdminStore, reference *big.Rat, override *PackagePriceDraft, currencies []string) (*big.Rat, error) {
	packages, err := store.ReadPublishedPackages(ctx, currencies)
	if err != nil {
		return nil, err
	}
	var minimum *big.Rat
	for _, p := range packages {
		if override != nil && p.Code == override.Code && p.Currency == override.Currency {
			continue
		}
		n, err := packageNetRat(p.Currency, p.AmountMinor, p.Credits, p.ExchangeRateCNY, p.ChannelFeeRatio)
		if err != nil {
			return nil, err
		}
		if minimum == nil || n.Cmp(minimum) < 0 {
			minimum = n
		}
	}
	if override != nil {
		n, err := packageNetRat(override.Currency, override.AmountMinor, override.Credits, override.ExchangeRateCNY, override.ChannelFeeRatio)
		if err != nil {
			return nil, err
		}
		if minimum == nil || n.Cmp(minimum) < 0 {
			minimum = n
		}
	}
	if minimum == nil {
		return new(big.Rat).Set(reference), nil
	}
	return minimum, nil
}
func (s *Service) releaseMargin(ctx context.Context, store AdminStore, release TierRelease, override *PackagePriceDraft) (MarginCheck, error) {
	snapshot, err := s.parameters.Snapshot(ctx, store)
	if err != nil {
		return MarginCheck{}, err
	}
	parse := func(k string, zero bool) (*big.Rat, error) {
		raw := snapshot[k].Value
		if _, err := platformconfig.Number(raw); err != nil {
			return nil, err
		}
		n, ok := new(big.Rat).SetString(strings.TrimSpace(string(raw)))
		if !ok || n.Sign() < 0 || (!zero && n.Sign() == 0) {
			return nil, identity.ErrInvalid
		}
		return n, nil
	}
	minimum, err := parse("minimum_margin_ratio", true)
	if err != nil {
		return MarginCheck{}, err
	}
	retry, err := parse("retry_multiplier", false)
	if err != nil {
		return MarginCheck{}, err
	}
	reference, err := parse("credit_reference_price_cny", false)
	if err != nil {
		return MarginCheck{}, err
	}
	revenue, err := currentCreditRevenue(ctx, store, reference, override, s.priceCurrencies)
	if err != nil {
		return MarginCheck{}, err
	}
	cost, err := verifiedReleaseCost(ctx, store, release)
	if err != nil {
		return MarginCheck{}, err
	}
	credits, err := creditRat(release.Draft.CreditsPerUnit)
	if err != nil {
		return MarginCheck{}, err
	}
	return marginRats(cost, retry, minimum, revenue, credits)
}
func (s *Service) ListTierReleases(ctx context.Context, session identity.Session) ([]TierRelease, error) {
	out := []TierRelease{}
	err := s.withAdmin(ctx, session, catalogperms.CatalogRead, func(store AdminStore, _ string) error {
		ids, err := store.ReadLatestReleaseIDs(ctx)
		if err != nil {
			return err
		}
		for _, id := range ids {
			r, err := loadTierRelease(ctx, store, id)
			if err != nil {
				return err
			}
			check, err := s.releaseMargin(ctx, store, r, nil)
			if err == nil {
				r.Margin = &check
				r.CostVerified = true
			} else if errors.Is(err, ErrCostUnverified) {
				r.Missing = []MissingItem{{Code: "verified_cost_missing"}}
			} else {
				var blocked *PublishBlockedError
				if !errors.As(err, &blocked) {
					return err
				}
				r.Missing = blocked.Missing
			}
			if r.State != "published" {
				publishedID, found, err := store.ReadPublishedReleaseID(ctx, r.TierID)
				if err != nil {
					return err
				}
				if found {
					p, err := store.ReadTierRelease(ctx, publishedID)
					if err != nil {
						return err
					}
					r.Published = &p
				}
			}
			out = append(out, r)
		}
		return nil
	})
	return out, err
}
func (s *Service) PublishTierRelease(ctx context.Context, session identity.Session, id, expected, exceptionReason string) (TierRelease, error) {
	if !validUUID(id) || !revisionPattern.MatchString(expected) || len([]rune(exceptionReason)) > 500 {
		return TierRelease{}, identity.ErrInvalid
	}
	exceptionReason = strings.TrimSpace(exceptionReason)
	var out TierRelease
	err := s.withAdmin(ctx, session, "route.publish", func(store AdminStore, actor string) error {
		if err := requirePricingPermission(ctx, store, actor, "price.publish"); err != nil {
			return err
		}
		if exceptionReason != "" {
			if err := requirePricingPermission(ctx, store, actor, platformconfigperms.FinanceConfigure); err != nil {
				return err
			}
		}
		if err := s.parameters.Lock(ctx, store); err != nil {
			return err
		}
		r, err := loadTierRelease(ctx, store, id)
		if err != nil {
			return err
		}
		if r.State != "draft" || r.Revision != expected {
			return identity.ErrConflict
		}
		capability, err := store.LockCapabilityPublication(ctx, r.CapabilityID)
		if err != nil {
			return err
		}
		expectedCapability, err := store.ReadReleaseCapability(ctx, id)
		if err != nil {
			return err
		}
		capRevision, expectedCap, capVersionID := capability.Revision, expectedCapability.Revision, expectedCapability.VersionID
		reusePublishedCapability := capability.PublishedID != nil && *capability.PublishedID == capVersionID
		if !reusePublishedCapability && capRevision != expectedCap {
			return identity.ErrConflict
		}
		others, specMatches, err := store.ReadSharedCapabilityFacts(ctx, r.CapabilityID, r.TierID, r.Draft.CapabilitySpec)
		if err != nil {
			return err
		}
		sharedSpecChange := others && !specMatches
		if sharedSpecChange {
			return &PublishBlockedError{Missing: []MissingItem{{Code: "shared_capability_spec_change", Field: r.Draft.CapabilityCode}}}
		}
		currentRevision, err := store.LockTierRevision(ctx, r.TierID)
		if err != nil {
			return err
		}
		if strconv.FormatInt(currentRevision, 10) != expected {
			return identity.ErrConflict
		}
		if err := store.LockTierRoutingAndPrices(ctx, r.TierID); err != nil {
			return err
		}
		check, err := s.releaseMargin(ctx, store, r, nil)
		if err != nil {
			return err
		}
		if !check.Passed && exceptionReason == "" {
			return &MarginBlockedError{Check: check, TierID: r.TierID}
		}
		oldPrice, err := store.ReadCurrentTierPrice(ctx, r.TierID)
		if err != nil {
			return err
		}
		oldPriceVersion, oldCredits := oldPrice.VersionID, oldPrice.Credits
		now := s.stamp()
		if !reusePublishedCapability {
			if err := publishCatalogRecord(ctx, store, facts.CapabilityRecord, capVersionID, actor, now); err != nil {
				return err
			}
		}
		for _, record := range []struct {
			o       facts.PriceRecordKind
			version string
		}{{facts.TierRecord, r.TierVersionID}, {facts.PriceRecord, r.PriceVersionID}} {
			if err := publishCatalogRecord(ctx, store, record.o, record.version, actor, now); err != nil {
				return err
			}
		}
		members, err := store.ReadReleaseModelVersions(ctx, id)
		if err != nil {
			return err
		}
		for _, m := range members {
			if err := publishCatalogRecord(ctx, store, facts.AssignmentRecord, m.AssignmentVersionID, actor, now); err != nil {
				return err
			}
			if err := publishCatalogRecord(ctx, store, facts.RouteRecord, m.RouteVersionID, actor, now); err != nil {
				return err
			}
		}
		// Removing a candidate only closes it to new routing; immutable versions stay.
		if err := store.DisableRemovedCandidates(ctx, r.TierID, id, now); err != nil {
			return err
		}
		if err := store.MarkReleasePublished(ctx, id, actor, now); err != nil {
			return err
		}
		action := "catalog_tier_release_published"
		if exceptionReason != "" {
			action = "catalog_tier_release_exception"
		}
		policy, err := s.parameters.Snapshot(ctx, store)
		if err != nil {
			return err
		}
		if err := store.Audit(ctx, actor, r.TierID, action, map[string]any{"releaseId": id, "priceVersionId": r.PriceVersionID, "creditsPerUnit": r.Draft.CreditsPerUnit, "fromPriceVersionId": oldPriceVersion, "fromCreditsPerUnit": oldCredits, "toCreditsPerUnit": r.Draft.CreditsPerUnit, "reason": exceptionReason, "margin": check, "parameters": policy}); err != nil {
			return err
		}
		out, err = loadTierRelease(ctx, store, id)
		if err == nil {
			out.Margin = &check
			out.CostVerified = true
		}
		return err
	})
	return out, err
}

func (s *Service) TierReleaseHistory(ctx context.Context, session identity.Session, tierID string) ([]TierRelease, error) {
	if !validUUID(tierID) {
		return nil, identity.ErrInvalid
	}
	out := []TierRelease{}
	err := s.withAdmin(ctx, session, catalogperms.CatalogRead, func(store AdminStore, _ string) error {
		ids, err := store.ReadTierHistoryIDs(ctx, tierID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			r, err := loadTierRelease(ctx, store, id)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return nil
	})
	return out, err
}

func publishCatalogRecord(ctx context.Context, store AdminStore, kind facts.PriceRecordKind, version, actor string, at time.Time) error {
	head, err := store.ReadPricingVersion(ctx, kind, version)
	if err != nil {
		return err
	}
	if head.State != "draft" || head.Latest != head.Version {
		return identity.ErrConflict
	}
	return store.PublishPricingVersion(ctx, kind, version, head, actor, at)
}
func saveSharedCapability(ctx context.Context, store AdminStore, d TierConfigDraft, actor string, at time.Time) (facts.VersionRef, error) {
	found, exists, err := store.FindSharedCapability(ctx, d.CapabilityCode, strings.TrimSpace(d.CapabilityName), d.CapabilitySpec)
	if err != nil {
		return facts.VersionRef{}, err
	}
	if exists {
		return found, nil
	}
	return store.AppendCapabilityDraft(ctx, d.CapabilityCode, strings.TrimSpace(d.CapabilityName), d.CapabilitySpec, actor, at)
}
