package facts

import (
	"encoding/json"
	"time"

	"dianying.local/backend/internal/filevault"
)

type MaterialFolder struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Revision int64  `json:"revision,omitempty"`
}
type MaterialPage struct {
	Items      []filevault.Upload `json:"items"`
	NextCursor *string            `json:"nextCursor"`
}
type MaterialCursor struct{ Workspace, Created, ID, Filter string }
type ProfileFile struct {
	Role          string `json:"role"`
	FileVersionID string `json:"fileVersionId"`
}
type ProfileData struct {
	Name            string     `json:"name"`
	Price           string     `json:"price,omitempty"`
	Currency        string     `json:"currency,omitempty"`
	Description     string     `json:"description,omitempty"`
	SellingPoints   string     `json:"sellingPoints,omitempty"`
	Address         string     `json:"address,omitempty"`
	OpeningHours    string     `json:"openingHours,omitempty"`
	Features        string     `json:"features,omitempty"`
	SalesStatus     string     `json:"salesStatus,omitempty"`
	PromotionEndsAt *time.Time `json:"promotionEndsAt,omitempty"`
	BrandID         string     `json:"brandId,omitempty"`
	StoreIDs        []string   `json:"storeIds,omitempty"`
	BrandColor      string     `json:"brandColor,omitempty"`
}
type Profile struct {
	ID             string          `json:"id"`
	WorkspaceID    string          `json:"workspaceId"`
	Kind           string          `json:"kind"`
	Name           string          `json:"name"`
	Revision       string          `json:"revision"`
	CurrentVersion *ProfileVersion `json:"currentVersion"`
}
type ProfileVersion struct {
	ID            string          `json:"id"`
	ProfileID     string          `json:"profileId"`
	Revision      string          `json:"revision"`
	Data          json.RawMessage `json:"data"`
	Files         []ProfileFile   `json:"files"`
	SchemaVersion int             `json:"schemaVersion"`
}
type ProfileSnapshot struct {
	ID               string          `json:"id"`
	WorkspaceID      string          `json:"workspaceId"`
	ProjectRef       string          `json:"projectRef"`
	ProjectRevision  string          `json:"projectRevision"`
	ProfileID        string          `json:"profileId"`
	ProfileVersionID string          `json:"profileVersionId"`
	Data             json.RawMessage `json:"data"`
	Files            []ProfileFile   `json:"files"`
}
type CharacterVersion struct {
	ID                 string    `json:"id"`
	Revision           string    `json:"revision"`
	Name               string    `json:"name"`
	ImageFileVersionID string    `json:"imageFileVersionId"`
	VoiceFileVersionID *string   `json:"voiceFileVersionId"`
	CreatedAt          time.Time `json:"createdAt"`
}
type Character struct {
	ID             string           `json:"id"`
	Name           string           `json:"name"`
	Revision       string           `json:"revision"`
	CurrentVersion CharacterVersion `json:"currentVersion"`
	Licenses       []License        `json:"licenses"`
}
type CharacterPage struct {
	Items      []Character `json:"items"`
	NextCursor *string     `json:"nextCursor"`
}
type License struct {
	ID          string     `json:"id"`
	SubjectType string     `json:"subjectType"`
	SubjectID   string     `json:"subjectId"`
	RightsBasis *string    `json:"rightsBasis"`
	Purpose     string     `json:"purpose"`
	Scope       *string    `json:"scope"`
	Region      string     `json:"region"`
	StartsAt    time.Time  `json:"startsAt"`
	ExpiresAt   time.Time  `json:"expiresAt"`
	Status      string     `json:"status"`
	State       string     `json:"state"`
	EvidenceRef string     `json:"evidenceRef"`
	RevokedAt   *time.Time `json:"revokedAt"`
	CreatedAt   time.Time  `json:"createdAt"`
}
type LicenseSubject struct {
	SubjectType string `json:"subjectType"`
	SubjectID   string `json:"subjectId"`
}
type LicenseItem struct {
	SubjectType string           `json:"subjectType"`
	SubjectID   string           `json:"subjectId"`
	Purpose     string           `json:"purpose"`
	Region      string           `json:"region"`
	Result      string           `json:"result"`
	LicenseID   *string          `json:"licenseId"`
	Via         []LicenseSubject `json:"via"`
}
type LicenseRequirement struct {
	Sources     []string `json:"sources,omitempty"`
	SubjectType string   `json:"subjectType"`
	SubjectID   string   `json:"subjectId"`
	Purpose     string   `json:"purpose"`
	Region      string   `json:"region"`
}
type ProjectLicenseCheck struct {
	ID                 string        `json:"id"`
	ProjectRevision    string        `json:"projectRevision"`
	RequirementsDigest string        `json:"requirementsDigest"`
	Passed             bool          `json:"passed"`
	Items              []LicenseItem `json:"items"`
	CheckedAt          time.Time     `json:"checkedAt"`
	ConfirmedAt        *time.Time    `json:"confirmedAt"`
}
type ProjectLicenses struct {
	ProjectID          string               `json:"projectId"`
	ProjectRevision    string               `json:"projectRevision"`
	Requirements       []LicenseRequirement `json:"requirements"`
	RequirementsDigest string               `json:"requirementsDigest"`
	LatestCheck        *ProjectLicenseCheck `json:"latestCheck"`
	State              string               `json:"state"`
}
type SystemAsset struct {
	ID                 string          `json:"id"`
	Name               string          `json:"name"`
	Kind               string          `json:"kind"`
	ContentType        string          `json:"contentType"`
	Media              filevault.Media `json:"media"`
	Previewable        bool            `json:"previewable"`
	GenerationPurposes []string        `json:"generationPurposes"`
}
type SystemAssetPage struct {
	Open       bool          `json:"open"`
	Items      []SystemAsset `json:"items"`
	NextCursor *string       `json:"nextCursor"`
}
type SystemAssetReference struct {
	ProjectID  string    `json:"projectId"`
	AssetID    string    `json:"assetId"`
	VersionID  string    `json:"versionId"`
	FileID     string    `json:"fileId"`
	Purpose    string    `json:"purpose"`
	SelectedBy string    `json:"selectedBy"`
	SelectedAt time.Time `json:"selectedAt"`
}
type ProjectSystemAsset struct {
	SystemAssetReference
	Name         string        `json:"name"`
	Kind         string        `json:"kind"`
	State        string        `json:"state"`
	Alternatives []SystemAsset `json:"alternatives"`
}
type ProjectSystemAssets struct {
	ProjectID string               `json:"projectId"`
	Open      bool                 `json:"open"`
	Items     []ProjectSystemAsset `json:"items"`
}
type SystemRef struct{ AssetID, VersionID, Purpose string }
