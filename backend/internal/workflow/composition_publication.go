package workflow

import (
	"context"

	"dianying.local/backend/internal/kernel"
)

type CompositionPublication struct {
	Command ExecutionCommand
	Result  JobResult
}

// PublishingCompositionTx only accepts the actual result inside its live
// publication transaction, never an old committed success lacking provenance.
func PublishingCompositionTx(ctx context.Context, s ExecutionInputStore, r JobResult) (CompositionPublication, error) {
	if r.Status != "succeeded" {
		return CompositionPublication{}, kernel.ErrInvalid
	}
	return PublishingCompositionResultTx(ctx, s, r)
}

// PublishingCompositionResultTx accepts a live successful or failed compose result.
func PublishingCompositionResultTx(ctx context.Context, s ExecutionInputStore, r JobResult) (CompositionPublication, error) {
	if s == nil || (r.Status != "succeeded" && r.Status != "failed") || !runUUID.MatchString(r.WorkspaceID) || !runUUID.MatchString(r.JobID) {
		return CompositionPublication{}, kernel.ErrInvalid
	}
	f, err := s.LockJob(ctx, r.WorkspaceID, r.JobID)
	if err != nil {
		return CompositionPublication{}, err
	}
	if f.Job.OwnerID != r.OwnerID || f.Job.Fence != r.Fence {
		return CompositionPublication{}, ErrLeaseLost
	}
	original, found, err := s.FindJobResult(ctx, r.WorkspaceID, r.JobID)
	if err != nil {
		return CompositionPublication{}, err
	}
	if !found || original != r {
		return CompositionPublication{}, kernel.ErrConflict
	}
	cmd, err := ExecutionCommandTx(ctx, s, f.Job)
	if err != nil {
		return CompositionPublication{}, err
	}
	if cmd.Node == nil || !IsCompositionJobKind(cmd.Node.Kind) || cmd.Node.Kind != f.Job.Kind || cmd.GraphID == "" || cmd.Cycle < 1 {
		return CompositionPublication{}, kernel.ErrConflict
	}
	return CompositionPublication{Command: cmd, Result: r}, nil
}
