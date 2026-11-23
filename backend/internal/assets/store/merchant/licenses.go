package merchant

import (
	"context"

	"dianying.local/backend/internal/assets/facts"
)

func (s *Store) LicenseSubjectExists(ctx context.Context, wid, subjectType, subjectID string) (bool, error) {
	var ok bool
	var err error
	switch subjectType {
	case "character":
		err = s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM asset_characters WHERE workspace_id=$1 AND id=$2)`, wid, subjectID).Scan(&ok)
	case "voice":
		// The licensed subject survives a new character version. Exact selection
		// still verifies that the chosen version actually contains a voice.
		err = s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM asset_characters c JOIN asset_character_versions v ON v.workspace_id=c.workspace_id AND v.character_id=c.id WHERE c.workspace_id=$1 AND c.id=$2 AND v.voice_file_version_id IS NOT NULL)`, wid, subjectID).Scan(&ok)
	case "file":
		err = s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM filevault_versions WHERE workspace_id=$1 AND id=$2 AND state='ready')`, wid, subjectID).Scan(&ok)
	}
	return ok, err
}
func (s *Store) LicenseParents(ctx context.Context, wid, subjectType, subjectID string) ([]facts.LicenseSubject, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT parent_type,parent_id::text FROM asset_license_derivations WHERE workspace_id=$1 AND child_type=$2 AND child_id=$3 ORDER BY parent_type,parent_id`, wid, subjectType, subjectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []facts.LicenseSubject{}
	for rows.Next() {
		var p facts.LicenseSubject
		if err := rows.Scan(&p.SubjectType, &p.SubjectID); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
