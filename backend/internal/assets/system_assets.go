package assets

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/filevault"

	"dianying.local/backend/internal/identity"
)

var (
	ErrSystemAssetsClosed        = errors.New("system assets are closed")
	ErrSystemAssetArchived       = errors.New("system asset archived")
	ErrSystemAssetNotPreviewable = errors.New("system asset preview not allowed")
	ErrSystemAssetNotUsable      = errors.New("system asset not usable for generation")
)

// SystemAssetsOpen is the platform switch. It stays closed unless SYSTEM_ASSETS_ENABLED
// is exactly "true"; every list, preview, selection and generation gate reads it again.
func SystemAssetsOpen() bool { return os.Getenv("SYSTEM_ASSETS_ENABLED") == "true" }

// SystemAsset is the merchant view; rights evidence and storage stay platform-side.

type SystemAssetSelection struct {
	ProjectID string `json:"projectId"`
	Purpose   string `json:"purpose"`
}

// ProjectSystemAsset is one append-only reference with the asset's current state.
// State is usable, archived, not_usable or closed; alternatives are listed only when not usable.

func (s *Service) ListSystemAssets(ctx context.Context, session identity.Session, wid, kind, query, cursor string, limit int) (SystemAssetPage, error) {
	out := SystemAssetPage{Items: []SystemAsset{}}
	query = strings.TrimSpace(query)
	if (kind != "" && !validSystemKind(kind)) || limit < 1 || limit > 100 || !utf8.ValidString(query) || utf8.RuneCountInString(query) > 100 || len(cursor) > 1024 {
		return out, identity.ErrInvalid
	}
	err := s.with(ctx, session, wid, func(tx Store) error {
		if !SystemAssetsOpen() {
			return nil
		}
		out.Open = true
		b, _ := json.Marshal([]string{"system_assets", kind, query})
		digest := sha256.Sum256(b)
		fingerprint := hex.EncodeToString(digest[:])
		var after materialCursor
		if cursor != "" {
			raw, err := base64.RawURLEncoding.DecodeString(cursor)
			if err != nil || json.Unmarshal(raw, &after) != nil || after.Workspace != wid || after.Filter != fingerprint || !objectKey.MatchString(after.ID) {
				return identity.ErrInvalid
			}
			if _, err := time.Parse(time.RFC3339Nano, after.Created); err != nil {
				return identity.ErrInvalid
			}
		}
		positions, err := tx.SystemAssetPositions(ctx, kind, query, after, limit+1)
		if err != nil {
			return err
		}
		for _, position := range positions {
			if len(out.Items) == limit {
				raw, _ := json.Marshal(after)
				next := base64.RawURLEncoding.EncodeToString(raw)
				out.NextCursor = &next
				break
			}
			out.Items = append(out.Items, position.Asset)
			after = materialCursor{Workspace: wid, ID: position.Asset.ID, Created: position.Created.UTC().Format(time.RFC3339Nano), Filter: fingerprint}
		}
		return nil
	})
	return out, err
}

// SystemAssetPreview streams the exact file through the authenticated proxy. The
// session, membership, switch, status and preview scope are checked before and
// after reading, so archive or scope withdrawal takes effect on the next request.
func (s *Service) SystemAssetPreview(ctx context.Context, session identity.Session, wid, id string) ([]byte, string, error) {
	if !objectKey.MatchString(id) {
		return nil, "", identity.ErrInvalid
	}
	var mime string
	var reader filevault.ReadHandle
	check := func(tx Store) error {
		if !SystemAssetsOpen() {
			return ErrSystemAssetsClosed
		}
		var status, fileID string
		var listed bool
		var previewable bool
		err := tx.PreviewSystemAsset(ctx, id, &status, &listed, &previewable, &fileID)
		switch {
		case errors.Is(err, facts.ErrAbsent):
			return identity.ErrNotFound
		case err != nil:
			return err
		case status != "active":
			return ErrSystemAssetArchived
		case !listed:
			return ErrSystemAssetArchived
		case !previewable:
			return ErrSystemAssetNotPreviewable
		}
		reader, err = tx.PlatformReader(ctx, s.store, fileID)
		mime = reader.ContentType
		return err
	}
	if err := s.with(ctx, session, wid, check); err != nil {
		return nil, "", err
	}
	raw, err := reader.Read()
	if err != nil {
		return nil, "", err
	}
	if err := s.with(ctx, session, wid, check); err != nil {
		return nil, "", err
	}
	return raw, mime, nil
}

