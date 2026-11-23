package merchant

import (
	"context"
	"database/sql"
	"time"

	"dianying.local/backend/internal/assets/facts"
)

func scanLicense(row interface{ Scan(...any) error }) (facts.License, error) {
	var l facts.License
	var rights, scope sql.NullString
	var revoked sql.NullTime
	if err := row.Scan(&l.ID, &l.SubjectType, &l.SubjectID, &rights, &l.Purpose, &scope, &l.Region, &l.StartsAt, &l.ExpiresAt, &l.Status, &l.EvidenceRef, &revoked, &l.CreatedAt); err != nil {
		return l, err
	}
	if rights.Valid {
		l.RightsBasis = &rights.String
	}
	if scope.Valid {
		l.Scope = &scope.String
	}
	if revoked.Valid {
		t := revoked.Time.UTC()
		l.RevokedAt = &t
	}
	l.StartsAt, l.ExpiresAt, l.CreatedAt = l.StartsAt.UTC(), l.ExpiresAt.UTC(), l.CreatedAt.UTC()

	return l, nil
}

const licenseColumns = `id::text,subject_type,subject_id::text,rights_basis,purpose,scope,region,starts_at,expires_at,status,evidence_ref,revoked_at,created_at`

func (s *Store) SubjectLicenses(ctx context.Context, wid, kind, id string, limit int) ([]facts.License, error) {
	query := `SELECT ` + licenseColumns + ` FROM asset_licenses WHERE workspace_id=$1 AND subject_type=$2 AND subject_id=$3 ORDER BY created_at DESC,id DESC`
	if limit > 0 {
		query += ` LIMIT 100`
	}
	rows, err := s.tx.QueryContext(ctx, query, wid, kind, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []facts.License{}
	for rows.Next() {
		l, err := scanLicense(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
func (s *Store) ReadLicense(ctx context.Context, wid, id string) (facts.License, error) {
	l, err := scanLicense(s.tx.QueryRowContext(ctx, `SELECT `+licenseColumns+` FROM asset_licenses WHERE workspace_id=$1 AND id=$2`, wid, id))
	return l, absent(err)
}

func (s *Store) InsertLicense(ctx context.Context, id, wid, kind, subject, rights, purpose, scope, region string, starts, expires time.Time, evidence, user string, now time.Time) (facts.License, error) {
	l, err := scanLicense(s.tx.QueryRowContext(ctx, `INSERT INTO asset_licenses(id,workspace_id,subject_type,subject_id,rights_basis,purpose,scope,region,starts_at,expires_at,evidence_ref,created_by,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING `+licenseColumns, id, wid, kind, subject, rights, purpose, scope, region, starts, expires, evidence, user, now))
	return l, err
}
