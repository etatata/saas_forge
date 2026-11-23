package merchant

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"dianying.local/backend/internal/assets/facts"
)

func loadLicenseCheck(row interface{ Scan(...any) error }) (facts.ProjectLicenseCheck, error) {
	var c facts.ProjectLicenseCheck
	var items []byte
	var confirmed sql.NullTime
	if err := row.Scan(&c.ID, &c.ProjectRevision, &c.RequirementsDigest, &c.Passed, &items, &c.CheckedAt, &confirmed); err != nil {
		return c, err
	}
	c.CheckedAt = c.CheckedAt.UTC()
	if confirmed.Valid {
		t := confirmed.Time.UTC()
		c.ConfirmedAt = &t
	}
	return c, json.Unmarshal(items, &c.Items)
}

const licenseCheckColumns = `c.id::text,c.project_revision::text,c.requirements_digest,c.passed,c.items,c.checked_at,f.confirmed_at`

func (s *Store) LatestLicenseCheck(ctx context.Context, wid, project string) (*facts.ProjectLicenseCheck, error) {
	c, err := loadLicenseCheck(s.tx.QueryRowContext(ctx, `SELECT `+licenseCheckColumns+` FROM project_license_checks c LEFT JOIN project_license_confirmations f ON f.workspace_id=c.workspace_id AND f.check_id=c.id WHERE c.workspace_id=$1 AND c.project_id=$2 ORDER BY c.seq DESC LIMIT 1`, wid, project))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &c, err
}

func (s *Store) LicenseCheck(ctx context.Context, wid, project, id string) (facts.ProjectLicenseCheck, error) {
	c, err := loadLicenseCheck(s.tx.QueryRowContext(ctx, `SELECT `+licenseCheckColumns+` FROM project_license_checks c LEFT JOIN project_license_confirmations f ON f.workspace_id=c.workspace_id AND f.check_id=c.id WHERE c.workspace_id=$1 AND c.project_id=$2 AND c.id=$3`, wid, project, id))
	return c, absent(err)
}
