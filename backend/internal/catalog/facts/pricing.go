package facts

import (
	"context"
	"dianying.local/backend/internal/platformconfig"
	"encoding/json"
	"time"
)

type MarginCheck struct {
	CreditsPerUnit      string `json:"creditsPerUnit"`
	CostPerUnitCNY      string `json:"costPerUnitCny"`
	RevenuePerCreditCNY string `json:"revenuePerCreditCny"`
	MinimumMarginRatio  string `json:"minimumMarginRatio"`
	RetryMultiplier     string `json:"retryMultiplier"`
	MarginRatio         string `json:"marginRatio"`
	SuggestedCredits    string `json:"suggestedCredits"`
	Passed              bool   `json:"passed"`
}
type TierModelDraft struct {
	Provider       string `json:"provider"`
	Model          string `json:"model"`
	AccountRef     string `json:"accountRef"`
	Region         string `json:"region"`
	Priority       int    `json:"priority"`
	VerificationID string `json:"verificationId"`
}
type TierConfigDraft struct {
	CapabilityCode string           `json:"capabilityCode"`
	CapabilityName string           `json:"capabilityName"`
	CapabilitySpec json.RawMessage  `json:"capabilitySpec"`
	TierCode       string           `json:"tierCode"`
	TierName       string           `json:"tierName"`
	TierSpec       json.RawMessage  `json:"tierSpec"`
	CreditsPerUnit string           `json:"creditsPerUnit"`
	Unit           string           `json:"unit"`
	Models         []TierModelDraft `json:"models"`
}
type TierRelease struct {
	ID             string          `json:"id"`
	CapabilityID   string          `json:"capabilityId"`
	TierID         string          `json:"tierId"`
	Revision       string          `json:"revision"`
	TierVersionID  string          `json:"tierVersionId"`
	PriceVersionID string          `json:"priceVersionId"`
	State          string          `json:"state"`
	Draft          TierConfigDraft `json:"draft"`
	Margin         *MarginCheck    `json:"margin"`
	CostVerified   bool            `json:"costVerified"`
	Missing        []MissingItem   `json:"missing"`
	Published      *TierRelease    `json:"published,omitempty"`
	CreatedAt      time.Time       `json:"createdAt"`
	PublishedAt    *time.Time      `json:"publishedAt"`
}
type PackagePriceDraft struct {
	Code            string `json:"code"`
	Currency        string `json:"currency"`
	AmountMinor     string `json:"amountMinor"`
	Credits         string `json:"credits"`
	ExchangeRateCNY string `json:"exchangeRateCny"`
	ChannelFeeRatio string `json:"channelFeeRatio"`
	EvidenceRef     string `json:"evidenceRef"`
}
type PackagePrice struct {
	ID          string            `json:"id"`
	Version     string            `json:"version"`
	BaseVersion string            `json:"baseVersion"`
	State       string            `json:"state"`
	Draft       PackagePriceDraft `json:"draft"`
	CreatedAt   time.Time         `json:"createdAt"`
	PublishedAt *time.Time        `json:"publishedAt"`
}
type PriceRecordKind string

const (
	CapabilityRecord PriceRecordKind = "capability"
	TierRecord       PriceRecordKind = "capability_tier"
	AssignmentRecord PriceRecordKind = "model_tier_assignment"
	RouteRecord      PriceRecordKind = "route"
	PriceRecord      PriceRecordKind = "tier_price"
)

type VersionRef struct {
	ID, VersionID string
	Revision      int64
}
type PricingVersionHead struct {
	ObjectID        string
	Version, Latest int
	State           string
	PreviousID      *string
	PreviousVersion *int
}
type TierIdentity struct {
	Revision                 int64
	CapabilityCode, TierCode string
}
type CapabilityPublication struct {
	Revision    int64
	PublishedID *string
}
type CostEvidence struct {
	Cost                                                                                     json.RawMessage
	TargetID, Kind, State, Capability, Provider, Model, AccountRef, Region                   string
	InputCapabilityContains, OutputCapabilityContains, InputTierContains, OutputTierContains bool
}
type ReleaseModelVersions struct{ AssignmentVersionID, RouteVersionID string }
type CurrentTierPrice struct{ VersionID, Credits *string }
type PackageVersions struct{ Base, Latest int }
type PricingStore interface {
	platformconfig.ReadStore
	FindSharedCapability(context.Context, string, string, json.RawMessage) (VersionRef, bool, error)
	AppendCapabilityDraft(context.Context, string, string, json.RawMessage, string, time.Time) (VersionRef, error)
	AppendTierDraft(context.Context, string, string, string, json.RawMessage, string, time.Time) (VersionRef, error)
	AppendTierPriceDraft(context.Context, string, string, string, string, time.Time) (VersionRef, error)
	AppendAssignmentDraft(context.Context, string, TierModelDraft, string, time.Time) (VersionRef, error)
	AppendRouteDraft(context.Context, string, string, string, string, TierModelDraft, string, time.Time) (VersionRef, error)
	ReadPricingVersion(context.Context, PriceRecordKind, string) (PricingVersionHead, error)
	PublishPricingVersion(context.Context, PriceRecordKind, string, PricingVersionHead, string, time.Time) error
	ReadTierIdentity(context.Context, string) (TierIdentity, error)
	TierCodeExists(context.Context, string, string) (bool, error)
	InsertTierRelease(context.Context, string, VersionRef, VersionRef, VersionRef, string, time.Time) error
	VerificationExists(context.Context, string) (bool, error)
	AttachReleaseModel(context.Context, string, string, string, string) error
	ReadTierRelease(context.Context, string) (TierRelease, error)
	ReadCostEvidence(context.Context, string, json.RawMessage, json.RawMessage) (CostEvidence, bool, error)
	RouteEvidenceMatches(context.Context, string, string, string) (bool, error)
	ReadPublishedPackages(context.Context, []string) ([]PackagePriceDraft, error)
	ReadLatestReleaseIDs(context.Context) ([]string, error)
	ReadPublishedReleaseID(context.Context, string) (string, bool, error)
	ReadTierHistoryIDs(context.Context, string) ([]string, error)
	LockCapabilityPublication(context.Context, string) (CapabilityPublication, error)
	ReadReleaseCapability(context.Context, string) (VersionRef, error)
	ReadSharedCapabilityFacts(context.Context, string, string, json.RawMessage) (bool, bool, error)
	LockTierRevision(context.Context, string) (int64, error)
	LockTierRoutingAndPrices(context.Context, string) error
	ReadCurrentTierPrice(context.Context, string) (CurrentTierPrice, error)
	ReadReleaseModelVersions(context.Context, string) ([]ReleaseModelVersions, error)
	DisableRemovedCandidates(context.Context, string, string, time.Time) error
	MarkReleasePublished(context.Context, string, string, time.Time) error
	ReadPackageVersions(context.Context, string, string) (PackageVersions, error)
	InsertPackageDraft(context.Context, string, int, int, PackagePriceDraft, string, time.Time) error
	ReadPackage(context.Context, string, bool) (PackagePrice, error)
	ReadPackageVersion(context.Context, string, string, int) (PackagePrice, error)
	ReadPackagePrices(context.Context) ([]PackagePrice, error)
	HasUnreleasedActiveTier(context.Context) (bool, error)
	ReadActiveReleaseIDs(context.Context) ([]string, error)
	MarkPackagePublished(context.Context, string, string, time.Time) error
}
