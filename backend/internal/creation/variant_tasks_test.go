package creation

import (
	"context"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
)

type variantMemory struct {
	VariantTaskStore
	intent                 StageIntent
	parent                 TaskIdentity
	revision               int64
	restricted, errorOnSet error
	writes                 int
}

func (m *variantMemory) LockProject(context.Context, string, string) (int64, error) {
	return m.revision, nil
}
func (m *variantMemory) FindVariantAction(context.Context, string, string, string) (VariantTaskSet, bool, error) {
	return VariantTaskSet{}, false, nil
}
func (m *variantMemory) FindVariantSet(context.Context, string, string) (VariantTaskSet, bool, error) {
	return VariantTaskSet{}, false, nil
}
func (m *variantMemory) FindIntent(context.Context, string, string) (StageIntent, bool, error) {
	return m.intent, true, nil
}
func (m *variantMemory) ReadTask(context.Context, string, string) (TaskIdentity, bool, error) {
	return TaskIdentity{ProjectRef: m.parent.ProjectRef, Kind: "batch_parent", Status: "awaiting_confirmation", WorkflowType: "marketing_video", RequestID: identity.NewID()}, true, nil
}
func (m *variantMemory) LockStage(context.Context, string, string, string) (StageHead, error) {
	return StageHead{ConfirmationID: m.intent.ConfirmationID}, nil
}
func (m *variantMemory) LockOutcomeTask(context.Context, string, string) (TaskIdentity, error) {
	return m.parent, nil
}
func (m *variantMemory) RequireUnrestricted(context.Context, string) error { return m.restricted }
func (m *variantMemory) FindVariantTask(context.Context, string, string, string) (VariantTask, bool, error) {
	return VariantTask{}, false, nil
}
func (m *variantMemory) InsertVariantTask(context.Context, VariantTaskSet, VariantTask) error {
	m.writes++
	return nil
}
func (m *variantMemory) InsertVariantSet(context.Context, string, VariantTaskSet) error {
	m.writes++
	return m.errorOnSet
}
func (m *variantMemory) InsertVariantAction(context.Context, string, string, string, string) error {
	m.writes++
	return nil
}

func TestVariantIdentityGatesBeforeMaterialization(t *testing.T) {
	for _, scenario := range []string{"duplicate", "empty", "unbounded", "unsafe_key", "stale", "locked_terminal", "single", "stage", "restriction"} {
		t.Run(scenario, func(t *testing.T) {
			wid, project, cid := identity.NewID(), identity.NewID(), identity.NewID()
			m := &variantMemory{intent: StageIntent{ConfirmationID: cid, ProjectRef: project, VideoTaskID: identity.NewID(), ProjectRevision: "0", Stage: "variants"}, parent: TaskIdentity{ProjectRef: project, Kind: "batch_parent", Status: "awaiting_confirmation"}}
			in := VariantTaskInput{ProjectRef: project, ConfirmationID: cid, Key: "action", VariantKeys: []string{"v1"}}
			want := identity.ErrInvalid
			switch scenario {
			case "duplicate":
				in.VariantKeys = []string{"v1", "v1"}
			case "empty":
				in.VariantKeys = nil
			case "unbounded":
				in.VariantKeys = make([]string, 1001)
			case "unsafe_key":
				in.VariantKeys = []string{"private body / key"}
			case "stale":
				m.revision = 1
				want = identity.ErrConflict
			case "locked_terminal":
				m.parent.Status = "failed"
				want = identity.ErrConflict
			case "single":
				m.parent.Kind = "single"
				want = identity.ErrConflict
			case "stage":
				m.intent.Stage = "production"
				want = identity.ErrConflict
			case "restriction":
				m.restricted = identity.ErrWorkspaceRestricted
				want = identity.ErrWorkspaceRestricted
			}
			_, err := New(nil, time.Now).ConfirmVariantTasksTx(context.Background(), m, identity.Session{IdentityDomain: identity.Merchant, UserID: identity.NewID()}, wid, in)
			if !errors.Is(err, want) || m.writes != 0 {
				t.Fatal("invalid list changed identities", m.writes, err)
			}
		})
	}
}
