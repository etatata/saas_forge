package creation

import (
	"context"
	"encoding/json"

	"dianying.local/backend/internal/kernel"
)

type RequestExecutionIdentity struct{ WorkspaceID, ProjectID, TaskID, RequestID, WorkflowType string }
type ExecutionRequestSource struct {
	Identity       RequestExecutionIdentity
	ActorID        string
	SkillVersionID string
	FrozenRequestInput
}
type ExecutionRequestStore interface {
	ReadExecutionRequest(context.Context, RequestExecutionIdentity) (ExecutionRequestSource, bool, error)
}

func (s *Service) ExecutionInputConfigured() bool {
	return s != nil && s.inputs != nil && s.inputs.cipher != nil
}

// ExecutionRequestInputTx is an internal composition port. The caller must
// hold the exact live workflow job lock in this transaction; merchant access
// remains on RequestInputTx and cannot invoke this port through HTTP.
func (s *Service) ExecutionRequestInputTx(ctx context.Context, store ExecutionRequestStore, in RequestExecutionIdentity) (InputContent, error) {
	return s.scopedRequestInputTx(ctx, store, in)
}

// RequestSourceForPolicyTx reads frozen private input only for policy checks in
// an authorized application transaction holding the project and task/intent
// identity. It never grants a merchant access to another creator's plaintext.
func (s *Service) RequestSourceForPolicyTx(ctx context.Context, store ExecutionRequestStore, in RequestExecutionIdentity) (InputContent, error) {
	return s.scopedRequestInputTx(ctx, store, in)
}
func (s *Service) scopedRequestInputTx(ctx context.Context, store ExecutionRequestStore, in RequestExecutionIdentity) (InputContent, error) {
	if s == nil || s.inputs == nil || s.inputs.cipher == nil {
		return InputContent{}, ErrUnavailable
	}
	if store == nil || !validOutcomeIDs(in.WorkspaceID, in.ProjectID, in.TaskID, in.RequestID) {
		return InputContent{}, kernel.ErrInvalid
	}
	f, found, err := store.ReadExecutionRequest(ctx, in)
	if err != nil {
		return InputContent{}, err
	}
	if !found {
		return InputContent{}, kernel.ErrNotFound
	}
	if f.Identity != in || !validOutcomeIDs(f.ActorID) {
		return InputContent{}, kernel.ErrConflict
	}
	raw, err := s.openInput(in.WorkspaceID, f.ActorID, "request:"+in.RequestID, f.Revision, f.Ciphertext)
	if err != nil {
		return InputContent{}, err
	}
	var out InputContent
	if json.Unmarshal(raw, &out) != nil {
		return InputContent{}, ErrUnavailable
	}
	if err := ValidateFrozenProductionProfile(out, f.SkillVersionID); err != nil {
		return InputContent{}, err
	}
	if err := validateFrozenSamplePolicy(out, f.SkillVersionID, f.Identity.WorkflowType); err != nil {
		return InputContent{}, err
	}
	return out, nil
}