// systemAssetResult evaluates one system asset reference with the same result
// vocabulary as license items: valid, closed, subject_missing, archived or not_usable.
func systemAssetResult(ctx context.Context, tx Store, assetID, purpose string, lock bool) (string, string, error) {
	if !SystemAssetsOpen() {
		return "closed", "", nil
	}
	var status, file string
	var raw []byte
	err := tx.SystemAssetPolicy(ctx, assetID, lock, &status, &file, &raw)
	if errors.Is(err, facts.ErrAbsent) {
		return "subject_missing", "", nil
	}
	if err != nil {
		return "", "", err
	}
	var purposes []string
	if err := json.Unmarshal(raw, &purposes); err != nil {
		return "", "", err
	}
	switch {
	case status != "active":
		return "archived", file, nil
	case !slices.Contains(purposes, purpose):
		return "not_usable", file, nil
	}
	return "valid", file, nil
}

// Adopted projects evaluate the immutable version they selected. Ordinary
// listing changes therefore do not invalidate old projects; archive or a
// version-level license/scope failure still blocks a new submission.
func systemAssetVersionResult(ctx context.Context, tx Store, assetID, versionID, purpose string, now time.Time) (string, string, error) {
	if !SystemAssetsOpen() {
		return "closed", "", nil
	}
	var status, file string
	var scope, license, currentPurposes []byte
	err := tx.SystemVersionPolicy(ctx, assetID, versionID, &status, &file, &scope, &license, &currentPurposes)
	if errors.Is(err, facts.ErrAbsent) {
		return "subject_missing", "", nil
	}
	if err != nil {
		return "", "", err
	}
	if status != "active" {
		return "archived", file, nil
	}
	var sc struct {
		GenerationPurposes []string `json:"generationPurposes"`
	}
	if err := json.Unmarshal(scope, &sc); err != nil {
		return "", "", err
	}
	var current []string
	if err := json.Unmarshal(currentPurposes, &current); err != nil {
		return "", "", err
	}
	var li struct {
		RightsBasis string    `json:"rightsBasis"`
		EvidenceRef string    `json:"evidenceRef"`
		Purposes    []string  `json:"purposes"`
		ValidFrom   time.Time `json:"validFrom"`
		ValidUntil  time.Time `json:"validUntil"`
	}
	if err := json.Unmarshal(license, &li); err != nil {
		return "", "", err
	}
	if !slices.Contains(sc.GenerationPurposes, purpose) || !slices.Contains(current, purpose) || !slices.Contains(li.Purposes, purpose) || li.RightsBasis == "" || li.EvidenceRef == "" || now.Before(li.ValidFrom) || !now.Before(li.ValidUntil) {
		return "not_usable", file, nil
	}
	return "valid", file, nil
}

