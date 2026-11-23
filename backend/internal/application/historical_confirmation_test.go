package application

import (
	"context"
	"database/sql"

	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// seedHistoricalConfirmation creates the old run/queued facts against an
// explicitly old migration set. It deliberately does not invoke the current
// confirmation application, which requires the new scope migration. This is
// a migration-data fixture, not an alternate production confirmation path.
func seedHistoricalConfirmation(ctx context.Context, f admissionFixture, quote, key string) error {
	return f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		tasks := creationstore.New(tx, creationstore.References{})
		b := billingstore.New(tx)
		jobs := workflowstore.New(tx)
		_, revision, err := f.creation.LoadProject(ctx, tasks, f.wid, f.project, true)
		if err != nil {
			return err
		}
		binding, err := f.service.billing.QuoteContextTx(ctx, b, f.wid, quote)
		if err != nil {
			return err
		}
		intent, err := f.creation.RequireCurrentConfirmationTx(ctx, tasks, f.wid, f.project, binding.ConfirmationID)
		if err != nil {
			return err
		}
		unit, err := f.service.billing.ConfirmQuoteTx(ctx, b, f.wid, quote, f.now)
		if err != nil {
			return err
		}
		r, err := workflow.StartRunTx(ctx, jobs, workflow.RunInput{RequestID: intent.RequestID, WorkspaceID: f.wid, ProjectID: f.project, VideoTaskID: intent.VideoTaskID, ConfirmationID: intent.ConfirmationID, UnitID: unit, WorkflowType: intent.WorkflowType, Stage: intent.Stage, ProjectRevision: revision}, f.now())
		if err != nil {
			return err
		}
		if err = f.creation.RecordQueuedConfirmationTx(ctx, tasks, f.wid, creation.QueuedConfirmation{ProjectID: f.project, TaskID: intent.VideoTaskID, ConfirmationID: intent.ConfirmationID, UnitID: unit, RunID: r.ID, ActorID: f.session.UserID}); err != nil {
			return err
		}
		return workflow.SubmitTx(ctx, jobs, f.wid, f.project, revision, unit, key)
	})
}
