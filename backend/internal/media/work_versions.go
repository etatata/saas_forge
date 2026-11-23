package media

import (
	"context"
	"errors"
	"regexp"
	"time"
	"unicode/utf8"

	"dianying.local/backend/internal/kernel"
)

var ErrUnavailable = errors.New("media version unavailable")

type WorkScope struct{ WorkspaceID, ProjectID, RequestID, TaskID, TaskKind, VariantKey string }
type CompositionOrigin struct {
	RunID, GraphID, NodeKey, InputDigest, SpecDigest string
	NodeKind                                         string `json:"-"`
}
type VersionSource struct {
	WorkScope
	CompositionOrigin
	ProductionRange
}

type ProductionRange struct {
	Purpose    string `json:"purpose"`
	UnitID     string `json:"unitId"`
	EndMS      int64  `json:"endMs"`
	DurationMS int64  `json:"durationMs"`
}

const (
	SampleProduction = "sample"
	FinalProduction  = "final"
)

func (r ProductionRange) AllowsFinal() bool {
	return r == (ProductionRange{}) || r.Purpose == FinalProduction && r.valid()
}

func (r ProductionRange) valid() bool {
	if r == (ProductionRange{}) {
		return true
	}
	return workID.MatchString(r.UnitID) && r.EndMS > 0 &&
		(r.Purpose == SampleProduction && r.EndMS < r.DurationMS ||
			r.Purpose == FinalProduction && r.EndMS == r.DurationMS)
}

type Work struct {
	ID string
	WorkScope
	CreatedAt time.Time
}
type WorkVersion struct {
	ID, WorkID, ComposeJobID string
	VersionSource
	Ordinal   int64
	CreatedAt time.Time
}

type VersionStore interface {
	DBNow(context.Context) (time.Time, error)
	FindVersionByOrigin(context.Context, string, string, string) (WorkVersion, bool, error)
	LockOrCreateWork(context.Context, Work) (Work, error)
	NextWorkOrdinal(context.Context, string, string) (int64, error)
	InsertWorkVersion(context.Context, WorkVersion) error
}

var workID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var workNodeKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
var workDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (s VersionSource) valid() bool {
	for _, id := range []string{s.WorkspaceID, s.ProjectID, s.RequestID, s.TaskID, s.RunID, s.GraphID} {
		if !workID.MatchString(id) {
			return false
		}
	}
	if s.TaskKind == "single" {
		if s.VariantKey != "single" {
			return false
		}
	} else if s.TaskKind != "variant" || s.VariantKey == "" || !utf8.ValidString(s.VariantKey) || utf8.RuneCountInString(s.VariantKey) > 128 {
		return false
	}
	return s.ProductionRange.valid() && (s.NodeKind == "" || s.NodeKind == "wait_recovery_compose") && workNodeKey.MatchString(s.NodeKey) && workDigest.MatchString(s.InputDigest) && workDigest.MatchString(s.SpecDigest)
}

func PrepareWorkVersionTx(ctx context.Context, store VersionStore, source VersionSource) (WorkVersion, error) {
	if store == nil || !source.valid() {
		return WorkVersion{}, kernel.ErrInvalid
	}
	find := func() (WorkVersion, bool, error) {
		v, found, err := store.FindVersionByOrigin(ctx, source.WorkspaceID, source.GraphID, source.NodeKey)
		if err != nil {
			return WorkVersion{}, false, err
		}
		if found && (v.VersionSource != source || v.Ordinal < 1 || !workID.MatchString(v.ID) || !workID.MatchString(v.WorkID) || !workID.MatchString(v.ComposeJobID)) {
			return WorkVersion{}, false, kernel.ErrConflict
		}
		return v, found, nil
	}
	if old, found, err := find(); err != nil || found {
		return old, err
	}
	at, err := store.DBNow(ctx)
	if err != nil {
		return WorkVersion{}, err
	}
	if at.IsZero() {
		return WorkVersion{}, kernel.ErrInvalid
	}
	at = at.UTC().Truncate(time.Microsecond)
	w, err := store.LockOrCreateWork(ctx, Work{ID: kernel.NewID(), WorkScope: source.WorkScope, CreatedAt: at})
	if err != nil {
		return WorkVersion{}, err
	}
	if w.WorkScope != source.WorkScope || !workID.MatchString(w.ID) {
		return WorkVersion{}, kernel.ErrConflict
	}
	// The shared work lock serializes both new intents and concurrent original
	// intent replays. Identical content never supplies an idempotency key.
	if old, found, err := find(); err != nil || found {
		return old, err
	}
	ordinal, err := store.NextWorkOrdinal(ctx, source.WorkspaceID, w.ID)
	if err != nil {
		return WorkVersion{}, err
	}
	if ordinal < 1 {
		return WorkVersion{}, kernel.ErrConflict
	}
	v := WorkVersion{ID: kernel.NewID(), WorkID: w.ID, ComposeJobID: kernel.NewID(), VersionSource: source, Ordinal: ordinal, CreatedAt: at}
	if err := store.InsertWorkVersion(ctx, v); err != nil {
		return WorkVersion{}, err
	}
	return v, nil
}