// SelectSystemAsset appends a reference to the exact file version for one purpose.
// Repeating the same selection returns the original reference with created=false.
func (s *Service) SelectSystemAsset(ctx context.Context, session identity.Session, wid, id string, in SystemAssetSelection) (SystemAssetReference, bool, error) {
	if !objectKey.MatchString(id) || !objectKey.MatchString(in.ProjectID) || in.Purpose != "marketing" {
		return SystemAssetReference{}, false, identity.ErrInvalid
	}
	out := SystemAssetReference{ProjectID: in.ProjectID, AssetID: id, Purpose: in.Purpose}
	created := false
	err := s.with(ctx, session, wid, func(tx Store) error {
		result, file, err := systemAssetResult(ctx, tx, id, in.Purpose, true)
		if err != nil {
			return err
		}
		switch result {
		case "closed":
			return ErrSystemAssetsClosed
		case "subject_missing":
			return identity.ErrNotFound
		case "archived":
			return ErrSystemAssetArchived
		case "not_usable":
			return ErrSystemAssetNotUsable
		}
		if _, err := s.projectRevision(ctx, tx, wid, in.ProjectID, true); err != nil {
			return err
		}
		var listed bool
		if err := tx.SystemAssetListed(ctx, id, &listed); err != nil {
			return err
		}
		if !listed {
			return ErrSystemAssetArchived
		}
		out.FileID = file
		if err := tx.SystemPublishedVersion(ctx, id, &out.VersionID); err != nil {
			return err
		}
		now := s.now().UTC().Truncate(time.Microsecond)
		err = tx.InsertSystemReference(ctx, wid, in.ProjectID, id, out.VersionID, file, in.Purpose, session.UserID, now, &out.SelectedBy, &out.SelectedAt)
		if errors.Is(err, facts.ErrAbsent) {
			err = tx.FindSystemReference(ctx, wid, in.ProjectID, id, in.Purpose, &out.VersionID, &out.FileID, &out.SelectedBy, &out.SelectedAt)
			out.SelectedAt = out.SelectedAt.UTC()
			return err
		}
		if err != nil {
			return err
		}
		out.SelectedAt = out.SelectedAt.UTC()
		created = true
		return assetAudit(ctx, tx, session, wid, in.ProjectID, "project.system_asset.select")
	})
	return out, created, err
}

func evaluateSystemRefs(ctx context.Context, tx Store, refs []systemRef, at time.Time) ([]LicenseItem, bool, error) {
	items := []LicenseItem{}
	passed := true
	for _, r := range refs {
		result, _, err := systemAssetVersionResult(ctx, tx, r.AssetID, r.VersionID, r.Purpose, at)
		if err != nil {
			return nil, false, err
		}
		passed = passed && result == "valid"
		items = append(items, LicenseItem{SubjectType: "system_asset", SubjectID: r.AssetID, Purpose: r.Purpose, Region: "", Result: result, Via: []LicenseSubject{}})
	}
	return items, passed, nil
}

// ListProjectSystemAssets lists the project's references, flags those that can no
// longer be used and offers same-kind assets that are currently browsable and usable.
func (s *Service) ListProjectSystemAssets(ctx context.Context, session identity.Session, wid, project string) (ProjectSystemAssets, error) {
	if !objectKey.MatchString(project) {
		return ProjectSystemAssets{}, identity.ErrInvalid
	}
	out := ProjectSystemAssets{ProjectID: project, Items: []ProjectSystemAsset{}}
	err := s.with(ctx, session, wid, func(tx Store) error {
		if _, err := s.projectRevision(ctx, tx, wid, project, false); err != nil {
			return err
		}
		out.Open = SystemAssetsOpen()
		var err error
		out.Items, err = tx.ProjectSystemAssets(ctx, wid, project)
		if err != nil {
			return err
		}
		for i := range out.Items {
			item := &out.Items[i]
			result, _, err := systemAssetVersionResult(ctx, tx, item.AssetID, item.VersionID, item.Purpose, s.now().UTC())
			if err != nil {
				return err
			}
			item.State = result
			if result == "valid" {
				item.State = "usable"
			}
			if result != "archived" && result != "not_usable" {
				continue
			}
			item.Alternatives, err = tx.SystemAlternatives(ctx, item.Kind, item.Purpose, item.AssetID)
			if err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

type SystemAsset = facts.SystemAsset

type SystemAssetPage = facts.SystemAssetPage

type SystemAssetReference = facts.SystemAssetReference

type ProjectSystemAsset = facts.ProjectSystemAsset

type ProjectSystemAssets = facts.ProjectSystemAssets

type systemRef = facts.SystemRef
