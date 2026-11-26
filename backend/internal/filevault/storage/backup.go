package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"saasforge.local/backend/internal/filevault/port"
)

func VerifyBackup(ctx context.Context, remote port.Remote, objectKey string) error {
	if remote == nil || objectKey == "" {
		return errors.New("R2 backup remote and object key are required")
	}
	if err := remote.Probe(ctx); err != nil {
		return err
	}
	data, receipt, err := remote.Get(ctx, objectKey)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(data)
	if receipt.Size != int64(len(data)) || receipt.SHA256 != hex.EncodeToString(digest[:]) {
		return errors.New("R2 backup receipt integrity mismatch")
	}
	return nil
}
