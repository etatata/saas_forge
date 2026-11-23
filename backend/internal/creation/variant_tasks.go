package creation

import (
	"context"
	"regexp"
	"sort"
	"time"

	"dianying.local/backend/internal/identity"
)

type VariantTaskInput struct {
	ProjectRef, ConfirmationID, Key string
	VariantKeys                     []string
}
type VariantTask struct {
	ID, VariantKey string
	CreatedAt      time.Time
}
type VariantTaskSet struct {
	WorkspaceID, ProjectRef, ProjectRevision, RequestID, ParentTaskID, ConfirmationID string
	Tasks                                                                             []VariantTask
	CreatedAt                                                                         time.Time
}
type VariantTaskStore interface {
	IntentStore
	RequireUnrestricted(context.Context, string) error
	LockOutcomeTask(context.Context, string, string) (TaskIdentity, error)
	FindVariantAction(context.Context, string, string, string) (VariantTaskSet, bool, error)
	FindVariantSet(context.Context, string, string) (VariantTaskSet, bool, error)
	FindVariantTask(context.Context, string, string, string) (VariantTask, bool, error)
	InsertVariantTask(context.Context, VariantTaskSet, VariantTask) error
	InsertVariantSet(context.Context, string, VariantTaskSet) error
	InsertVariantAction(context.Context, string, string, string, string) error
}

var variantKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

func sameVariantList(set VariantTaskSet, in VariantTaskInput, keys []string) bool {
	if set.ProjectRef != in.ProjectRef || set.ConfirmationID != in.ConfirmationID || len(set.Tasks) != len(keys) {
		return false
	}
	for i, key := range keys {
		if set.Tasks[i].VariantKey != key {
			return false
		}
	}
	return true
}

// ConfirmVariantTasksTx materializes identities only, after explicit list
// confirmation. It neither reserves credits nor starts execution.
func (s *Service) ConfirmVariantTasksTx(ctx context.Context, store VariantTaskStore, session identity.Session, wid string, in VariantTaskInput) (VariantTaskSet, error) {
	if s == nil || store == nil || session.IdentityDomain != identity.Merchant || !validOutcomeIDs(wid, in.ProjectRef, in.ConfirmationID, session.UserID) || !validActionKey(in.Key) || len(in.VariantKeys) < 1 || len(in.VariantKeys) > 1000 {
		return VariantTaskSet{}, identity.ErrInvalid
	}
	keys := append([]string(nil), in.VariantKeys...)
	sort.Strings(keys)
	for i, key := range keys {
		if !variantKey.MatchString(key) || (i > 0 && keys[i-1] == key) {
			return VariantTaskSet{}, identity.ErrInvalid
		}
	}
	if _, err := store.LockProject(ctx, wid, in.ProjectRef); err != nil {
		return VariantTaskSet{}, err
	}
	if previous, found, err := store.FindVariantAction(ctx, wid, session.UserID, in.Key); err != nil {
		return VariantTaskSet{}, err
	} else if found {
		if !sameVariantList(previous, in, keys) {
			return VariantTaskSet{}, identity.ErrConflict
		}
		return previous, nil
	}
	if previous, found, err := store.FindVariantSet(ctx, wid, in.ConfirmationID); err != nil {
		return VariantTaskSet{}, err
	} else if found {
		if !sameVariantList(previous, in, keys) {
			return VariantTaskSet{}, identity.ErrConflict
		}
		if err := store.InsertVariantAction(ctx, wid, session.UserID, in.Key, in.ConfirmationID); err != nil {
			return VariantTaskSet{}, err
		}
		return previous, nil
	}
	intent, err := s.RequireCurrentConfirmationTx(ctx, store, wid, in.ProjectRef, in.ConfirmationID)
	if err != nil {
		return VariantTaskSet{}, err
	}
	if intent.Stage != "variants" {
		return VariantTaskSet{}, identity.ErrConflict
	}
	parent, err := store.LockOutcomeTask(ctx, wid, intent.VideoTaskID)
	if err != nil {
		return VariantTaskSet{}, err
	}
	if parent.ProjectRef != in.ProjectRef || parent.Kind != "batch_parent" || intent.WorkflowType != "marketing_video" {
		return VariantTaskSet{}, identity.ErrConflict
	}
	switch parent.Status {
	case "awaiting_input", "awaiting_confirmation", "queued", "running":
	default:
		return VariantTaskSet{}, identity.ErrConflict
	}
	if err := store.RequireUnrestricted(ctx, wid); err != nil {
		return VariantTaskSet{}, err
	}
	at := s.now().UTC().Truncate(time.Microsecond)
	out := VariantTaskSet{WorkspaceID: wid, ProjectRef: in.ProjectRef, ProjectRevision: intent.ProjectRevision, RequestID: intent.RequestID, ParentTaskID: intent.VideoTaskID, ConfirmationID: in.ConfirmationID, Tasks: []VariantTask{}, CreatedAt: at}
	for _, key := range keys {
		task, found, err := store.FindVariantTask(ctx, wid, out.ParentTaskID, key)
		if err != nil {
			return VariantTaskSet{}, err
		}
		if !found {
			task = VariantTask{ID: identity.NewID(), VariantKey: key, CreatedAt: at}
			if err := store.InsertVariantTask(ctx, out, task); err != nil {
				return VariantTaskSet{}, err
			}
		}
		out.Tasks = append(out.Tasks, task)
	}
	if err := store.InsertVariantSet(ctx, session.UserID, out); err != nil {
		return VariantTaskSet{}, err
	}
	if err := store.InsertVariantAction(ctx, wid, session.UserID, in.Key, in.ConfirmationID); err != nil {
		return VariantTaskSet{}, err
	}
	return out, nil
}
