package creation

import (
	"context"
	"dianying.local/backend/internal/identity"
	"math"
	"regexp"
	"strconv"
	"time"
)

type IntentInput struct{ ProjectRef, VideoTaskID, Stage, Key string }
type StageIntent struct {
	WorkflowType    string    `json:"-"`
	RequestID       string    `json:"-"`
	WorkspaceID     string    `json:"workspaceId"`
	ConfirmationID  string    `json:"confirmationId"`
	VideoTaskID     string    `json:"videoTaskId"`
	ProjectRef      string    `json:"projectRef"`
	ProjectRevision string    `json:"projectRevision"`
	Stage           string    `json:"stage"`
	Ordinal         string    `json:"ordinal"`
	CreatedAt       time.Time `json:"createdAt"`
	Superseded      bool      `json:"superseded"`
}
type TaskIdentity struct {
	ProjectRef, Kind, Status, WorkflowType, RequestID, SkillVersionID string
	CoveredRepair                                                     bool
}
type StageHead struct {
	Ordinal        int64
	ConfirmationID string
}
type IntentRecord struct {
	Intent                   StageIntent
	ActorID, Key, PreviousID string
	PreviousOrdinal          int64
}
type IntentStore interface {
	LockProject(context.Context, string, string) (int64, error)
	ReadTask(context.Context, string, string) (TaskIdentity, bool, error)
	LockStage(context.Context, string, string, string) (StageHead, error)
	FindIntent(context.Context, string, string) (StageIntent, bool, error)
	FindIntentAction(context.Context, string, string, string) (StageIntent, bool, error)
	InsertIntent(context.Context, string, IntentRecord) error
}

var stageCode = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

const taskWaitRecoveryStage = "wait_recovery"

// RequireCurrentConfirmationTx resolves a server-owned stage identity under the
// project/stage locks. A quote never supplies its own task or revision facts.
// A known but stale confirmation returns its frozen identity with ErrConflict
// so an authorized caller can record a rejection after rolling back.
func (s *Service) RequireCurrentConfirmationTx(ctx context.Context, store IntentStore, wid, project, id string) (StageIntent, error) {
	return s.requireCurrentConfirmationTx(ctx, store, wid, project, id, false, false)
}

// RequireRecoveryConfirmationTx permits an explicit execution recovery of the
// original failed/canceled task, while retaining current intent and revision
// checks. Finished delivery and user-not-continued need their own business flow.
func (s *Service) RequireRecoveryConfirmationTx(ctx context.Context, store IntentStore, wid, project, id string) (StageIntent, error) {
	return s.requireCurrentConfirmationTx(ctx, store, wid, project, id, true, false)
}

func (s *Service) RequireTaskWaitRecoveryConfirmationTx(ctx context.Context, store IntentStore, wid, project, id string) (StageIntent, error) {
	return s.requireCurrentConfirmationTx(ctx, store, wid, project, id, false, true)
}

func (s *Service) RequireReleasedPreviewProductionConfirmationTx(ctx context.Context, store IntentStore, wid, project, id string) (StageIntent, error) {
	return s.requireScopedConfirmationTx(ctx, store, wid, project, id, false, false, taskWaitRecoveryStage)
}

func (s *Service) RequireMarketingRegenerationConfirmationTx(ctx context.Context, store IntentStore, wid, project, id string, expired bool) (StageIntent, error) {
	return s.requireScopedConfirmationTx(ctx, store, wid, project, id, false, expired, "marketing_regeneration")
}

// RequireTaskExecutionRecoveryTx is shared by confirmed script and storyboard
// commands. A completed delivery or an expired user wait cannot be reopened by
// a low-level execution retry; their business flows require a new authorization.
func (s *Service) RequireTaskExecutionRecoveryTx(ctx context.Context, store IntentStore, wid, project, taskID string) (TaskIdentity, error) {
	if s == nil || store == nil || !validOutcomeIDs(wid, project, taskID) {
		return TaskIdentity{}, identity.ErrInvalid
	}
	task, found, err := store.ReadTask(ctx, wid, taskID)
	if err != nil {
		return TaskIdentity{}, err
	}
	if !found || task.ProjectRef != project {
		return TaskIdentity{}, identity.ErrNotFound
	}
	if task.CoveredRepair {
		return TaskIdentity{}, identity.ErrConflict
	}
	switch task.Status {
	case "awaiting_input", "succeeded", "user_not_continued":
		return TaskIdentity{}, identity.ErrConflict
	}
	return task, nil
}

