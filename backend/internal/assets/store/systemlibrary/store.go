package systemlibrarystore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/identity"
	identitystore "dianying.local/backend/internal/identity/store"
)

type Store struct{ tx *sql.Tx }

func New(tx *sql.Tx) *Store { return &Store{tx: tx} }

type PlatformSystemAsset = facts.PlatformSystemAsset

const platformSystemAssetColumns = `a.id::text,a.name,a.kind,a.file_id::text,f.content_type,f.sha256,f.byte_size,f.media,a.rights_basis,a.evidence_ref,a.browsable,a.previewable,to_jsonb(a.generation_purposes),a.status,a.listed,a.sort_order,a.revision,a.latest_version,a.published_version_id::text,(SELECT v.id::text FROM system_asset_versions v WHERE v.asset_id=a.id ORDER BY v.version DESC LIMIT 1),a.created_by,a.created_at,a.archived_at,a.archive_reason,a.archived_by`

func scanPlatformSystemAsset(row interface{ Scan(...any) error }) (PlatformSystemAsset, error) {
	var a PlatformSystemAsset
	var media []byte
	var archivedAt sql.NullTime
	var reason, by sql.NullString
	var purposes []byte
	if err := row.Scan(&a.ID, &a.Name, &a.Kind, &a.FileID, &a.ContentType, &a.SHA256, &a.ByteSize, &media, &a.RightsBasis, &a.EvidenceRef, &a.Scope.Browsable, &a.Scope.Previewable, &purposes, &a.Status, &a.Listed, &a.SortOrder, &a.Revision, &a.LatestVersion, &a.PublishedVersionID, &a.LatestVersionID, &a.CreatedBy, &a.CreatedAt, &archivedAt, &reason, &by); err != nil {
		return a, err
	}
	if err := json.Unmarshal(purposes, &a.Scope.GenerationPurposes); err != nil {
		return a, err
	}
	a.CreatedAt = a.CreatedAt.UTC()
	if archivedAt.Valid {
		t := archivedAt.Time.UTC()
		a.ArchivedAt = &t
	}
	if reason.Valid {
		a.ArchiveReason = &reason.String
	}
	if by.Valid {
		a.ArchivedBy = &by.String
	}
	return a, json.Unmarshal(media, &a.Media)
}
func (s *Store) ReadAsset(ctx context.Context, id string, lock bool) (PlatformSystemAsset, error) {
	query := `SELECT ` + platformSystemAssetColumns + ` FROM system_assets a JOIN filevault_platform_files f ON f.id=a.file_id WHERE a.id=$1`
	if lock {
		query += " FOR UPDATE OF a"
	}
	a, err := scanPlatformSystemAsset(s.tx.QueryRowContext(ctx, query, id))
	if errors.Is(err, sql.ErrNoRows) {
		return a, identity.ErrNotFound
	}
	return a, err
}

