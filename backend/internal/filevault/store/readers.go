package filevaultstore

import (
	"context"
	"database/sql"
	"errors"

	"saasforge.local/backend/internal/filevault"
	"saasforge.local/backend/internal/kernel"
)

type ReaderStore struct{ tx *sql.Tx }

func NewReaderStore(tx *sql.Tx) *ReaderStore { return &ReaderStore{tx: tx} }

func (s *ReaderStore) LocalReader(ctx context.Context, store filevault.ObjectStore, workspaceID, versionID string) (filevault.ReadHandle, error) {
	fact, err := s.localReplica(ctx, workspaceID, versionID)
	return filevault.NewReadHandle(store, fact), err
}

func (s *ReaderStore) localReplica(ctx context.Context, workspaceID, versionID string) (filevault.FileFact, error) {
	var fact filevault.FileFact
	err := s.tx.QueryRowContext(ctx, "SELECT storage_key,sha256,byte_size FROM file_replicas WHERE workspace_id=$1 AND version_id=$2 AND provider='local-development' AND state='ready'", workspaceID, versionID).Scan(&fact.StorageKey, &fact.SHA256, &fact.ByteSize)
	return fact, err
}

// ExactLocalReplica proves the recorded replica belongs to this exact
// version. A later byte read still verifies the object outside the transaction.
func (s *ReaderStore) ExactLocalReplica(ctx context.Context, version filevault.ReadyFileVersion) (filevault.FileFact, error) {
	fact, err := s.localReplica(ctx, version.WorkspaceID, version.VersionID)
	if errors.Is(err, sql.ErrNoRows) {
		return filevault.FileFact{}, filevault.ErrUnavailable
	}
	if err != nil {
		return filevault.FileFact{}, err
	}
	if fact.StorageKey == "" || fact.SHA256 != version.SHA256 || fact.ByteSize != version.ByteSize {
		return filevault.FileFact{}, kernel.ErrConflict
	}
	return fact, nil
}

func (s *ReaderStore) PlatformReader(ctx context.Context, store filevault.ObjectStore, id string) (filevault.ReadHandle, error) {
	var fact filevault.FileFact
	err := s.tx.QueryRowContext(ctx, "SELECT storage_key,sha256,byte_size,content_type FROM system_asset_files WHERE id=$1", id).Scan(&fact.StorageKey, &fact.SHA256, &fact.ByteSize, &fact.ContentType)
	return filevault.NewReadHandle(store, fact), err
}
