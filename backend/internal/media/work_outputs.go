package media

import (
	"context"
	"time"

	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
)

type FileReference struct{ FileID, VersionID string }
type OutputPublication struct {
	RunID, GraphID, NodeKey, JobID, ResultID string
	Cycle, Fence                             int64
}
type WorkOutput struct {
	WorkspaceID, WorkVersionID string
	OutputPublication
	File      filevault.ReadyFileVersion
	CreatedAt time.Time
}
type OutputStore interface {
	DBNow(context.Context) (time.Time, error)
	LockWorkVersion(context.Context, string, string) (WorkVersion, error)
	FindWorkOutput(context.Context, string, string) (WorkOutput, bool, error)
	InsertWorkOutput(context.Context, WorkOutput) error
}

func BindWorkOutputTx(ctx context.Context, store OutputStore, files filevault.VersionIdentityQueries, wid, version string, pub OutputPublication, ref FileReference) (WorkOutput, error) {
	if store == nil || files == nil || pub.Cycle < 1 || pub.Fence < 1 || !workNodeKey.MatchString(pub.NodeKey) {
		return WorkOutput{}, kernel.ErrInvalid
	}
	for _, id := range []string{wid, version, pub.RunID, pub.GraphID, pub.JobID, pub.ResultID, ref.FileID, ref.VersionID} {
		if !workID.MatchString(id) {
			return WorkOutput{}, kernel.ErrInvalid
		}
	}
	v, err := store.LockWorkVersion(ctx, wid, version)
	if err != nil {
		return WorkOutput{}, err
	}
	if v.WorkspaceID != wid || v.ID != version || v.RunID != pub.RunID || v.GraphID != pub.GraphID || v.NodeKey != pub.NodeKey {
		return WorkOutput{}, kernel.ErrConflict
	}
	fact, err := files.ReadyFileVersion(ctx, wid, ref.FileID, ref.VersionID)
	if err != nil {
		return WorkOutput{}, err
	}
	if fact.WorkspaceID != wid || fact.FileID != ref.FileID || fact.VersionID != ref.VersionID || fact.Kind != "video" || fact.ByteSize < 1 || !workDigest.MatchString(fact.SHA256) {
		return WorkOutput{}, kernel.ErrConflict
	}
	if old, found, err := store.FindWorkOutput(ctx, wid, version); err != nil {
		return WorkOutput{}, err
	} else if found {
		if old.File != fact {
			return WorkOutput{}, kernel.ErrConflict
		}
		return old, nil
	}
	at, err := store.DBNow(ctx)
	if err != nil {
		return WorkOutput{}, err
	}
	if at.IsZero() {
		return WorkOutput{}, kernel.ErrInvalid
	}
	out := WorkOutput{WorkspaceID: wid, WorkVersionID: version, OutputPublication: pub, File: fact, CreatedAt: at.UTC().Truncate(time.Microsecond)}
	if err := store.InsertWorkOutput(ctx, out); err != nil {
		return WorkOutput{}, err
	}
	return out, nil
}
