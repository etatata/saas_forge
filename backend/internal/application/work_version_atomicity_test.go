package application

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/media"
	"github.com/jackc/pgx/v5/pgconn"
)

func rejectWorkWrite(t *testing.T, f admissionFixture, table string, commit bool) {
	t.Helper()
	trigger := fmt.Sprintf(`CREATE TRIGGER work_write_rejection BEFORE INSERT ON %s FOR EACH ROW EXECUTE FUNCTION reject_work_write()`, table)
	if commit {
		trigger = fmt.Sprintf(`CREATE CONSTRAINT TRIGGER zzzz_work_commit_rejection AFTER INSERT ON %s DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_work_write()`, table)
	}
	if _, err := f.db.Exec(`CREATE FUNCTION reject_work_write() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'SYNTHETIC_WORK_WRITE';END$$;` + trigger); err != nil {
		t.Fatal(err)
	}
}
func requireWorkWriteError(t *testing.T, err error) {
	t.Helper()
	var pgerr *pgconn.PgError
	if !errors.As(err, &pgerr) || pgerr.Code != "P0001" || pgerr.Message != "SYNTHETIC_WORK_WRITE" {
		t.Fatal("did not reach intended work persistence fault", err)
	}
}

func TestWorkVersionWritesAndCommitFailureReturnNoIdentityAndRollback(t *testing.T) {
	for _, point := range []struct {
		table  string
		commit bool
	}{{"works", false}, {"work_versions", false}, {"work_versions", true}} {
		t.Run(fmt.Sprintf("%s_commit_%t", point.table, point.commit), func(t *testing.T) {
			f, g := workVersionGraphFixture(t)
			before := workStateSnapshot(t, f)
			rejectWorkWrite(t, f, point.table, point.commit)
			v, err := f.service.PrepareWorkVersion(context.Background(), f.session, f.wid, f.project, workInput(g))
			requireWorkWriteError(t, err)
			if v != (media.WorkVersion{}) || !reflect.DeepEqual(before, workStateSnapshot(t, f)) {
				t.Fatal("failed version transaction returned identity or retained partial facts")
			}
		})
	}
}

func TestWorkOutputWritesAndCommitFailureRollbackResultCheckpointAndBinding(t *testing.T) {
	for _, commit := range []bool{false, true} {
		t.Run(fmt.Sprintf("commit_%t", commit), func(t *testing.T) {
			f, g := workVersionGraphFixture(t)
			ctx := context.Background()
			v, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
			if err != nil {
				t.Fatal(err)
			}
			file, version := workMetadataFileFixture(t, f)
			j := claimCompose(t, f)
			before := workStateSnapshot(t, f)
			rejectWorkWrite(t, f, "work_version_outputs", commit)
			r, out, err := publishWorkOutput(ctx, f, j, identity.NewID(), v.ID, media.FileReference{FileID: file, VersionID: version})
			requireWorkWriteError(t, err)
			if r.ID != "" || out.WorkVersionID != "" || !reflect.DeepEqual(before, workStateSnapshot(t, f)) {
				t.Fatal("failed output transaction returned receipt or retained partial facts")
			}
		})
	}
}
