package application

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestWorkVersionDatabaseRejectsCrossedSpaceTaskAndNodeFacts(t *testing.T) {
	f, g := workVersionGraphFixture(t)
	ctx := context.Background()
	space, err := f.auth.WorkspaceService(f.session).CreateWorkspace(ctx, kernel.Actor{Domain: f.session.IdentityDomain, UserID: f.session.UserID}, "另一空间", "work-foreign-space")
	if err != nil {
		t.Fatal(err)
	}
	draft := f.save(t, "work-other-task", "另一份受理参数", "0")
	other, err := f.service.SubmitInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "work-other-task"})
	if err != nil {
		t.Fatal(err)
	}
	source := media.VersionSource{WorkScope: media.WorkScope{WorkspaceID: f.wid, ProjectID: f.project, RequestID: g.Scope.RequestID, TaskID: g.Scope.TaskID, TaskKind: "single", VariantKey: "single"}, CompositionOrigin: media.CompositionOrigin{RunID: g.Scope.RunID, GraphID: g.ID, NodeKey: "compose", InputDigest: strings.Repeat("a", 64), SpecDigest: strings.Repeat("b", 64)}}
	for _, kind := range []string{"space", "task_request", "task_kind", "graph", "node_digest"} {
		t.Run(kind, func(t *testing.T) {
			bad := source
			switch kind {
			case "space":
				bad.WorkspaceID = space.WorkspaceID
			case "task_request":
				bad.TaskID = other.VideoTaskID
				bad.RequestID = other.RequestID
			case "task_kind":
				bad.TaskKind = "variant"
			case "graph":
				bad.GraphID = identity.NewID()
			case "node_digest":
				bad.InputDigest = strings.Repeat("d", 64)
			}
			before := workStateSnapshot(t, f)
			err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error { _, err := media.PrepareWorkVersionTx(ctx, mediastore.New(tx), bad); return err })
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) || pgerr.Code != "23503" {
				t.Fatal("crossed source bypassed compound foreign keys", kind, err)
			}
			if !reflect.DeepEqual(before, workStateSnapshot(t, f)) {
				t.Fatal("rejected source retained work or version")
			}
		})
	}
}

