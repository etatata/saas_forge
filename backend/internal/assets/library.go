package assets

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
)

// SelectPurpose records an explicit intended use only after the immutable file
// version is technically ready. It does not grant generation permission.
func (s *Service) SelectPurpose(ctx context.Context, session identity.Session, wid, uploadID, purpose string) error {
	if purpose != "marketing" {
		return identity.ErrInvalid
	}
	return s.with(ctx, session, wid, func(tx Store) error {
		r, err := s.loadVisible(ctx, tx, wid, uploadID)
		if err != nil {
			return err
		}
		if r.State != "ready" {
			return identity.ErrConflict
		}
		_, err = tx.SelectPurpose(ctx, identity.NewID(), wid, r.VersionID, purpose, session.UserID)
		if err == nil {
			err = assetAudit(ctx, tx, session, wid, uploadID, "asset_purpose_selected")
		}
		return err
	})
}

func (s *Service) ListFolders(ctx context.Context, session identity.Session, wid string) ([]MaterialFolder, error) {
	out := make([]MaterialFolder, 0)
	err := s.with(ctx, session, wid, func(tx Store) error {
		var err error
		out, err = tx.ListFolders(ctx, wid)
		return err
	})
	return out, err
}

func validTag(tag string) bool {
	tag = strings.TrimSpace(tag)
	return tag != "" && len([]rune(tag)) <= 64 && !strings.ContainsFunc(tag, unicode.IsControl)
}

func (s *Service) AddTag(ctx context.Context, session identity.Session, wid, uploadID, tag string) error {
	tag = strings.TrimSpace(tag)
	if !validTag(tag) {
		return identity.ErrInvalid
	}
	return s.with(ctx, session, wid, func(tx Store) error {
		r, err := s.loadVisible(ctx, tx, wid, uploadID)
		if err != nil {
			return err
		}
		_, err = tx.AddTag(ctx, identity.NewID(), wid, r.VersionID, tag)
		return err
	})
}

func (s *Service) CreateFolder(ctx context.Context, session identity.Session, wid, name, key string) (MaterialFolder, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 80 || strings.ContainsFunc(name, unicode.IsControl) || strings.TrimSpace(key) == "" {
		return MaterialFolder{}, identity.ErrInvalid
	}
	var out MaterialFolder
	err := s.with(ctx, session, wid, func(tx Store) error {
		var id string
		if err := tx.FindFolder(ctx, wid, name, &id); err == nil {
			out = MaterialFolder{ID: id, Name: name}
			return nil
		} else if !errors.Is(err, facts.ErrAbsent) {
			return err
		}
		id = identity.NewID()
		_, err := tx.InsertFolder(ctx, id, wid, name, session.UserID)
		if err != nil {
			return err
		}
		out = MaterialFolder{ID: id, Name: name}
		if err = assetAudit(ctx, tx, session, wid, id, "asset_folder_created"); err != nil {
			return err
		}
		return nil
	})
	return out, err
}

func (s *Service) Organize(ctx context.Context, session identity.Session, wid, uploadID string, expected int64, folderID string, tags []string) (Upload, error) {
	if folderID != "" && !objectKey.MatchString(folderID) {
		return Upload{}, identity.ErrInvalid
	}
	if len(tags) > 32 {
		return Upload{}, identity.ErrInvalid
	}
	seen := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		if !validTag(tag) {
			return Upload{}, identity.ErrInvalid
		}
		if _, ok := seen[tag]; ok {
			return Upload{}, identity.ErrInvalid
		}
		seen[tag] = struct{}{}
	}
	var out Upload
	err := s.with(ctx, session, wid, func(tx Store) error {
		r, err := s.loadVisible(ctx, tx, wid, uploadID)
		if err != nil {
			return err
		}
		if folderID != "" {
			var ok bool
			if err = tx.FolderExists(ctx, wid, folderID, &ok); err != nil {
				return err
			}
			if !ok {
				return identity.ErrNotFound
			}
		}
		var current int64
		err = tx.OrganizationRevision(ctx, wid, r.VersionID, &current)
		if errors.Is(err, facts.ErrAbsent) {
			current = 0
		} else if err != nil {
			return err
		}
		if current != expected {
			return identity.ErrConflict
		}
		_, err = tx.SaveOrganization(ctx, wid, r.VersionID, folderID, expected+1, s.now().UTC())
		if err != nil {
			return err
		}
		if _, err = tx.DeleteTags(ctx, wid, r.VersionID); err != nil {
			return err
		}
		for _, tag := range tags {
			if _, err = tx.InsertTag(ctx, identity.NewID(), wid, r.VersionID, tag); err != nil {
				return err
			}
		}
		if err = assetAudit(ctx, tx, session, wid, uploadID, "asset_organized"); err != nil {
			return err
		}
		r, err = s.loadVisible(ctx, tx, wid, uploadID)
		if err != nil {
			return err
		}
		out = r.Upload
		return tx.Decorate(ctx, &out)
	})
	return out, err
}

