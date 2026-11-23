package application

import (
	"context"
	"database/sql"

	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// BindComposedOutputTx joins a registered handler's successful fenced callback.
// It neither reads bytes nor claims technical completion or delivery access.
func BindComposedOutputTx(ctx context.Context, tx *sql.Tx, result workflow.JobResult, version string, file media.FileReference) (media.WorkOutput, error) {
	pub, err := workflow.PublishingCompositionTx(ctx, workflowstore.New(tx), result)
	if err != nil {
		return media.WorkOutput{}, err
	}
	in := media.OutputPublication{RunID: result.RunID, GraphID: pub.Command.GraphID, NodeKey: pub.Command.Node.Key, JobID: result.JobID, ResultID: result.ID, Cycle: pub.Command.Cycle, Fence: result.Fence}
	out, err := media.BindWorkOutputTx(ctx, mediastore.New(tx), filevaultstore.NewVersionIdentityQueries(tx), result.WorkspaceID, version, in, file)
	if err != nil {
		return media.WorkOutput{}, err
	}
	// A restored immutable output still needs this publication's checkpoint.
	// Callers save it before binding and propagate any rejection to roll back.
	if err := workflow.RequireDAGCheckpointReceiptTx(ctx, workflowstore.New(tx), result.WorkspaceID, result.ID, out.File.SHA256); err != nil {
		return media.WorkOutput{}, err
	}
	return out, nil
}
