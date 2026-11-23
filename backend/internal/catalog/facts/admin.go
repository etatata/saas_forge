package facts

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

type MissingItem struct {
	Code  string `json:"code"`
	Field string `json:"field,omitempty"`
}
type Workflow struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}
type SkillVersionRecord struct {
	ID      string `json:"id"`
	SkillID string `json:"skillId"`
	Version int    `json:"version"`
	State   string `json:"state"`
	SkillDraft
	CreatedBy   string     `json:"createdBy"`
	CreatedAt   time.Time  `json:"createdAt"`
	PublishedBy *string    `json:"publishedBy"`
	PublishedAt *time.Time `json:"publishedAt"`
}
type SkillSummary struct {
	ID                 string    `json:"id"`
	Code               string    `json:"code"`
	Name               string    `json:"name"`
	Status             string    `json:"status"`
	Revision           string    `json:"revision"`
	Workflow           *string   `json:"workflow"`
	LatestVersion      int       `json:"latestVersion"`
	LatestVersionID    string    `json:"latestVersionId"`
	PublishedVersion   *int      `json:"publishedVersion"`
	PublishedVersionID *string   `json:"publishedVersionId"`
	Publication        string    `json:"publication"`
	UpdatedAt          time.Time `json:"updatedAt"`
}
type PageInfo struct {
	NextCursor *string `json:"nextCursor"`
}
type SkillPage struct {
	Items    []SkillSummary `json:"items"`
	PageInfo PageInfo       `json:"pageInfo"`
}
type SkillQuery struct {
	Search      string
	Publication string
	Cursor      string
	Limit       int
}
type Publication struct {
	ID               string    `json:"id"`
	FromVersionID    *string   `json:"fromVersionId"`
	FromVersion      *int      `json:"fromVersion"`
	ToVersionID      string    `json:"toVersionId"`
	ToVersion        int       `json:"toVersion"`
	PublishedBy      string    `json:"publishedBy"`
	PublishedByEmail *string   `json:"publishedByEmail"`
	PublishedAt      time.Time `json:"publishedAt"`
}
type SkillDetail struct {
	Skill        SkillSummary        `json:"skill"`
	Latest       SkillVersionRecord  `json:"latest"`
	Published    *SkillVersionRecord `json:"published"`
	Publications []Publication       `json:"publications"`
}
type InputView struct {
	Key      string `json:"key"`
	Kind     string `json:"kind"`
	Required bool   `json:"required"`
	Label    string `json:"label"`
}
type ConfirmationView struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}
type LocaleView struct {
	Locale        string             `json:"locale"`
	Name          string             `json:"name"`
	Description   string             `json:"description"`
	Inputs        []InputView        `json:"inputs"`
	Confirmations []ConfirmationView `json:"confirmations"`
}
type Readiness struct {
	Publishable bool          `json:"publishable"`
	Missing     []MissingItem `json:"missing"`
}
type SkillPreview struct {
	Skill     SkillSummary       `json:"skill"`
	Version   SkillVersionRecord `json:"version"`
	Locales   []LocaleView       `json:"locales"`
	Readiness Readiness          `json:"readiness"`
}
type CapabilityOption struct {
	Code      string  `json:"code"`
	Name      *string `json:"name"`
	Status    string  `json:"status"`
	Published bool    `json:"published"`
}
type SkillOptions struct {
	ProductionProfilePresets []ProductionProfile `json:"productionProfilePresets,omitempty"`
	EnabledLocales           []string            `json:"enabledLocales"`
	SupportedLocales         []string            `json:"supportedLocales"`
	Workflows                []Workflow          `json:"workflows"`
	Capabilities             []CapabilityOption  `json:"capabilities"`
}
type VerificationInput struct {
	ObjectKind   string          `json:"objectKind"`
	ObjectID     string          `json:"objectId"`
	Capability   string          `json:"capabilityCode"`
	Provider     string          `json:"provider"`
	AccountRef   string          `json:"accountRef"`
	Region       string          `json:"region"`
	Model        string          `json:"model"`
	RequestID    string          `json:"requestId"`
	ExternalID   string          `json:"externalId"`
	InputSpec    json.RawMessage `json:"inputSpec"`
	OutputSpec   json.RawMessage `json:"outputSpec"`
	RecoverySpec json.RawMessage `json:"recoverySpec"`
	Usage        json.RawMessage `json:"usage"`
	Cost         json.RawMessage `json:"cost"`
	State        string          `json:"state"`
	EvidenceRef  string          `json:"evidenceRef"`
}
type Verification struct {
	ID           string          `json:"id"`
	ObjectKind   string          `json:"objectKind"`
	ObjectID     string          `json:"objectId"`
	Capability   string          `json:"capabilityCode"`
	Provider     string          `json:"provider"`
	AccountRef   string          `json:"accountRef"`
	Region       string          `json:"region"`
	Model        string          `json:"model"`
	RequestID    string          `json:"requestId"`
	ExternalID   string          `json:"externalId"`
	InputSpec    json.RawMessage `json:"inputSpec"`
	OutputSpec   json.RawMessage `json:"outputSpec"`
	RecoverySpec json.RawMessage `json:"recoverySpec"`
	Usage        json.RawMessage `json:"usage"`
	Cost         json.RawMessage `json:"cost"`
	State        string          `json:"state"`
	EvidenceRef  string          `json:"evidenceRef"`
	VerifiedBy   string          `json:"verifiedBy"`
	VerifiedAt   time.Time       `json:"verifiedAt"`
}
type TemplateDependency struct {
	ID      string `json:"id"`
	Code    string `json:"code"`
	Status  string `json:"status"`
	Version int    `json:"version"`
}
type SkillStatusResult struct {
	SkillID      string               `json:"skillId"`
	Status       string               `json:"status"`
	Revision     string               `json:"revision"`
	Dependencies []TemplateDependency `json:"templateDependencies"`
}
type ContentLicense struct {
	RightsBasis string    `json:"rightsBasis"`
	EvidenceRef string    `json:"evidenceRef"`
	Purposes    []string  `json:"purposes"`
	ValidFrom   time.Time `json:"validFrom"`
	ValidUntil  time.Time `json:"validUntil"`
}
type ContentDraft struct {
	ProductionProfileKey *string           `json:"productionProfileKey,omitempty"`
	Title                map[string]string `json:"title"`
	Category             string            `json:"category"`
	SkillID              string            `json:"skillId"`
	SkillVersionID       string            `json:"skillVersionId"`
	HotFrom              *time.Time        `json:"hotFrom"`
	HotUntil             *time.Time        `json:"hotUntil"`
	License              ContentLicense    `json:"license"`
	AssetFileIDs         []string          `json:"assetFileIds"`
}
type ContentVersion struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
	State   string `json:"state"`
	ContentDraft
}
type ContentDetail struct {
	ID          string           `json:"id"`
	Code        string           `json:"code"`
	Status      string           `json:"status"`
	Revision    string           `json:"revision"`
	Listed      bool             `json:"listed"`
	SortOrder   int              `json:"sortOrder"`
	PublishedID *string          `json:"publishedVersionId"`
	Latest      ContentVersion   `json:"latest"`
	Versions    []ContentVersion `json:"versions"`
}

