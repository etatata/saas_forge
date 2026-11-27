package filevaultstore

import (
	"context"
	"database/sql"
	"encoding/json"

	"saasforge.local/backend/internal/filevault"
)

type Store struct{ tx *sql.Tx }

func New(tx *sql.Tx) *Store { return &Store{tx: tx} }

func (s *Store) InsertPlatformFile(ctx context.Context, file filevault.PlatformFileRecord) error {
	encoded, err := json.Marshal(file.Media)
	if err != nil {
		return err
	}
	_, err = s.tx.ExecContext(ctx, `INSERT INTO system_asset_files(id,provider,storage_key,content_type,sha256,byte_size,media,policy_version,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, file.ID, file.Provider, file.StorageKey, file.ContentType, file.SHA256, file.ByteSize, encoded, file.PolicyVersion, file.CreatedAt)
	return err
}

var _ filevault.PlatformFileStore = (*Store)(nil)
