package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"time"

	"dianying.local/backend/internal/kernel"
)

// PlatformRepairCommand is a distinct local root command. Its paid unit and
// confirmation identify the original charge, never a second paid confirmation.
type PlatformRepairCommand struct {
	ID, SourceRunID, SourceRootJobID, SourceDocumentDigest, CompilerRule string
	Digest                                                               string
	Snapshot                                                             json.RawMessage
	Run                                                                  Run
}
type PlatformRepairRunStore interface {
	LockUnit(context.Context, string) error
	FindPlatformRepairRun(context.Context, string, string) (PlatformRepairCommand, bool, error)
	InsertPlatformRepairRun(context.Context, PlatformRepairCommand) error
	InsertStartJob(context.Context, Run) error
	AppendRunReady(context.Context, Run) error
	InsertPlatformRepairCommand(context.Context, PlatformRepairCommand) error
}

func StartPlatformRepairRunTx(ctx context.Context, s PlatformRepairRunStore, in PlatformRepairCommand, at time.Time) (PlatformRepairCommand, error) {
	var empty PlatformRepairCommand
	r := in.Run
	if s == nil || at.IsZero() || r.ProjectRevision < 0 || r.WorkflowType != "marketing_video" || r.Stage != "repair" || !dagDigest.MatchString(in.SourceDocumentDigest) || in.CompilerRule == "" || !json.Valid(in.Snapshot) {
		return empty, kernel.ErrInvalid
	}
	for _, id := range []string{in.ID, in.SourceRunID, in.SourceRootJobID, r.WorkspaceID, r.ProjectID, r.VideoTaskID, r.RequestID, r.ConfirmationID, r.UnitID} {
		if !runUUID.MatchString(id) {
			return empty, kernel.ErrInvalid
		}
	}
	if e := s.LockUnit(ctx, r.UnitID); e != nil {
		return empty, e
	}
	old, found, e := s.FindPlatformRepairRun(ctx, r.WorkspaceID, in.ID)
	if e != nil {
		return empty, e
	}
	if found {
		a, b := old, in
		a.Run.ID = ""
		a.Run.JobID = ""
		a.Run.CreatedAt = time.Time{}
		b.Run.ID = ""
		b.Run.JobID = ""
		b.Run.CreatedAt = time.Time{}
		var aj, bj any
		if json.Unmarshal(a.Snapshot, &aj) != nil || json.Unmarshal(b.Snapshot, &bj) != nil {
			return empty, kernel.ErrConflict
		}
		a.Digest = ""
		b.Digest = ""
		a.Snapshot = nil
		b.Snapshot = nil
		if !reflect.DeepEqual(a, b) || !reflect.DeepEqual(aj, bj) {
			return empty, kernel.ErrConflict
		}
		return old, nil
	}
	in.Run.ID = kernel.NewID()
	in.Run.JobID = kernel.NewID()
	in.Run.CreatedAt = at.UTC().Truncate(time.Microsecond)
	in.Digest, e = PlatformRepairCommandDigest(in)
	if e != nil {
		return empty, e
	}
	if e = s.InsertPlatformRepairRun(ctx, in); e != nil {
		return empty, e
	}
	if e = s.InsertStartJob(ctx, in.Run); e != nil {
		return empty, e
	}
	if e = s.AppendRunReady(ctx, in.Run); e != nil {
		return empty, e
	}
	if e = s.InsertPlatformRepairCommand(ctx, in); e != nil {
		return empty, e
	}
	return in, nil
}

// The new command digest binds new execution identities and its frozen source;
// it is never the original merchant confirmation's document digest.
func PlatformRepairCommandDigest(c PlatformRepairCommand) (string, error) {
	c.Digest = ""
	var snapshot any
	if json.Unmarshal(c.Snapshot, &snapshot) != nil {
		return "", kernel.ErrInvalid
	}
	raw, e := json.Marshal(snapshot)
	if e != nil {
		return "", e
	}
	c.Snapshot = raw
	raw, e = json.Marshal(c)
	if e != nil {
		return "", e
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