func (s *Store) RegisterPlatformFile(ctx context.Context, file filevault.PlatformFile, at time.Time) (string, error) {
	return filevault.RegisterPlatform(ctx, filevaultstore.New(s.tx), file, at)
}
func textArray(values []string) string { return "{" + strings.Join(values, ",") + "}" }
func (s *Store) InsertAsset(ctx context.Context, id, file string, in facts.SystemAssetImport, scope facts.SystemAssetScope, operator string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO system_assets(id,name,kind,file_id,rights_basis,evidence_ref,browsable,previewable,generation_purposes,created_by,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9::text[],$10,$11,$11)`, id, in.Name, in.Kind, file, in.RightsBasis, in.EvidenceRef, scope.Browsable, scope.Previewable, textArray(scope.GenerationPurposes), operator, at)
	return err
}
func (s *Store) Audit(ctx context.Context, operator string, target any, action string, details map[string]any) error {
	var targetID string
	if target != nil {
		var ok bool
		targetID, ok = target.(string)
		if !ok {
			return identity.ErrInvalid
		}
	}
	return identitystore.New(s.tx).AppendAudit(ctx, identity.AuditRecord{ID: identity.NewID(), Domain: identity.Admin, ActorRef: operator, TargetID: targetID, Action: action, Details: details})
}
func (s *Store) UpdateScope(ctx context.Context, id string, next facts.SystemAssetScope, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `UPDATE system_assets SET browsable=$2,previewable=$3,generation_purposes=$4::text[],updated_at=$5 WHERE id=$1`, id, next.Browsable, next.Previewable, textArray(next.GenerationPurposes), at)
	return err
}
func (s *Store) SetListing(ctx context.Context, id string, listed bool, order int, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `UPDATE system_assets SET listed=$2,sort_order=$3,revision=revision+1,updated_at=$4 WHERE id=$1`, id, listed, order, at)
	return err
}
func (s *Store) ReadActiveHead(ctx context.Context, id string) (int, error) {
	var version int
	err := s.tx.QueryRowContext(ctx, `SELECT latest_version FROM system_assets WHERE id=$1 AND status='active' FOR UPDATE`, id).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return version, err
}
func (s *Store) InsertVersion(ctx context.Context, id, asset string, version int, in facts.SystemAssetVersionDraft, scope, license json.RawMessage, operator string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO system_asset_versions(id,asset_id,version,name,kind,file_id,scope,license,created_by,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, id, asset, version, in.Name, in.Kind, in.FileID, scope, license, operator, at)
	return err
}
func (s *Store) ReadVersion(ctx context.Context, asset, version string) (facts.SystemAssetVersion, error) {
	var out facts.SystemAssetVersion
	err := s.tx.QueryRowContext(ctx, `SELECT version,state FROM system_asset_versions WHERE id=$1 AND asset_id=$2 FOR UPDATE`, version, asset).Scan(&out.Version, &out.State)
	if errors.Is(err, sql.ErrNoRows) {
		err = identity.ErrNotFound
	}
	return out, err
}
func (s *Store) PublishVersion(ctx context.Context, id, operator string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `UPDATE system_asset_versions SET state='published',published_by=$2,published_at=$3 WHERE id=$1`, id, operator, at)
	return err
}
func (s *Store) AdvancePublishedHead(ctx context.Context, id, version string, number int, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `UPDATE system_assets SET published_version_id=$2,latest_version=$3,revision=revision+1,updated_at=$4 WHERE id=$1`, id, version, number, at)
	return err
}
func (s *Store) Archive(ctx context.Context, id, reason, operator string, at time.Time) error {
	_, err := s.tx.ExecContext(ctx, `UPDATE system_assets SET status='archived',archived_at=$2,archive_reason=$3,archived_by=$4,updated_at=$2 WHERE id=$1`, id, at, reason, operator)
	return err
}
func (s *Store) ListAssets(ctx context.Context) ([]facts.PlatformSystemAsset, error) {
	rows, err := s.tx.QueryContext(ctx, `SELECT `+platformSystemAssetColumns+` FROM system_assets a JOIN filevault_platform_files f ON f.id=a.file_id ORDER BY a.created_at DESC,a.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []facts.PlatformSystemAsset{}
	for rows.Next() {
		a, err := scanPlatformSystemAsset(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// TxRunner belongs to transaction infrastructure, not the assets domain.
type TxRunner interface {
	WithinTx(context.Context, func(*sql.Tx) error) error
}

func Transactions(port TxRunner) func(context.Context, func(facts.SystemLibraryStore) error) error {
	if port == nil {
		return nil
	}
	return func(ctx context.Context, fn func(facts.SystemLibraryStore) error) error {
		return port.WithinTx(ctx, func(tx *sql.Tx) error { return fn(New(tx)) })
	}
}

type AdminTxRunner interface {
	WithAdminTx(context.Context, identity.Session, string, func(*sql.Tx, string) error) error
}

func AdminTransactions(auth AdminTxRunner) func(context.Context, identity.Session, string, func(facts.SystemLibraryStore) error) error {
	if auth == nil {
		return nil
	}
	return func(ctx context.Context, session identity.Session, permission string, fn func(facts.SystemLibraryStore) error) error {
		return auth.WithAdminTx(ctx, session, permission, func(tx *sql.Tx, _ string) error { return fn(New(tx)) })
	}
}

var _ facts.SystemLibraryStore = (*Store)(nil)
