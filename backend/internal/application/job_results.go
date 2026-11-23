package application

import (
	"context"
	"database/sql"

	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

type JobResults struct {
	transactions workflowstore.LeaseTransactions
	creation     *creation.Service
}
type LocalJobFailure struct{ CompletionID, ReasonCode string }

func NewJobResults(transactions workflowstore.LeaseTransactions, create *creation.Service) *JobResults {
	return &JobResults{transactions: transactions, creation: create}
}

// FailLocally is for failures before any provider submission. It accepts a
// fixed safe reason code, never a raw error or merchant session.
func (s *JobResults) FailLocally(ctx context.Context, proof workflow.JobProof, in LocalJobFailure) (workflow.JobResult, error) {
	if s == nil || s.transactions == nil || s.creation == nil || !creation.ValidLocalFailureReason(in.ReasonCode) {
		return workflow.JobResult{}, kernel.ErrInvalid
	}
	var out workflow.JobResult
	err := workflowstore.WithinLeaseTx(ctx, s.transactions, func(tx *sql.Tx) error {
		jobs := workflowstore.New(tx)
		tasks := creationstore.New(tx, creationstore.References{})
		var err error
		out, err = workflow.CompleteJobTx(ctx, jobs, proof, workflow.JobCompletion{ID: in.CompletionID, Status: "failed"}, func(ctx context.Context, r workflow.JobResult) error {
			return s.creation.RecordLocalFailureTx(ctx, tasks, r.WorkspaceID, creation.LocalFailureInput{LocalFailureIdentity: creation.LocalFailureIdentity{TaskID: r.VideoTaskID, RequestID: r.RequestID, RunID: r.RunID, JobID: r.JobID, ResultID: r.ID, Fence: r.Fence, ReasonCode: in.ReasonCode}, OccurredAt: r.CreatedAt})
		})
		if err != nil {
			return err
		}
		// A replay skips publishing. Verify the original cause still matches,
		// and fail closed for a generic failed result lacking a local event.
		return s.creation.RequireLocalFailureReceiptTx(ctx, tasks, proof.WorkspaceID, out.ID, in.ReasonCode)
	})
	if err != nil {
		return workflow.JobResult{}, err
	}
	return out, nil
}
