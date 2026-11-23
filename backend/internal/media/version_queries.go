package media

import (
	"context"

	"dianying.local/backend/internal/kernel"
)

// WorkVersionView exposes immutable source and exact optional output identity.
// It grants no byte access, delivery status or technical/review acceptance.
type WorkVersionView struct {
	Version WorkVersion
	Output  *WorkOutput
}
type VersionQueries interface {
	FindWorkVersion(context.Context, string, string) (WorkVersion, bool, error)
	FindWorkOutput(context.Context, string, string) (WorkOutput, bool, error)
}

func ReadWorkVersionTx(ctx context.Context, queries VersionQueries, wid, id string) (WorkVersionView, error) {
	if queries == nil || !workID.MatchString(wid) || !workID.MatchString(id) {
		return WorkVersionView{}, kernel.ErrInvalid
	}
	v, found, err := queries.FindWorkVersion(ctx, wid, id)
	if err != nil {
		return WorkVersionView{}, err
	}
	if !found {
		return WorkVersionView{}, kernel.ErrNotFound
	}
	if v.WorkspaceID != wid || v.ID != id {
		return WorkVersionView{}, kernel.ErrConflict
	}
	out := WorkVersionView{Version: v}
	if output, found, err := queries.FindWorkOutput(ctx, wid, id); err != nil {
		return WorkVersionView{}, err
	} else if found {
		if output.WorkspaceID != wid || output.WorkVersionID != id || output.RunID != v.RunID || output.GraphID != v.GraphID || output.NodeKey != v.NodeKey {
			return WorkVersionView{}, kernel.ErrConflict
		}
		out.Output = &output
	}
	return out, nil
}
