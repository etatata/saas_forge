package application

import (
	"context"
	"database/sql"

	"dianying.local/backend/internal/assets/facts"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

func (s *Service) SaveWorkMaterial(ctx context.Context, session identity.Session, wid string, ref WorkFileResource, confirmation string) (facts.WorkMaterial, error) {
	var out facts.WorkMaterial
	err := s.bindWorkMaterial(ctx, session, wid, ref, confirmation, func(ctx context.Context, tx *sql.Tx, exact WorkFileResource) error {
		if err := workspace.RequireUnrestricted(ctx, workspacestore.New(tx), wid); err != nil {
			return err
		}
		var err error
		out, err = assetmerchant.New(tx, nil).SaveWorkMaterial(ctx, wid, session.UserID, facts.WorkMaterial{
			ID: kernel.NewID(), ProjectID: exact.ProjectID, TaskID: exact.TaskID, WorkVersionID: exact.WorkVersionID,
			FileID: exact.FileID, FileVersionID: exact.FileVersionID, SHA256: exact.SHA256,
		})
		return err
	})
	if err != nil {
		return facts.WorkMaterial{}, err
	}
	return out, nil
}

func (s *Service) ListWorkMaterials(ctx context.Context, session identity.Session, wid, after string) (facts.WorkMaterialPage, error) {
	if s == nil || s.transactions == nil {
		return facts.WorkMaterialPage{}, media.ErrUnavailable
	}
	if !resourceIDForOutcome(wid) || after != "" && !resourceIDForOutcome(after) {
		return facts.WorkMaterialPage{}, kernel.ErrInvalid
	}
	var page facts.WorkMaterialPage
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		var err error
		page, err = assetmerchant.New(tx, nil).ListWorkMaterials(ctx, wid, after)
		if err != nil {
			return err
		}
		return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
	})
	if err != nil {
		return facts.WorkMaterialPage{}, err
	}
	return page, nil
}