func (l ContentLicense) Valid(now time.Time, purpose string) bool {
	return slices.Contains([]string{"self_owned", "synthetic"}, l.RightsBasis) && strings.TrimSpace(l.EvidenceRef) != "" && len(l.EvidenceRef) <= 255 && slices.Contains(l.Purposes, purpose) && !now.Before(l.ValidFrom) && now.Before(l.ValidUntil)
}

type SkillSummaryRecord struct {
	Summary SkillSummary
	Display map[string]SkillDisplay
}
type SkillState struct {
	Code, Status     string
	Revision         int64
	Latest           int
	PublishedID      *string
	PublishedVersion *int
}
type SkillListFilter struct {
	Search, Publication string
	Limit               int
	CursorAt            *time.Time
	CursorID            string
}
type CapabilityDependency struct {
	Code                                               string
	Published, Routed, RoutedTierPriced, AnyTierPriced bool
}

type CapabilityReader interface {
	ReadCapabilityDependencies(context.Context, string) ([]CapabilityDependency, error)
}

type AdminStore interface {
	PricingStore
	CapabilityReader
	ReadSkillSummaries(context.Context, SkillListFilter) ([]SkillSummaryRecord, error)
	ReadSkillSummary(context.Context, string) (SkillSummaryRecord, error)
	ReadSkillVersion(context.Context, string, string) (SkillVersionRecord, error)
	ReadPublications(context.Context, string) ([]Publication, error)
	ReadCapabilityOptions(context.Context) ([]CapabilityOption, error)
	LockSkill(context.Context, string) (SkillState, error)
	LockDependencies(context.Context, string) error
	ReadCapabilityIDs(context.Context, []string) (map[string]string, error)
	InsertSkill(context.Context, string, string, string, time.Time) (bool, error)
	InsertSkillVersion(context.Context, string, string, int, SkillDraft, []string, string, time.Time) error
	AdvanceSkillDraft(context.Context, string, int, time.Time) error
	PublishSkillVersion(context.Context, string, string, time.Time) error
	AdvanceSkillPublication(context.Context, string, string, time.Time) error
	AppendSkillPublication(context.Context, string, string, *string, *int, string, int, string, time.Time) error
	Audit(context.Context, string, string, string, map[string]any) error
	InsertVerification(context.Context, string, VerificationInput, string, time.Time) error
	ReadVerification(context.Context, string) (Verification, error)
	ReadVerifications(context.Context, string) ([]Verification, error)
	UpdateSkillStatus(context.Context, string, string, time.Time) error
	ReadTemplateDependencies(context.Context, string) ([]TemplateDependency, error)
	ReadContent(context.Context, string, bool) (ContentDetail, error)
	ReadContentHeadVersion(context.Context, string) (int, error)
	ReadContentIDs(context.Context) ([]string, error)
	ContentCodeExists(context.Context, string) (bool, error)
	SkillVersionPublished(context.Context, string, string) (bool, error)
	SaveContentDraft(context.Context, string, ContentDraft, string, time.Time) (string, error)
	HasPermission(context.Context, string, string) (bool, error)
	ReadSkillStatusShared(context.Context, string) (string, error)
	TemplateAssetUsable(context.Context, string) (bool, error)
	PublishContent(context.Context, string, string, string, time.Time) error
	SetContentListing(context.Context, string, bool, int, time.Time) error
}
