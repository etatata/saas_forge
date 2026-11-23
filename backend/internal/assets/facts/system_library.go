package facts

import (
	"context"
	"encoding/json"
	"time"

	"dianying.local/backend/internal/filevault"
)

type SystemAssetScope struct {
	Browsable          bool     `json:"browsable"`
	Previewable        bool     `json:"previewable"`
	GenerationPurposes []string `json:"generationPurposes"`
}
type SystemAssetImport struct {
	Name        string
	Kind        string
	ContentType string
	RightsBasis string
	EvidenceRef string
	Scope       SystemAssetScope
}
type PlatformSystemAsset struct {
	ID                 string           `json:"id"`
	Name               string           `json:"name"`
	Kind               string           `json:"kind"`
	FileID             string           `json:"fileId"`
	ContentType        string           `json:"contentType"`
	SHA256             string           `json:"sha256"`
	ByteSize           int64            `json:"byteSize"`
	Media              filevault.Media  `json:"media"`
	RightsBasis        string           `json:"rightsBasis"`
	EvidenceRef        string           `json:"evidenceRef"`
	Scope              SystemAssetScope `json:"scope"`
	Status             string           `json:"status"`
	Listed             bool             `json:"listed"`
	SortOrder          int              `json:"sortOrder"`
	Revision           int64            `json:"revision"`
	LatestVersion      int              `json:"latestVersion"`
	LatestVersionID    *string          `json:"latestVersionId"`
	PublishedVersionID *string          `json:"publishedVersionId"`
	CreatedBy          string           `json:"createdBy"`
	CreatedAt          time.Time        `json:"createdAt"`
	ArchivedAt         *time.Time       `json:"archivedAt"`
	ArchiveReason      *string          `json:"archiveReason"`
	ArchivedBy         *string          `json:"archivedBy"`
}
type SystemAssetVersionDraft struct {
	Name    string           `json:"name"`
	Kind    string           `json:"kind"`
	FileID  string           `json:"fileId"`
	Scope   SystemAssetScope `json:"scope"`
	License map[string]any   `json:"license"`
}

func (s SystemAssetScope) Normalized() (SystemAssetScope, bool) {
	out := SystemAssetScope{Browsable: s.Browsable, Previewable: s.Previewable, GenerationPurposes: []string{}}
	for _, p := range s.GenerationPurposes {
		if p != "marketing" {
			return out, false
		}
		if len(out.GenerationPurposes) == 0 {
			out.GenerationPurposes = append(out.GenerationPurposes, p)
		}
	}
	return out, true
}

type SystemAssetVersion struct {
	Version int
	State   string
}
type SystemLibraryStore interface {
	RegisterPlatformFile(context.Context, filevault.PlatformFile, time.Time) (string, error)
	InsertAsset(context.Context, string, string, SystemAssetImport, SystemAssetScope, string, time.Time) error
	ReadAsset(context.Context, string, bool) (PlatformSystemAsset, error)
	Audit(context.Context, string, any, string, map[string]any) error
	UpdateScope(context.Context, string, SystemAssetScope, time.Time) error
	SetListing(context.Context, string, bool, int, time.Time) error
	ReadActiveHead(context.Context, string) (int, error)
	InsertVersion(context.Context, string, string, int, SystemAssetVersionDraft, json.RawMessage, json.RawMessage, string, time.Time) error
	ReadVersion(context.Context, string, string) (SystemAssetVersion, error)
	PublishVersion(context.Context, string, string, time.Time) error
	AdvancePublishedHead(context.Context, string, string, int, time.Time) error
	Archive(context.Context, string, string, string, time.Time) error
	ListAssets(context.Context) ([]PlatformSystemAsset, error)
}
