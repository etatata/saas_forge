// Package readmodel exposes transaction-bound asset queries to other domains.
package readmodel

import (
	"context"
	"database/sql"
)

type PlatformFiles struct{ tx *sql.Tx }

func NewPlatformFiles(tx *sql.Tx) *PlatformFiles { return &PlatformFiles{tx: tx} }

// TemplateAssetUsable keeps the current platform-file generation-use decision
// with assets. Browsability and previewability do not grant or revoke this use.
// The caller must already hold its authorized transaction; no transaction starts
// or commits here.
func (s *PlatformFiles) TemplateAssetUsable(ctx context.Context, id string) (bool, error) {
	var valid bool
	err := s.tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM filevault_platform_files f JOIN system_assets a ON a.file_id=f.id WHERE f.id=$1 AND a.status='active' AND 'marketing'=ANY(a.generation_purposes))`, id).Scan(&valid)
	return valid, err
}
