package application

import (
	"context"
	"database/sql"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

// NewAIEvidenceCapture binds the collector to current workspace authorization.
// It installs no runtime handler and grants no permission to submit to a model.
func NewAIEvidenceCapture(transactions WorkspaceTransactions, session identity.Session, workspaceID, attemptID string, now kernel.Clock, cfg ai.CaptureConfig) (ai.EvidenceCapture, error) {
	if transactions == nil || now == nil {
		return nil, ai.ErrInvalidConfig
	}
	cfg.Persist = func(ctx context.Context, in ai.EvidenceInput, r ai.CaptureRecord) error {
		return transactions.WithWorkspaceTx(ctx, session, workspaceID, func(tx *sql.Tx) error {
			if err := ai.RecordCaptureTx(ctx, aistore.New(tx), in, r); err != nil {
				return err
			}
			return transactions.RevalidateWorkspaceTx(ctx, tx, session, workspaceID)
		})
	}
	collector, err := ai.NewEvidenceCollector(cfg)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, direction ai.EvidenceDirection, metadata ai.EvidenceMetadata) error {
		return collector.Capture(ctx, ai.EvidenceInput{WorkspaceID: workspaceID, AttemptID: attemptID, EventID: kernel.NewID(), Direction: direction, ObservedAt: now(), Metadata: metadata})
	}, nil
}
