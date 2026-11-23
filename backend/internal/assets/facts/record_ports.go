package facts

import (
	"context"
	"errors"
	"time"
)

var ErrAbsent = errors.New("asset fact absent")

// MaterialRecords contains facts and writes used within an authorized transaction.
type MaterialRecords interface {
	UploadForVersion(ctx context.Context, workspace string, version string, upload *string) error
	SelectPurpose(ctx context.Context, id string, workspace string, version string, purpose string, user string) (int64, error)
	AddTag(ctx context.Context, id string, workspace string, version string, tag string) (int64, error)
	FindFolder(ctx context.Context, workspace string, name string, id *string) error
	InsertFolder(ctx context.Context, id string, workspace string, name string, user string) (int64, error)
	FolderExists(ctx context.Context, workspace string, folder string, exists *bool) error
	OrganizationRevision(ctx context.Context, workspace string, version string, revision *int64) error
	SaveOrganization(ctx context.Context, workspace string, version string, folder string, revision int64, updated time.Time) (int64, error)
	DeleteTags(ctx context.Context, workspace string, version string) (int64, error)
	InsertTag(ctx context.Context, id string, workspace string, version string, tag string) (int64, error)
	AppendAudit(ctx context.Context, id string, user string, workspace string, target string, action string) (int64, error)
}

// ProfileRecords contains facts and writes used within an authorized transaction.
type ProfileRecords interface {
	ProfileFileMatches(ctx context.Context, workspace string, profile string, version string, file string, matches *bool) error
	CurrentSelection(ctx context.Context, workspace string, project string, profile string, snapshot *string) error
	ReadyImage(ctx context.Context, workspace string, version string, ready *bool) error
	InsertSnapshot(ctx context.Context, id string, workspace string, project string, revision int64, profile string, version string, data []byte) (int64, error)
	SelectSnapshot(ctx context.Context, workspace string, project string, profile string, snapshot string) (int64, error)
	FindReceipt(ctx context.Context, workspace string, user string, operation string, key string, hash *string, response *[]byte) error
	InsertReceipt(ctx context.Context, workspace string, user string, operation string, key string, hash string, response []byte) (int64, error)
	InsertProfile(ctx context.Context, id string, workspace string, user string, kind string, name string) (int64, error)
	LockProfile(ctx context.Context, workspace string, profile string, kind *string, name *string, revision *int64) error
	ProfileBrandExists(ctx context.Context, workspace string, brand string, exists *bool) error
	ProfileStoreExists(ctx context.Context, workspace string, store string, exists *bool) error
	InsertProfileVersion(ctx context.Context, id string, workspace string, profile string, revision int64, data []byte) (int64, error)
	InsertProfileFile(ctx context.Context, workspace string, profileVersion string, file string, role string, position int) (int64, error)
	AdvanceProfile(ctx context.Context, revision int64, name string, workspace string, profile string) (int64, error)
}

// CharacterRecords contains facts and writes used within an authorized transaction.
type CharacterRecords interface {
	ReadyMedia(ctx context.Context, workspace string, version string, kind string, ready *bool) error
	InsertCharacterVersion(ctx context.Context, id string, workspace string, character string, revision int64, name string, image string, voice *string, user string, created time.Time) (int64, error)
	InsertCharacter(ctx context.Context, id string, workspace string, name string, user string, created time.Time) (int64, error)
	LockCharacterRevision(ctx context.Context, workspace string, character string, revision *int64) error
	AdvanceCharacter(ctx context.Context, workspace string, character string, name string, revision int64, updated time.Time) (int64, error)
	ReadCharacter(ctx context.Context, workspace string, character string, id *string, name *string, revision *string, version *string, versionRevision *string, versionName *string, image *string, voice **string, created *time.Time) error
	CharacterFileMatches(ctx context.Context, workspace string, character string, version string, matches *bool) error
}

// LicenseRecords contains facts and writes used within an authorized transaction.
type LicenseRecords interface {
	HasDerivationCycle(ctx context.Context, workspace string, parentType string, parent string, maxDepth int, child string, cycle *bool) error
	HasFileLicense(ctx context.Context, workspace string, child string, licensed *bool) error
	InsertDerivation(ctx context.Context, workspace string, child string, parentType string, parent string, created time.Time) (int64, error)
	RevokeLicense(ctx context.Context, workspace string, license string, revoked time.Time, user string) (int64, error)
	LicenseExists(ctx context.Context, workspace string, license string, exists *bool) error
	InsertRequirement(ctx context.Context, workspace string, project string, subjectType string, subject string, purpose string, region string, user string, created time.Time) (int64, error)
	DeleteRequirement(ctx context.Context, workspace string, project string, subjectTypes []string, subject string, purpose string, region string) (int64, error)
	ReplaceStoryboardRequirements(ctx context.Context, workspace string, project string, requirements []LicenseRequirement, user string, created time.Time) error
	InsertLicenseCheck(ctx context.Context, id string, workspace string, project string, revision int64, digest string, passed bool, items []byte, user string, checked time.Time) (int64, error)
	InsertLicenseConfirmation(ctx context.Context, workspace string, check string, user string, confirmed time.Time) (int64, error)
	HasConfirmedCheck(ctx context.Context, workspace string, project string, revision int64, digest string, confirmed *bool) error
}

// SystemReferenceRecords contains facts and writes used within an authorized transaction.
type SystemReferenceRecords interface {
	PreviewSystemAsset(ctx context.Context, asset string, status *string, listed *bool, previewable *bool, file *string) error
	SystemAssetPolicy(ctx context.Context, asset string, lock bool, status *string, file *string, purposes *[]byte) error
	SystemVersionPolicy(ctx context.Context, asset string, version string, status *string, file *string, scope *[]byte, license *[]byte, currentPurposes *[]byte) error
	SystemAssetListed(ctx context.Context, asset string, listed *bool) error
	SystemPublishedVersion(ctx context.Context, asset string, version *string) error
	InsertSystemReference(ctx context.Context, workspace string, project string, asset string, version string, file string, purpose string, user string, created time.Time, selectedBy *string, selectedAt *time.Time) error
	FindSystemReference(ctx context.Context, workspace string, project string, asset string, purpose string, version *string, file *string, selectedBy *string, selectedAt *time.Time) error
}