func (s *Service) requireCurrentConfirmationTx(ctx context.Context, store IntentStore, wid, project, id string, recovery, taskWait bool) (StageIntent, error) {
	stage := ""
	if taskWait {
		stage = taskWaitRecoveryStage
	}
	return s.requireScopedConfirmationTx(ctx, store, wid, project, id, recovery, taskWait, stage)
}

func (s *Service) requireScopedConfirmationTx(ctx context.Context, store IntentStore, wid, project, id string, recovery, taskWait bool, stage string) (StageIntent, error) {
	if s == nil || store == nil || !projectID.MatchString(project) || !projectID.MatchString(id) {
		return StageIntent{}, identity.ErrInvalid
	}
	revision, err := store.LockProject(ctx, wid, project)
	if err != nil {
		return StageIntent{}, err
	}
	out, found, err := store.FindIntent(ctx, wid, id)
	if err != nil {
		return StageIntent{}, err
	}
	if !found || out.ProjectRef != project {
		return StageIntent{}, identity.ErrNotFound
	}
	scoped := out.Stage == taskWaitRecoveryStage || out.Stage == "marketing_regeneration"
	if out.Superseded || out.ProjectRevision != strconv.FormatInt(revision, 10) || scoped != (stage != "") || scoped && stage != out.Stage {
		return out, identity.ErrConflict
	}
	task, found, err := store.ReadTask(ctx, wid, out.VideoTaskID)
	if err != nil {
		return StageIntent{}, err
	}
	if !found || task.ProjectRef != project {
		return StageIntent{}, identity.ErrNotFound
	}
	if task.CoveredRepair {
		return StageIntent{}, identity.ErrConflict
	}
	if taskWait && task.Status != "user_not_continued" {
		return out, identity.ErrConflict
	}
	switch task.Status {
	case "awaiting_input", "succeeded":
		return out, identity.ErrConflict
	case "user_not_continued":
		if !taskWait {
			return out, identity.ErrConflict
		}
	case "failed", "canceled":
		if !recovery {
			return out, identity.ErrConflict
		}
	}
	head, err := store.LockStage(ctx, wid, out.VideoTaskID, out.Stage)
	if err != nil {
		return StageIntent{}, err
	}
	if head.ConfirmationID != id {
		return out, identity.ErrConflict
	}
	out.WorkflowType = task.WorkflowType
	out.RequestID = task.RequestID
	return out, nil
}

// PrepareConfirmationTx preserves the current stage identity across requotes.
func (s *Service) PrepareConfirmationTx(ctx context.Context, store IntentStore, session identity.Session, wid string, in IntentInput) (StageIntent, error) {
	if in.Key != "" {
		return StageIntent{}, identity.ErrInvalid
	}
	return s.prepareIntent(ctx, store, session, wid, in, false, false)
}

// BeginNextConfirmationTx is an explicit new-intent action. Ordinary quote
// creation must not call it; the application must apply the responsibility gate.
func (s *Service) BeginNextConfirmationTx(ctx context.Context, store IntentStore, session identity.Session, wid string, in IntentInput) (StageIntent, error) {
	if !validActionKey(in.Key) {
		return StageIntent{}, identity.ErrInvalid
	}
	return s.prepareIntent(ctx, store, session, wid, in, true, false)
}

// PrepareTaskWaitRecoveryConfirmationTx is called after the application proves
// the exact scoped expiry and locks its project. An issued draft grants no run.
func (s *Service) PrepareTaskWaitRecoveryConfirmationTx(ctx context.Context, store IntentStore, session identity.Session, wid, project, task, key string) (StageIntent, error) {
	if !validActionKey(key) {
		return StageIntent{}, identity.ErrInvalid
	}
	return s.prepareIntent(ctx, store, session, wid, IntentInput{ProjectRef: project, VideoTaskID: task, Stage: taskWaitRecoveryStage, Key: key}, true, true)
}

func (s *Service) PrepareReleasedPreviewProductionConfirmationTx(ctx context.Context, store IntentStore, session identity.Session, wid, project, task, key string) (StageIntent, error) {
	if !validActionKey(key) {
		return StageIntent{}, identity.ErrInvalid
	}
	return s.prepareIntentForTaskStatus(ctx, store, session, wid, IntentInput{ProjectRef: project, VideoTaskID: task, Stage: taskWaitRecoveryStage, Key: key}, true, true, "awaiting_confirmation")
}

