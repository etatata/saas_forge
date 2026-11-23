package application

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/catalog/facts"
)

// historicalSkillReader models the pre-profile catalog schema only while
// migration tests seed old state. No production query tolerates missing columns.
type historicalSkillReader struct{ tx *sql.Tx }

const historicalSkillColumns = `s.id::text,s.code,COALESCE(v.display->'zh-CN'->>'name',''),v.id::text,COALESCE(v.workflow,'')`

func (s historicalSkillReader) find(ctx context.Context, condition, value string) (facts.SkillVersion, bool, error) {
	var out facts.SkillVersion
	err := s.tx.QueryRowContext(ctx, `SELECT `+historicalSkillColumns+` FROM platform_skills s JOIN platform_skill_versions v ON v.skill_id=s.id WHERE s.status='active' AND v.state='published' AND `+condition+` FOR SHARE OF s`, value).Scan(&out.SkillID, &out.Code, &out.Name, &out.VersionID, &out.Workflow)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, err == nil, err
}

func (s historicalSkillReader) ReadCurrentPublishedSkill(ctx context.Context, code string) (facts.SkillVersion, bool, error) {
	return s.find(ctx, `s.code=$1 AND v.id=s.published_version_id`, code)
}

func (s historicalSkillReader) ReadPublishedSkillVersion(ctx context.Context, id string) (facts.SkillVersion, bool, error) {
	return s.find(ctx, `v.id::text=$1`, id)
}

func (s historicalSkillReader) ListPublishedSkills(ctx context.Context) ([]facts.SkillVersion, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT `+historicalSkillColumns+` FROM platform_skills s JOIN platform_skill_versions v ON v.id=s.published_version_id WHERE s.status='active' AND v.state='published' ORDER BY s.code,s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []facts.SkillVersion{}
	for rows.Next() {
		var row facts.SkillVersion
		if err := rows.Scan(&row.SkillID, &row.Code, &row.Name, &row.VersionID, &row.Workflow); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
