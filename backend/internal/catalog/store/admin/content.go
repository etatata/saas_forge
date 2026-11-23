package catalogadminstore

import (
	"context"
	"database/sql"
	assetsreadmodel "dianying.local/backend/internal/assets/readmodel"
	"dianying.local/backend/internal/identity"
	identitystore "dianying.local/backend/internal/identity/store"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
)

func (s *Store) ReadContent(ctx context.Context, id string, lock bool) (ContentDetail, error) {
	var d ContentDetail
	var rev int64
	q := `SELECT id::text,code,status,revision,listed,sort_order,published_version_id::text FROM platform_templates WHERE id=$1`
	if lock {
		q += " FOR UPDATE"
	}
	err := s.tx.QueryRowContext(ctx, q, id).Scan(&d.ID, &d.Code, &d.Status, &rev, &d.Listed, &d.SortOrder, &d.PublishedID)
	if errors.Is(err, sql.ErrNoRows) {
		return d, identity.ErrNotFound
	}
	if err != nil {
		return d, err
	}
	d.Revision = strconv.FormatInt(rev, 10)
	d.Versions = []ContentVersion{}
	rows, err := s.tx.QueryContext(ctx, `SELECT id::text,version,state,title,category,skill_id::text,skill_version_id::text,hot_from,hot_until,license,to_jsonb(asset_file_ids),production_profile_key FROM platform_template_versions WHERE template_id=$1 ORDER BY version DESC`, id)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		var v ContentVersion
		var title, license, files []byte
		if err = rows.Scan(&v.ID, &v.Version, &v.State, &title, &v.Category, &v.SkillID, &v.SkillVersionID, &v.HotFrom, &v.HotUntil, &license, &files, &v.ProductionProfileKey); err != nil {
			return d, err
		}
		for _, part := range []struct {
			raw    []byte
			target any
		}{{title, &v.Title}, {license, &v.License}, {files, &v.AssetFileIDs}} {
			if err = json.Unmarshal(part.raw, part.target); err != nil {
				return d, err
			}
		}
		if v.HotFrom != nil {
			at := v.HotFrom.UTC()
			v.HotFrom = &at
		}
		if v.HotUntil != nil {
			at := v.HotUntil.UTC()
			v.HotUntil = &at
		}
		v.License.ValidFrom = v.License.ValidFrom.UTC()
		v.License.ValidUntil = v.License.ValidUntil.UTC()
		d.Versions = append(d.Versions, v)
	}
	if len(d.Versions) > 0 {
		d.Latest = d.Versions[0]
	}
	return d, rows.Err()
}
func (s *Store) ReadContentIDs(ctx context.Context) ([]string, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT id::text FROM platform_templates ORDER BY sort_order,updated_at DESC,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
func (s *Store) ContentCodeExists(ctx context.Context, code string) (bool, error) {
	var exists bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM platform_templates WHERE code=$1)`, code).Scan(&exists)
	return exists, err
}
func (s *Store) SkillVersionPublished(ctx context.Context, id, version string) (bool, error) {
	var exists bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM platform_skill_versions WHERE skill_id=$1 AND id=$2 AND state='published')`, id, version).Scan(&exists)
	return exists, err
}
func (s *Store) SaveContentDraft(ctx context.Context, code string, d ContentDraft, actor string, at time.Time) (string, error) {
	var id string
	var latest int
	err := s.tx.QueryRowContext(ctx, `SELECT id::text,latest_version FROM platform_templates WHERE code=$1 FOR UPDATE`, code).Scan(&id, &latest)
	if errors.Is(err, sql.ErrNoRows) {
		id = identity.NewID()
		if _, err = s.tx.ExecContext(ctx, `INSERT INTO platform_templates(code,id,created_by,created_at,updated_at) VALUES($1,$2,$3,$4,$4)`, code, id, actor, at); err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	title, _ := json.Marshal(d.Title)
	license, _ := json.Marshal(d.License)
	_, err = s.tx.ExecContext(ctx, `INSERT INTO platform_template_versions(id,template_id,version,created_by,created_at,title,category,skill_id,skill_version_id,hot_from,hot_until,license,asset_file_ids,production_profile_key) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`, identity.NewID(), id, latest+1, actor, at, string(title), d.Category, d.SkillID, d.SkillVersionID, d.HotFrom, d.HotUntil, string(license), "{"+strings.Join(d.AssetFileIDs, ",")+"}", d.ProductionProfileKey)
	if err != nil {
		return "", err
	}
	_, err = s.tx.ExecContext(ctx, `UPDATE platform_templates SET latest_version=$2,revision=revision+1,updated_at=$3 WHERE id=$1`, id, latest+1, at)
	return id, err
}
func (s *Store) HasPermission(ctx context.Context, actor, permission string) (bool, error) {
	return identitystore.New(s.tx).HasAdminPermission(ctx, actor, permission)
}
func (s *Store) ReadSkillStatusShared(ctx context.Context, id string) (string, error) {
	var status string
	err := s.tx.QueryRowContext(ctx, `SELECT status FROM platform_skills WHERE id=$1 FOR SHARE`, id).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return status, err
}
func (s *Store) TemplateAssetUsable(ctx context.Context, id string) (bool, error) {
	return assetsreadmodel.NewPlatformFiles(s.tx).TemplateAssetUsable(ctx, id)
}
func (s *Store) PublishContent(ctx context.Context, id, versionID, actor string, at time.Time) error {
	var version int
	var oldID *string
	var oldVersion *int
	err := s.tx.QueryRowContext(ctx, `SELECT v.version,t.published_version_id::text,old.version FROM platform_template_versions v JOIN platform_templates t ON t.id=v.template_id LEFT JOIN platform_template_versions old ON old.id=t.published_version_id WHERE v.id=$1 AND t.id=$2`, versionID, id).Scan(&version, &oldID, &oldVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return identity.ErrNotFound
	}
	if err != nil {
		return err
	}
	if _, err = s.tx.ExecContext(ctx, `UPDATE platform_template_versions SET state='published',published_by=$2,published_at=$3 WHERE id=$1`, versionID, actor, at); err != nil {
		return err
	}
	if _, err = s.tx.ExecContext(ctx, `UPDATE platform_templates SET published_version_id=$2,status='active',revision=revision+1,updated_at=$3 WHERE id=$1`, id, versionID, at); err != nil {
		return err
	}
	_, err = s.tx.ExecContext(ctx, `INSERT INTO platform_catalog_publications(id,object_kind,object_id,from_version_id,from_version,to_version_id,to_version,published_by,published_at) VALUES($1,'template',$2,$3,$4,$5,$6,$7,$8)`, identity.NewID(), id, oldID, oldVersion, versionID, version, actor, at)
	return err
}
func (s *Store) SetContentListing(ctx context.Context, id string, listed bool, order int, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `UPDATE platform_templates SET listed=$2,sort_order=$3,revision=revision+1,updated_at=$4 WHERE id=$1`, id, listed, order, at)
	return err
}

func (s *Store) ReadContentHeadVersion(ctx context.Context, id string) (int, error) {
	var head int
	err := s.tx.QueryRowContext(ctx, `SELECT latest_version FROM platform_templates WHERE id=$1`, id).Scan(&head)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return head, err
}
