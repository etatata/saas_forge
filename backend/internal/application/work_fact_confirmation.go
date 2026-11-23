package application

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"

	"dianying.local/backend/internal/assets"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

type WorkFactsConfirmation struct {
	Confirmation string                     `json:"confirmation"`
	Changes      []assets.WorkProductChange `json:"changes"`
}

func (*WorkFactsConfirmation) Error() string { return "work product facts require confirmation" }
func (*WorkFactsConfirmation) Unwrap() error { return kernel.ErrConflict }

func (s *Service) requireWorkFacts(ctx context.Context, tx *sql.Tx, wid string, version media.WorkVersion, ref WorkFileResource, use WorkFilePurpose, confirmations []string) error {
	if use != media.WorkExport && use != media.WorkMaterialReuse {
		return nil
	}
	graph, err := workflowstore.New(tx).ReadDAG(ctx, wid, version.GraphID)
	if err != nil {
		return err
	}
	if graph.Scope.ProjectID != version.ProjectID || graph.Scope.TaskID != version.TaskID || graph.Scope.RunID != version.RunID || graph.Scope.RequestID != version.RequestID {
		return kernel.ErrConflict
	}
	pairs, err := assetmerchant.New(tx, nil).LockWorkProductFacts(ctx, wid, version.ProjectID, graph.Scope.ProjectRevision)
	if err != nil {
		return err
	}
	changes, err := assets.CompareWorkProductFacts(pairs, s.now().UTC())
	if err != nil || len(changes) == 0 {
		return err
	}
	raw, err := json.Marshal(struct {
		Workspace string
		Version   WorkFileResource
		Purpose   WorkFilePurpose
		Changes   []assets.WorkProductChange
	}{wid, ref, use, changes})
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	confirmation := hex.EncodeToString(sum[:])
	if len(confirmations) == 1 && confirmations[0] == confirmation {
		return nil
	}
	return &WorkFactsConfirmation{Confirmation: confirmation, Changes: changes}
}