func (s *Service) Preview(ctx context.Context, session identity.Session, wid, uploadID, versionID string) ([]byte, string, error) {
	var reader filevault.ReadHandle
	var mime string
	err := s.with(ctx, session, wid, func(tx Store) error {
		r, err := s.loadVisible(ctx, tx, wid, uploadID)
		if err != nil {
			return err
		}
		if r.State != "ready" || r.VersionID != versionID {
			return identity.ErrConflict
		}
		mime = r.ContentType
		reader, err = tx.LocalReader(ctx, s.store, wid, versionID)
		return err
	})
	if err != nil {
		return nil, "", err
	}
	raw, err := reader.Read()
	if err != nil {
		return nil, "", err
	}
	if err = s.with(ctx, session, wid, func(Store) error { return nil }); err != nil {
		return nil, "", err
	}
	return raw, mime, nil
}
func (s *Service) RetryRejected(ctx context.Context, session identity.Session, wid, id string) (Upload, error) {
	return s.vault(session).RetryRejected(ctx, actor(session), wid, id)
}

func (s *Service) List(ctx context.Context, session identity.Session, wid string, filter AssetFilter) ([]Upload, error) {
	page, err := s.ListPage(ctx, session, wid, filter)
	return page.Items, err
}
func (s *Service) ListPage(ctx context.Context, session identity.Session, wid string, filter AssetFilter) (MaterialPage, error) {
	if filter.FolderID != "" && !objectKey.MatchString(filter.FolderID) {
		return MaterialPage{}, identity.ErrInvalid
	}
	filterBytes, _ := json.Marshal([]string{filter.State, filter.Tag, filter.ContentType, filter.Query, filter.FolderID})
	fingerprint := sha256.Sum256(filterBytes)
	filterHash := hex.EncodeToString(fingerprint[:])
	var cursor materialCursor
	if filter.Cursor != "" {
		data, err := base64.RawURLEncoding.DecodeString(filter.Cursor)
		if err != nil || len(filter.Cursor) > 1024 || json.Unmarshal(data, &cursor) != nil || cursor.Workspace != wid || cursor.Filter != filterHash || !objectKey.MatchString(cursor.ID) {
			return MaterialPage{}, identity.ErrInvalid
		}
		if _, err := time.Parse(time.RFC3339Nano, cursor.Created); err != nil {
			return MaterialPage{}, identity.ErrInvalid
		}
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	out := MaterialPage{Items: make([]Upload, 0)}
	err := s.with(ctx, session, wid, func(tx Store) error {
		ids, err := tx.MaterialPositions(ctx, wid, filter, cursor, limit+1)
		if err != nil {
			return err
		}
		for i := range ids {
			ids[i].Workspace = wid
			ids[i].Filter = filterHash
		}
		if len(ids) > limit {
			ids = ids[:limit]
			data, _ := json.Marshal(ids[len(ids)-1])
			value := base64.RawURLEncoding.EncodeToString(data)
			out.NextCursor = &value
		}
		for _, id := range ids {
			r, err := s.loadVisible(ctx, tx, wid, id.ID)
			if err != nil {
				return err
			}
			if err := tx.Decorate(ctx, &r.Upload); err != nil {
				return err
			}
			out.Items = append(out.Items, r.Upload)
		}
		return nil
	})
	return out, err
}

type MaterialFolder = facts.MaterialFolder

type MaterialPage = facts.MaterialPage

type materialCursor = facts.MaterialCursor
