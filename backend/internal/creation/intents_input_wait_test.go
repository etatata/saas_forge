package creation

import (
	"context"
	"errors"
	"testing"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

type inputWaitIntentStore struct {
	IntentStore
	task   TaskIdentity
	intent StageIntent
}

func (s inputWaitIntentStore) LockProject(context.Context, string, string) (int64, error) {
	return 0, nil
}

func (s inputWaitIntentStore) ReadTask(context.Context, string, string) (TaskIdentity, bool, error) {
	return s.task, true, nil
}

func (s inputWaitIntentStore) FindIntent(context.Context, string, string) (StageIntent, bool, error) {
	return s.intent, true, nil
}

func (s inputWaitIntentStore) LockStage(context.Context, string, string, string) (StageHead, error) {
	return StageHead{ConfirmationID: s.intent.ConfirmationID}, nil
}

func TestInputWaitRejectsNewAndExistingConfirmations(t *testing.T) {
	ctx := context.Background()
	wid, project, task, confirmation := kernel.NewID(), kernel.NewID(), kernel.NewID(), kernel.NewID()
	store := inputWaitIntentStore{
		task:   TaskIdentity{ProjectRef: project, Kind: "single", WorkflowType: "marketing_video", Status: "awaiting_input"},
		intent: StageIntent{ProjectRef: project, VideoTaskID: task, ConfirmationID: confirmation, ProjectRevision: "0", Stage: "script"},
	}
	service := New(nil, nil)
	session := identity.Session{IdentityDomain: identity.Merchant, UserID: kernel.NewID()}
	if _, err := service.PrepareConfirmationTx(ctx, store, session, wid, IntentInput{ProjectRef: project, VideoTaskID: task, Stage: "script"}); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("prepared a confirmation while input was required: %v", err)
	}
	if _, err := service.RequireCurrentConfirmationTx(ctx, store, wid, project, confirmation); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("old confirmation stayed usable while input was required: %v", err)
	}
	if _, err := service.RequireTaskExecutionRecoveryTx(ctx, store, wid, project, task); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("allowed execution recovery while input was required: %v", err)
	}
}
