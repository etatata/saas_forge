package media

import (
	"bytes"
	"context"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"time"
)

type CompositionBinding struct {
	WorkspaceID, WorkVersionID, LogicalInputDigest, MaterializedInputDigest, SpecDigest string
	Manifest                                                                            json.RawMessage
	CreatedAt                                                                           time.Time
}
type CompositionBindingStore interface {
	DBNow(context.Context) (time.Time, error)
	FindWorkVersion(context.Context, string, string) (WorkVersion, bool, error)
	FindCompositionBinding(context.Context, string, string) (CompositionBinding, bool, error)
	InsertCompositionBinding(context.Context, CompositionBinding) error
}

func CompositionSpecDigest(spec CompositionSpec) string {
	raw, _ := json.Marshal(spec)
	return compositionDigest(raw)
}
func CompositionBindingMatches(b CompositionBinding, v WorkVersion, p CompositionPlan) bool {
	return b.WorkspaceID == v.WorkspaceID && b.WorkVersionID == v.ID && b.LogicalInputDigest == v.InputDigest && b.MaterializedInputDigest == p.InputDigest() && b.SpecDigest == v.SpecDigest && b.SpecDigest == p.SpecDigest() && p.Manifest().WorkspaceID == v.WorkspaceID && bytes.Equal(b.Manifest, p.canonical)
}
func BindCompositionPlanTx(ctx context.Context, s CompositionBindingStore, wid, version string, p CompositionPlan) (CompositionBinding, error) {
	if s == nil || !workID.MatchString(wid) || !workID.MatchString(version) || !workDigest.MatchString(p.InputDigest()) || !workDigest.MatchString(p.SpecDigest()) {
		return CompositionBinding{}, kernel.ErrInvalid
	}
	v, found, e := s.FindWorkVersion(ctx, wid, version)
	if e != nil {
		return CompositionBinding{}, e
	}
	if !found {
		return CompositionBinding{}, kernel.ErrNotFound
	}
	if v.SpecDigest != p.SpecDigest() || p.Manifest().WorkspaceID != wid {
		return CompositionBinding{}, kernel.ErrConflict
	}
	old, found, e := s.FindCompositionBinding(ctx, wid, version)
	if e != nil {
		return CompositionBinding{}, e
	}
	if found {
		if !CompositionBindingMatches(old, v, p) {
			return CompositionBinding{}, kernel.ErrConflict
		}
		old.Manifest = append(json.RawMessage(nil), old.Manifest...)
		return old, nil
	}
	at, e := s.DBNow(ctx)
	if e != nil {
		return CompositionBinding{}, e
	}
	b := CompositionBinding{WorkspaceID: wid, WorkVersionID: version, LogicalInputDigest: v.InputDigest, MaterializedInputDigest: p.InputDigest(), SpecDigest: p.SpecDigest(), Manifest: append(json.RawMessage(nil), p.canonical...), CreatedAt: at.UTC().Truncate(time.Microsecond)}
	if e = s.InsertCompositionBinding(ctx, b); e != nil {
		return CompositionBinding{}, e
	}
	b.Manifest = append(json.RawMessage(nil), b.Manifest...)
	return b, nil
}
