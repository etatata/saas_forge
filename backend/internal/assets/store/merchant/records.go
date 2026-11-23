package merchant

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/identity"
	identitystore "dianying.local/backend/internal/identity/store"
)

func absent(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return facts.ErrAbsent
	}
	return err
}
func (s *Store) ReadyMedia(ctx context.Context, workspace string, version string, kind string, ready *bool) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM filevault_versions WHERE workspace_id=$1 AND id=$2 AND state='ready' AND media->>'kind'=$3)`, workspace, version, kind).Scan(ready))
}
func (s *Store) InsertCharacterVersion(ctx context.Context, id string, workspace string, character string, revision int64, name string, image string, voice *string, user string, created time.Time) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO asset_character_versions(id,workspace_id,character_id,revision,name,image_file_version_id,voice_file_version_id,created_by,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, workspace, character, revision, name, image, voice, user, created)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) InsertCharacter(ctx context.Context, id string, workspace string, name string, user string, created time.Time) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO asset_characters(id,workspace_id,name,current_revision,created_by,created_at,updated_at) VALUES($1,$2,$3,1,$4,$5,$5)`, id, workspace, name, user, created)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) LockCharacterRevision(ctx context.Context, workspace string, character string, revision *int64) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT current_revision FROM asset_characters WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, workspace, character).Scan(revision))
}
func (s *Store) AdvanceCharacter(ctx context.Context, workspace string, character string, name string, revision int64, updated time.Time) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `UPDATE asset_characters SET name=$3,current_revision=$4,updated_at=$5 WHERE workspace_id=$1 AND id=$2`, workspace, character, name, revision, updated)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) ReadCharacter(ctx context.Context, workspace string, character string, id *string, name *string, revision *string, version *string, versionRevision *string, versionName *string, image *string, voice **string, created *time.Time) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT c.id::text,c.name,c.current_revision::text,v.id::text,v.revision::text,v.name,v.image_file_version_id::text,v.voice_file_version_id::text,v.created_at
		FROM asset_characters c JOIN asset_character_versions v ON v.workspace_id=c.workspace_id AND v.character_id=c.id AND v.revision=c.current_revision
		WHERE c.workspace_id=$1 AND c.id=$2`, workspace, character).Scan(id, name, revision, version, versionRevision, versionName, image, voice, created))
}
func (s *Store) CharacterFileMatches(ctx context.Context, workspace string, character string, version string, matches *bool) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM asset_character_versions WHERE workspace_id=$1 AND character_id=$2 AND (image_file_version_id=$3 OR voice_file_version_id=$3))`, workspace, character, version).Scan(matches))
}
func (s *Store) UploadForVersion(ctx context.Context, workspace string, version string, upload *string) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT id::text FROM filevault_uploads WHERE workspace_id=$1 AND version_id=$2`, workspace, version).Scan(upload))
}
func (s *Store) SelectPurpose(ctx context.Context, id string, workspace string, version string, purpose string, user string) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO asset_purpose_selections(id,workspace_id,version_id,purpose,selected_by)
			VALUES($1,$2,$3,$4,$5) ON CONFLICT (version_id,purpose) DO NOTHING`, id, workspace, version, purpose, user)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) AddTag(ctx context.Context, id string, workspace string, version string, tag string) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO asset_tags(id,workspace_id,version_id,tag)
			VALUES($1,$2,$3,$4) ON CONFLICT (workspace_id,version_id,tag) DO NOTHING`, id, workspace, version, tag)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) FindFolder(ctx context.Context, workspace string, name string, id *string) error {
	return absent(s.tx.QueryRowContext(ctx, "SELECT id::text FROM asset_folders WHERE workspace_id=$1 AND name=$2", workspace, name).Scan(id))
}
func (s *Store) InsertFolder(ctx context.Context, id string, workspace string, name string, user string) (int64, error) {
	result, err := s.tx.ExecContext(ctx, "INSERT INTO asset_folders(id,workspace_id,name,created_by) VALUES($1,$2,$3,$4)", id, workspace, name, user)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) FolderExists(ctx context.Context, workspace string, folder string, exists *bool) error {
	return absent(s.tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM asset_folders WHERE workspace_id=$1 AND id=$2)", workspace, folder).Scan(exists))
}
func (s *Store) OrganizationRevision(ctx context.Context, workspace string, version string, revision *int64) error {
	return absent(s.tx.QueryRowContext(ctx, "SELECT revision FROM asset_organizations WHERE workspace_id=$1 AND version_id=$2", workspace, version).Scan(revision))
}
func (s *Store) SaveOrganization(ctx context.Context, workspace string, version string, folder string, revision int64, updated time.Time) (int64, error) {
	result, err := s.tx.ExecContext(ctx, "INSERT INTO asset_organizations(workspace_id,version_id,folder_id,revision,updated_at) VALUES($1,$2,NULLIF($3,'')::uuid,$4,$5) ON CONFLICT(workspace_id,version_id) DO UPDATE SET folder_id=EXCLUDED.folder_id,revision=EXCLUDED.revision,updated_at=EXCLUDED.updated_at", workspace, version, folder, revision, updated)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) DeleteTags(ctx context.Context, workspace string, version string) (int64, error) {
	result, err := s.tx.ExecContext(ctx, "DELETE FROM asset_tags WHERE workspace_id=$1 AND version_id=$2", workspace, version)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) InsertTag(ctx context.Context, id string, workspace string, version string, tag string) (int64, error) {
	result, err := s.tx.ExecContext(ctx, "INSERT INTO asset_tags(id,workspace_id,version_id,tag) VALUES($1,$2,$3,$4)", id, workspace, version, tag)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) HasDerivationCycle(ctx context.Context, workspace string, parentType string, parent string, maxDepth int, child string, cycle *bool) error {
	return absent(s.tx.QueryRowContext(ctx, `WITH RECURSIVE up(t,id,depth) AS (
		SELECT $2::text,$3::uuid,0
		UNION SELECT d.parent_type,d.parent_id,up.depth+1 FROM asset_license_derivations d JOIN up ON d.workspace_id=$1 AND d.child_type=up.t AND d.child_id=up.id WHERE up.depth<$4)
		SELECT EXISTS(SELECT 1 FROM up WHERE t='file' AND id=$5::uuid)`, workspace, parentType, parent, maxDepth, child).Scan(cycle))
}
func (s *Store) HasFileLicense(ctx context.Context, workspace string, child string, licensed *bool) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM asset_licenses WHERE workspace_id=$1 AND subject_type='file' AND subject_id=$2)`, workspace, child).Scan(licensed))
}
func (s *Store) InsertDerivation(ctx context.Context, workspace string, child string, parentType string, parent string, created time.Time) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO asset_license_derivations(workspace_id,child_type,child_id,parent_type,parent_id,created_at) VALUES($1,'file',$2,$3,$4,$5) ON CONFLICT DO NOTHING`, workspace, child, parentType, parent, created)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) RevokeLicense(ctx context.Context, workspace string, license string, revoked time.Time, user string) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `UPDATE asset_licenses SET status='revoked',revoked_at=$3,revoked_by=$4 WHERE workspace_id=$1 AND id=$2 AND status='active'`, workspace, license, revoked, user)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) LicenseExists(ctx context.Context, workspace string, license string, exists *bool) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM asset_licenses WHERE workspace_id=$1 AND id=$2)`, workspace, license).Scan(exists))
}
func (s *Store) ProfileFileMatches(ctx context.Context, workspace string, profile string, version string, file string, matches *bool) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM asset_profile_files f JOIN asset_profile_versions v ON v.workspace_id=f.workspace_id AND v.id=f.profile_version_id WHERE f.workspace_id=$1 AND v.profile_id=$2 AND f.profile_version_id=$3 AND f.file_version_id=$4)`, workspace, profile, version, file).Scan(matches))
}
func (s *Store) CurrentSelection(ctx context.Context, workspace string, project string, profile string, snapshot *string) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT snapshot_id::text FROM asset_project_selections WHERE workspace_id=$1 AND project_id=$2 AND profile_id=$3`, workspace, project, profile).Scan(snapshot))
}
func (s *Store) ReadyImage(ctx context.Context, workspace string, version string, ready *bool) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM filevault_versions WHERE workspace_id=$1 AND id=$2 AND state='ready' AND media->>'kind'='image')`, workspace, version).Scan(ready))
}
func (s *Store) InsertSnapshot(ctx context.Context, id string, workspace string, project string, revision int64, profile string, version string, data []byte) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO asset_project_snapshots(id,workspace_id,project_ref,project_id,project_revision,profile_id,profile_version_id,data_snapshot) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, workspace, project, project, revision, profile, version, data)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) SelectSnapshot(ctx context.Context, workspace string, project string, profile string, snapshot string) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO asset_project_selections(workspace_id,project_id,profile_id,snapshot_id) VALUES($1,$2,$3,$4) ON CONFLICT(workspace_id,project_id,profile_id) DO UPDATE SET snapshot_id=EXCLUDED.snapshot_id`, workspace, project, profile, snapshot)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) FindReceipt(ctx context.Context, workspace string, user string, operation string, key string, hash *string, response *[]byte) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT payload_hash,response FROM asset_profile_write_receipts WHERE workspace_id=$1 AND user_id=$2 AND operation=$3 AND business_key=$4`, workspace, user, operation, key).Scan(hash, response))
}
func (s *Store) InsertReceipt(ctx context.Context, workspace string, user string, operation string, key string, hash string, response []byte) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO asset_profile_write_receipts(workspace_id,user_id,operation,business_key,payload_hash,response) VALUES($1,$2,$3,$4,$5,$6)`, workspace, user, operation, key, hash, response)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) InsertProfile(ctx context.Context, id string, workspace string, user string, kind string, name string) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO asset_profiles(id,workspace_id,created_by,kind,name) VALUES($1,$2,$3,$4,$5)`, id, workspace, user, kind, name)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) LockProfile(ctx context.Context, workspace string, profile string, kind *string, name *string, revision *int64) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT kind,name,current_revision FROM asset_profiles WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, workspace, profile).Scan(kind, name, revision))
}
func (s *Store) ProfileBrandExists(ctx context.Context, workspace string, brand string, exists *bool) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM asset_profiles WHERE workspace_id=$1 AND id=$2 AND kind='brand')`, workspace, brand).Scan(exists))
}
func (s *Store) ProfileStoreExists(ctx context.Context, workspace string, store string, exists *bool) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM asset_profiles WHERE workspace_id=$1 AND id=$2 AND kind='store')`, workspace, store).Scan(exists))
}
func (s *Store) InsertProfileVersion(ctx context.Context, id string, workspace string, profile string, revision int64, data []byte) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO asset_profile_versions(id,workspace_id,profile_id,revision,data,schema_version) VALUES($1,$2,$3,$4,$5,2)`, id, workspace, profile, revision, data)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) InsertProfileFile(ctx context.Context, workspace string, profileVersion string, file string, role string, position int) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO asset_profile_files(workspace_id,profile_version_id,file_version_id,role,position) VALUES($1,$2,$3,$4,$5)`, workspace, profileVersion, file, role, position)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) AdvanceProfile(ctx context.Context, revision int64, name string, workspace string, profile string) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `UPDATE asset_profiles SET current_revision=$1,name=$2 WHERE workspace_id=$3 AND id=$4`, revision, name, workspace, profile)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) InsertRequirement(ctx context.Context, workspace string, project string, subjectType string, subject string, purpose string, region string, user string, created time.Time) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO project_license_requirements(workspace_id,project_id,subject_type,subject_id,purpose,region,created_by,created_at,source) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'manual') ON CONFLICT DO NOTHING`, workspace, project, subjectType, subject, purpose, region, user, created)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) DeleteRequirement(ctx context.Context, workspace string, project string, subjectTypes []string, subject string, purpose string, region string) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `DELETE FROM project_license_requirements WHERE workspace_id=$1 AND project_id=$2 AND subject_type=ANY($3) AND subject_id=$4 AND purpose=$5 AND region=$6 AND source IN ('manual','legacy')`, workspace, project, subjectTypes, subject, purpose, region)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) InsertLicenseCheck(ctx context.Context, id string, workspace string, project string, revision int64, digest string, passed bool, items []byte, user string, checked time.Time) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO project_license_checks(id,workspace_id,project_id,project_revision,requirements_digest,passed,items,checked_by,checked_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, workspace, project, revision, digest, passed, items, user, checked)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) InsertLicenseConfirmation(ctx context.Context, workspace string, check string, user string, confirmed time.Time) (int64, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO project_license_confirmations(workspace_id,check_id,confirmed_by,confirmed_at) VALUES($1,$2,$3,$4)`, workspace, check, user, confirmed)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
func (s *Store) HasConfirmedCheck(ctx context.Context, workspace string, project string, revision int64, digest string, confirmed *bool) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM project_license_checks c JOIN project_license_confirmations f ON f.workspace_id=c.workspace_id AND f.check_id=c.id
		WHERE c.workspace_id=$1 AND c.project_id=$2 AND c.project_revision=$3 AND c.requirements_digest=$4 AND c.passed)`, workspace, project, revision, digest).Scan(confirmed))
}
func (s *Store) AppendAudit(ctx context.Context, id string, user string, workspace string, target string, action string) (int64, error) {
	if err := identitystore.New(s.tx).AppendAudit(ctx, identity.AuditRecord{ID: id, Domain: identity.Merchant, ActorID: user, WorkspaceID: workspace, TargetID: target, Action: action}); err != nil {
		return 0, err
	}
	return 1, nil
}
func (s *Store) PreviewSystemAsset(ctx context.Context, asset string, status *string, listed *bool, previewable *bool, file *string) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT a.status,a.listed,a.previewable,a.file_id::text FROM system_assets a JOIN filevault_platform_files f ON f.id=a.file_id WHERE a.id=$1`, asset).Scan(status, listed, previewable, file))
}
func (s *Store) SystemAssetPolicy(ctx context.Context, asset string, lock bool, status *string, file *string, purposes *[]byte) error {
	query := `SELECT status,file_id::text,to_jsonb(generation_purposes) FROM system_assets WHERE id=$1`
	if lock {
		query += " FOR SHARE"
	}
	return absent(s.tx.QueryRowContext(ctx, query, asset).Scan(status, file, purposes))
}
func (s *Store) SystemVersionPolicy(ctx context.Context, asset string, version string, status *string, file *string, scope *[]byte, license *[]byte, currentPurposes *[]byte) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT a.status,v.file_id::text,v.scope,v.license,to_jsonb(a.generation_purposes) FROM system_assets a JOIN system_asset_versions v ON v.asset_id=a.id AND v.id=$2 WHERE a.id=$1`, asset, version).Scan(status, file, scope, license, currentPurposes))
}
func (s *Store) SystemAssetListed(ctx context.Context, asset string, listed *bool) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT listed FROM system_assets WHERE id=$1`, asset).Scan(listed))
}
func (s *Store) SystemPublishedVersion(ctx context.Context, asset string, version *string) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT published_version_id::text FROM system_assets WHERE id=$1`, asset).Scan(version))
}
func (s *Store) InsertSystemReference(ctx context.Context, workspace string, project string, asset string, version string, file string, purpose string, user string, created time.Time, selectedBy *string, selectedAt *time.Time) error {
	return absent(s.tx.QueryRowContext(ctx, `INSERT INTO project_system_asset_refs(workspace_id,project_id,asset_id,version_id,file_id,purpose,created_by,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING RETURNING created_by::text,created_at`, workspace, project, asset, version, file, purpose, user, created).Scan(selectedBy, selectedAt))
}
func (s *Store) FindSystemReference(ctx context.Context, workspace string, project string, asset string, purpose string, version *string, file *string, selectedBy *string, selectedAt *time.Time) error {
	return absent(s.tx.QueryRowContext(ctx, `SELECT version_id::text,file_id::text,created_by::text,created_at FROM project_system_asset_refs WHERE workspace_id=$1 AND project_id=$2 AND asset_id=$3 AND purpose=$4`, workspace, project, asset, purpose).Scan(version, file, selectedBy, selectedAt))
}
