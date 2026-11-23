package facts

import (
	"context"
	"time"

	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
)

type AssetFilter struct {
	Cursor      string
	State       string
	Tag         string
	ContentType string
	Query       string
	FolderID    string
	Limit       int
}

type SystemAssetPosition struct {
	Asset   SystemAsset
	Created time.Time
}
type Projects interface {
	LoadProject(context.Context, string, string, bool) (string, int64, error)
	CreateProject(context.Context, string, string, string, string) (string, bool, error)
	StaleStoryboard(context.Context, string, string, int64) (bool, error)
	ListProjectIDs(context.Context, string, string, string, int) ([]string, *string, error)
	AdoptProject(context.Context, string, string, func(int64) (bool, error)) error
}
type Store interface {
	QuoteReviewReader
	MaterialRecords
	ProfileRecords
	CharacterRecords
	LicenseRecords
	SystemReferenceRecords
	Projects
	LoadProfileFiles(context.Context, string, string) ([]ProfileFile, error)
	LoadProfileVersion(context.Context, string, string, string) (ProfileVersion, error)
	LoadProfile(context.Context, string, string) (Profile, error)
	LoadProfileSnapshot(context.Context, string, string) (ProfileSnapshot, error)
	LicenseSubjectExists(context.Context, string, string, string) (bool, error)
	LicenseParents(context.Context, string, string, string) ([]LicenseSubject, error)
	ProjectSystemRefs(context.Context, string, string) ([]SystemRef, error)
	Decorate(context.Context, *filevault.Upload) error
	ListFolders(context.Context, string) ([]MaterialFolder, error)
	MaterialPositions(context.Context, string, AssetFilter, MaterialCursor, int) ([]MaterialCursor, error)
	ProfilePositions(context.Context, string, string, string, string, MaterialCursor, int) ([]MaterialCursor, error)
	SelectionIDs(context.Context, string, string) ([]string, error)
	SubjectLicenses(context.Context, string, string, string, int) ([]License, error)
	ReadLicense(context.Context, string, string) (License, error)
	InsertLicense(context.Context, string, string, string, string, string, string, string, string, time.Time, time.Time, string, string, time.Time) (License, error)
	LicenseRequirements(context.Context, string, string) ([]LicenseRequirement, error)
	LatestLicenseCheck(context.Context, string, string) (*ProjectLicenseCheck, error)
	LicenseCheck(context.Context, string, string, string) (ProjectLicenseCheck, error)
	SystemAssetPositions(context.Context, string, string, MaterialCursor, int) ([]SystemAssetPosition, error)
	ProjectSystemAssets(context.Context, string, string) ([]ProjectSystemAsset, error)
	SystemAlternatives(context.Context, string, string, string) ([]SystemAsset, error)
	LockUpload(context.Context, string, string, string) (filevault.Record, error)
	LocalReader(context.Context, filevault.ObjectStore, string, string) (filevault.ReadHandle, error)
	PlatformReader(context.Context, filevault.ObjectStore, string) (filevault.ReadHandle, error)
}
type Transactions func(context.Context, identity.Session, string, func(Store) error) error
type Config struct {
	Transactions   Transactions
	UploadHooks    func(identity.Session) filevault.Hooks
	MerchantOrigin string
}
