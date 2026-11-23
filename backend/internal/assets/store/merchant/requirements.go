package merchant

import (
	"context"
	"encoding/json"
	"time"

	"dianying.local/backend/internal/assets/facts"
)

func (s *Store) LicenseRequirements(ctx context.Context, wid, project string) ([]facts.LicenseRequirement, error) {
	// Historical migration fixtures and read-only maintenance can inspect pre-source
	// rows as legacy. All source writes still require the explicit 0064 migration.
	rows, err := s.tx.QueryContext(ctx, `SELECT subject_type,subject_id::text,purpose,region,jsonb_agg(COALESCE(to_jsonb(r)->>'source','legacy') ORDER BY COALESCE(to_jsonb(r)->>'source','legacy')) FROM project_license_requirements r WHERE workspace_id=$1 AND project_id=$2 GROUP BY subject_type,subject_id,purpose,region ORDER BY subject_type,subject_id,purpose,region`, wid, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []facts.LicenseRequirement{}
	for rows.Next() {
		var r facts.LicenseRequirement
		var sources []byte
		if err := rows.Scan(&r.SubjectType, &r.SubjectID, &r.Purpose, &r.Region, &sources); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(sources, &r.Sources); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ReplaceStoryboardRequirements changes only the automatic source in the
// caller's project transaction. Historical and manual obligations survive.
func (s *Store) ReplaceStoryboardRequirements(ctx context.Context, wid, project string, requirements []facts.LicenseRequirement, user string, created time.Time) error {
	if _, err := s.tx.ExecContext(ctx, `DELETE FROM project_license_requirements WHERE workspace_id=$1 AND project_id=$2 AND source='storyboard'`, wid, project); err != nil {
		return err
	}
	for _, r := range requirements {
		if _, err := s.tx.ExecContext(ctx, `INSERT INTO project_license_requirements(workspace_id,project_id,subject_type,subject_id,purpose,region,created_by,created_at,source) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'storyboard') ON CONFLICT DO NOTHING`, wid, project, r.SubjectType, r.SubjectID, r.Purpose, r.Region, user, created); err != nil {
			return err
		}
	}
	return nil
}
