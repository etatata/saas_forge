package assets

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"time"
	"unicode/utf8"

	"dianying.local/backend/internal/identity"
)

type ProfilePage struct {
	Items      []Profile `json:"items"`
	NextCursor *string   `json:"nextCursor"`
}
type ProfileProjectPage struct {
	Items      []ProfileProject `json:"items"`
	NextCursor *string          `json:"nextCursor"`
}

func profilePageIDs(ctx context.Context, tx Store, wid, collection, kind, query, cursor string, limit int) ([]string, *string, error) {
	if (collection != "profiles" && collection != "versions" && collection != "snapshots" && collection != "characters") || limit < 1 || limit > 100 || !utf8.ValidString(query) || len([]rune(query)) > 255 {
		return nil, nil, identity.ErrInvalid
	}
	// Keep existing cursor namespaces stable while persistence chooses its tables.
	namespace := map[string]string{"profiles": "asset_profiles", "versions": "asset_profile_versions", "snapshots": "asset_project_snapshots", "characters": "asset_characters"}[collection]
	b, _ := json.Marshal([]string{namespace, kind, query})
	digest := sha256.Sum256(b)
	fingerprint := hex.EncodeToString(digest[:])
	var after materialCursor
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || len(cursor) > 1024 || json.Unmarshal(raw, &after) != nil || after.Workspace != wid || after.Filter != fingerprint || !objectKey.MatchString(after.ID) {
			return nil, nil, identity.ErrInvalid
		}
		if _, err := time.Parse(time.RFC3339Nano, after.Created); err != nil {
			return nil, nil, identity.ErrInvalid
		}
	}
	if (collection == "versions" || collection == "snapshots") && !objectKey.MatchString(query) {
		return nil, nil, identity.ErrInvalid
	}
	positions, err := tx.ProfilePositions(ctx, wid, collection, kind, query, after, limit+1)
	if err != nil {
		return nil, nil, err
	}
	for i := range positions {
		positions[i].Workspace = wid
		positions[i].Filter = fingerprint
	}
	var next *string
	if len(positions) > limit {
		positions = positions[:limit]
		raw, _ := json.Marshal(positions[len(positions)-1])
		value := base64.RawURLEncoding.EncodeToString(raw)
		next = &value
	}
	ids := []string{}
	for _, p := range positions {
		ids = append(ids, p.ID)
	}
	return ids, next, nil
}
func (s *Service) ListProfiles(ctx context.Context, session identity.Session, wid, kind, query, cursor string, limit int) (ProfilePage, error) {
	out := ProfilePage{Items: []Profile{}}
	if !validProfileKind(kind) {
		return out, identity.ErrInvalid
	}
	err := s.with(ctx, session, wid, func(tx Store) error {
		ids, next, err := profilePageIDs(ctx, tx, wid, "profiles", kind, query, cursor, limit)
		if err != nil {
			return err
		}
		out.NextCursor = next
		for _, id := range ids {
			p, err := tx.LoadProfile(ctx, wid, id)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, p)
		}
		return nil
	})
	return out, err
}
func (s *Service) ListProfileProjects(ctx context.Context, session identity.Session, wid, query, cursor string, limit int) (ProfileProjectPage, error) {
	out := ProfileProjectPage{Items: []ProfileProject{}}
	err := s.with(ctx, session, wid, func(tx Store) error {
		ids, next, err := s.projectPageIDs(ctx, tx, wid, query, cursor, limit)
		if err != nil {
			return err
		}
		out.NextCursor = next
		for _, id := range ids {
			p, err := s.loadProfileProject(ctx, tx, wid, id, false)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, p)
		}
		return nil
	})
	return out, err
}
func (s *Service) ProfileFilePreview(ctx context.Context, session identity.Session, wid, pid, vid, fid string) ([]byte, string, error) {
	if !objectKey.MatchString(pid) || !objectKey.MatchString(vid) || !objectKey.MatchString(fid) {
		return nil, "", identity.ErrInvalid
	}
	var upload string
	err := s.with(ctx, session, wid, func(tx Store) error {
		var matches bool
		if err := tx.ProfileFileMatches(ctx, wid, pid, vid, fid, &matches); err != nil {
			return err
		}
		if !matches {
			return identity.ErrNotFound
		}
		return tx.UploadForVersion(ctx, wid, fid, &upload)
	})
	if err != nil {
		return nil, "", err
	}
	return s.Preview(ctx, session, wid, upload, fid)
}

type ProfileVersionPage struct {
	Items      []ProfileVersion `json:"items"`
	NextCursor *string          `json:"nextCursor"`
}
type ProfileSnapshotPage struct {
	Items      []ProfileSnapshot `json:"items"`
	NextCursor *string           `json:"nextCursor"`
}

func (s *Service) ListProfileVersions(ctx context.Context, session identity.Session, wid, pid, cursor string, limit int) (ProfileVersionPage, error) {
	out := ProfileVersionPage{Items: []ProfileVersion{}}
	if !objectKey.MatchString(pid) {
		return out, identity.ErrInvalid
	}
	err := s.with(ctx, session, wid, func(tx Store) error {
		if _, err := tx.LoadProfile(ctx, wid, pid); err != nil {
			return err
		}
		ids, next, err := profilePageIDs(ctx, tx, wid, "versions", "", pid, cursor, limit)
		if err != nil {
			return err
		}
		out.NextCursor = next
		for _, id := range ids {
			v, err := tx.LoadProfileVersion(ctx, wid, pid, id)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, v)
		}
		return nil
	})
	return out, err
}
func (s *Service) ListProfileSnapshots(ctx context.Context, session identity.Session, wid, project, cursor string, limit int) (ProfileSnapshotPage, error) {
	out := ProfileSnapshotPage{Items: []ProfileSnapshot{}}
	if !objectKey.MatchString(project) {
		return out, identity.ErrInvalid
	}
	err := s.with(ctx, session, wid, func(tx Store) error {
		if _, err := s.loadProfileProject(ctx, tx, wid, project, false); err != nil {
			return err
		}
		ids, next, err := profilePageIDs(ctx, tx, wid, "snapshots", "", project, cursor, limit)
		if err != nil {
			return err
		}
		out.NextCursor = next
		for _, id := range ids {
			v, err := tx.LoadProfileSnapshot(ctx, wid, id)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, v)
		}
		return nil
	})
	return out, err
}