func TestWorkOutputDatabaseRejectsWrongPublicationAndFileIdentity(t *testing.T) {
	f, g := workVersionGraphFixture(t)
	ctx := context.Background()
	v, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
	if err != nil {
		t.Fatal(err)
	}
	file, version := workMetadataFileFixture(t, f)
	imageVersion := identity.NewID()
	if _, err := f.db.Exec(`INSERT INTO file_versions(id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at) SELECT $1,workspace_id,file_id,state,sha256,byte_size,jsonb_set(media,'{kind}','"image"'),policy_version,clock_timestamp() FROM file_versions WHERE id=$2`, imageVersion, version); err != nil {
		t.Fatal(err)
	}
	j := claimCompose(t, f)
	for _, kind := range []string{"hash", "size", "node", "cycle", "result", "missing_checkpoint", "nonvideo_file"} {
		t.Run(kind, func(t *testing.T) {
			before := workStateSnapshot(t, f)
			err := workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
				_, err := workflow.CompleteJobTx(ctx, workflowstore.New(tx), j.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, r workflow.JobResult) error {
					if kind != "missing_checkpoint" {
						if err := workflow.SaveDAGCheckpointTx(ctx, workflowstore.New(tx), r, strings.Repeat("c", 64)); err != nil {
							return err
						}
					}
					store := mediastore.New(tx)
					at, err := store.DBNow(ctx)
					if err != nil {
						return err
					}
					o := media.WorkOutput{WorkspaceID: f.wid, WorkVersionID: v.ID, OutputPublication: media.OutputPublication{RunID: r.RunID, GraphID: g.ID, NodeKey: "compose", JobID: j.JobID, ResultID: r.ID, Cycle: 1, Fence: j.Fence}, CreatedAt: at}
					o.File.WorkspaceID = f.wid
					o.File.FileID = file
					o.File.VersionID = version
					o.File.SHA256 = strings.Repeat("c", 64)
					o.File.ByteSize = 64
					o.File.Kind = "video"
					switch kind {
					case "hash":
						o.File.SHA256 = strings.Repeat("d", 64)
					case "size":
						o.File.ByteSize++
					case "node":
						o.NodeKey = "another"
					case "cycle":
						o.Cycle++
					case "result":
						o.ResultID = identity.NewID()
					case "nonvideo_file":
						o.File.VersionID = imageVersion
					}
					return store.InsertWorkOutput(ctx, o)
				})
				return err
			})
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) && !errors.Is(err, workflow.ErrLeaseLost) {
				t.Fatal("invalid direct output publication accepted", kind, err)
			}
			if kind == "nonvideo_file" {
				if pgerr == nil || pgerr.Code != "P0001" || pgerr.Message != "MEDIA_OUTPUT_FILE_NOT_VIDEO" {
					t.Fatal("non-video file passed composition identity guard", err)
				}
			} else if pgerr != nil && pgerr.Code != "23503" && !errors.Is(err, workflow.ErrLeaseLost) {
				t.Fatal("wrong database rejection", kind, err)
			}
			if !reflect.DeepEqual(before, workStateSnapshot(t, f)) {
				t.Fatal("invalid direct output retained partial result or file binding")
			}
		})
	}
	if _, _, err := publishWorkOutput(ctx, f, j, identity.NewID(), v.ID, media.FileReference{FileID: file, VersionID: version}); err != nil {
		t.Fatal("valid source rejected after all rolled-back probes", err)
	}
	for _, query := range []string{`UPDATE works SET variant_key='another'`, `DELETE FROM work_versions`, `UPDATE work_version_outputs SET file_sha256=repeat('d',64)`, `TRUNCATE work_version_outputs CASCADE`, `TRUNCATE works CASCADE`} {
		_, err := f.db.Exec(query)
		var pgerr *pgconn.PgError
		if !errors.As(err, &pgerr) || pgerr.Message != "MEDIA_IDENTITY_IMMUTABLE" {
			t.Fatal("immutable media history could be rewritten", query, err)
		}
	}
}

func TestWorkOutputRejectsCrossSpaceOrMismatchedFileReference(t *testing.T) {
	f, g := workVersionGraphFixture(t)
	ctx := context.Background()
	v, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, workInput(g))
	if err != nil {
		t.Fatal(err)
	}
	file, version := workMetadataFileFixture(t, f)
	space, err := f.auth.WorkspaceService(f.session).CreateWorkspace(ctx, kernel.Actor{Domain: f.session.IdentityDomain, UserID: f.session.UserID}, "文件的另一空间", "work-file-other-space")
	if err != nil {
		t.Fatal(err)
	}
	foreign := f
	foreign.wid = space.WorkspaceID
	foreignFile, foreignVersion := workMetadataFileFixture(t, foreign)
	secondFile, secondVersion := workMetadataFileFixture(t, f)
	pending := identity.NewID()
	if _, err := f.db.Exec(`INSERT INTO file_versions(id,workspace_id,file_id,state,policy_version,created_at) VALUES($1,$2,$3,'pending','dev-media-v1',clock_timestamp())`, pending, f.wid, file); err != nil {
		t.Fatal(err)
	}
	j := claimCompose(t, f)
	for _, ref := range []media.FileReference{{FileID: foreignFile, VersionID: foreignVersion}, {FileID: secondFile, VersionID: version}, {FileID: file, VersionID: secondVersion}, {FileID: file, VersionID: pending}} {
		before := workStateSnapshot(t, f)
		if _, _, err := publishWorkOutput(ctx, f, j, identity.NewID(), v.ID, ref); !errors.Is(err, identity.ErrNotFound) {
			t.Fatal("file identity crossed workspace or logical file", err)
		}
		if !reflect.DeepEqual(before, workStateSnapshot(t, f)) {
			t.Fatal("rejected file retained result, checkpoint or media binding")
		}
	}
}
