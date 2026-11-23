package application

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"

	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/media"
)

func TestWorkVersionReadPortKeepsExactSourceAndCurrentProjectAuthorization(t *testing.T) {
	f, g := workVersionGraphFixture(t)
	ctx := context.Background()
	v, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
	if err != nil {
		t.Fatal(err)
	}
	before := workStateSnapshot(t, f)
	view, err := f.service.ReadWorkVersion(ctx, f.session, f.wid, f.project, v.ID)
	if err != nil || view.Version != v || view.Output != nil {
		t.Fatal("pending identity was not readable without claiming output", err)
	}
	if !reflect.DeepEqual(before, workStateSnapshot(t, f)) {
		t.Fatal("metadata read mutated execution or media facts")
	}
	file, version := workMetadataFileFixture(t, f)
	_, out, err := publishWorkOutput(ctx, f, claimCompose(t, f), identity.NewID(), v.ID, media.FileReference{FileID: file, VersionID: version})
	if err != nil {
		t.Fatal(err)
	}
	var otherProject string
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		otherProject, _, err = f.creation.CreateProject(ctx, creationstore.New(tx, creationstore.References{}), f.wid, f.session.UserID, "另一项目", "work-read-other-project")
		if err != nil {
			return err
		}
		return creationstore.Projects(tx, f.creation).AdoptProject(ctx, f.wid, f.project, func(int64) (bool, error) { return true, nil })
	}); err != nil {
		t.Fatal(err)
	}
	view, err = f.service.ReadWorkVersion(ctx, f.session, f.wid, f.project, v.ID)
	if err != nil || view.Version != v || view.Output == nil || *view.Output != out {
		t.Fatal("new project revision replaced historical exact output", err)
	}
	wrong, err := f.service.ReadWorkVersion(ctx, f.session, f.wid, otherProject, v.ID)
	if !errors.Is(err, identity.ErrNotFound) || wrong.Version.ID != "" || wrong.Output != nil {
		t.Fatal("another project exposed version provenance", err)
	}
	if _, err := f.db.Exec(`UPDATE merchant_sessions SET revoked_at=$1 WHERE user_id=$2`, f.now(), f.session.UserID); err != nil {
		t.Fatal(err)
	}
	wrong, err = f.service.ReadWorkVersion(ctx, f.session, f.wid, f.project, v.ID)
	if !errors.Is(err, identity.ErrUnauthenticated) || wrong.Version.ID != "" || wrong.Output != nil {
		t.Fatal("revoked session read version metadata", err)
	}
}