// PrepareMarketingRegenerationConfirmationTx is called after the application
// verifies the original preview and any expired funding. The intent itself
// grants neither a reservation nor a run.
func (s *Service) PrepareMarketingRegenerationConfirmationTx(ctx context.Context, store IntentStore, session identity.Session, wid, project, task, key string) (StageIntent, error) {
	if !validActionKey(key) {
		return StageIntent{}, identity.ErrInvalid
	}
	return s.prepareIntent(ctx, store, session, wid, IntentInput{ProjectRef: project, VideoTaskID: task, Stage: "marketing_regeneration", Key: key}, true, true)
}

func (s *Service) replayIntentAction(ctx context.Context, store IntentStore, session identity.Session, wid string, in IntentInput) (StageIntent, bool, error) {
	out, found, err := store.FindIntentAction(ctx, wid, session.UserID, in.Key)
	if err != nil || !found {
		return out, found, err
	}
	if out.ProjectRef != in.ProjectRef || out.VideoTaskID != in.VideoTaskID || out.Stage != in.Stage {
		return StageIntent{}, false, identity.ErrConflict
	}
	return out, true, nil
}
func (s *Service) prepareIntent(ctx context.Context, store IntentStore, session identity.Session, wid string, in IntentInput, next, taskWait bool) (StageIntent, error) {
	status := ""
	if in.Stage == taskWaitRecoveryStage {
		status = "user_not_continued"
	}
	return s.prepareIntentForTaskStatus(ctx, store, session, wid, in, next, taskWait, status)
}

func (s *Service) prepareIntentForTaskStatus(ctx context.Context, store IntentStore, session identity.Session, wid string, in IntentInput, next, taskWait bool, status string) (StageIntent, error) {
	regeneration := in.Stage == "marketing_regeneration"
	if s == nil || store == nil || session.IdentityDomain != identity.Merchant || !projectID.MatchString(in.ProjectRef) || !projectID.MatchString(in.VideoTaskID) ||
		!stageCode.MatchString(in.Stage) || taskWait != (in.Stage == taskWaitRecoveryStage || regeneration) {
		return StageIntent{}, identity.ErrInvalid
	}
	if next {
		if out, found, err := s.replayIntentAction(ctx, store, session, wid, in); err != nil || found {
			return out, err
		}
	}
	revision, err := store.LockProject(ctx, wid, in.ProjectRef)
	if err != nil {
		return StageIntent{}, err
	}
	if next {
		if out, found, err := s.replayIntentAction(ctx, store, session, wid, in); err != nil || found {
			return out, err
		}
	}
	task, found, err := store.ReadTask(ctx, wid, in.VideoTaskID)
	if err != nil {
		return StageIntent{}, err
	}
	if !found || task.ProjectRef != in.ProjectRef {
		return StageIntent{}, identity.ErrNotFound
	}
	if task.CoveredRepair || taskWait && task.WorkflowType != "marketing_video" ||
		(status != "" && task.Status != status) ||
		regeneration && task.Status != "awaiting_confirmation" && task.Status != "user_not_continued" {
		return StageIntent{}, identity.ErrConflict
	}
	switch task.Status {
	case "awaiting_input", "succeeded", "failed", "canceled":
		return StageIntent{}, identity.ErrConflict
	case "user_not_continued":
		if !taskWait {
			return StageIntent{}, identity.ErrConflict
		}
	}
	head, err := store.LockStage(ctx, wid, in.VideoTaskID, in.Stage)
	if err != nil {
		return StageIntent{}, err
	}
	if !next && head.ConfirmationID != "" {
		current, found, err := store.FindIntent(ctx, wid, head.ConfirmationID)
		if err != nil {
			return StageIntent{}, err
		}
		if !found {
			return StageIntent{}, identity.ErrConflict
		}
		if current.ProjectRevision == strconv.FormatInt(revision, 10) && !current.Superseded {
			return current, nil
		}
	}
	if head.Ordinal == math.MaxInt64 {
		return StageIntent{}, identity.ErrConflict
	}
	out := StageIntent{WorkspaceID: wid, ConfirmationID: identity.NewID(), VideoTaskID: in.VideoTaskID, ProjectRef: in.ProjectRef, ProjectRevision: strconv.FormatInt(revision, 10), Stage: in.Stage, Ordinal: strconv.FormatInt(head.Ordinal+1, 10), CreatedAt: s.now().UTC()}
	if err := store.InsertIntent(ctx, wid, IntentRecord{Intent: out, ActorID: session.UserID, Key: in.Key, PreviousID: head.ConfirmationID, PreviousOrdinal: head.Ordinal}); err != nil {
		return StageIntent{}, err
	}
	return out, nil
}
