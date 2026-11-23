package application

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestVariantAssociationsRejectCrossedIdentitiesAndMutation(t *testing.T) {
	f, parent, intent := variantFixture(t)
	ctx := context.Background()
	set, err := f.service.ConfirmVariantTasks(ctx, f.session, f.wid, creation.VariantTaskInput{ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, Key: "sql-set", VariantKeys: []string{"v1", "v2"}})
	if err != nil {
		t.Fatal(err)
	}
	var next creation.StageIntent
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		next, err = f.creation.BeginNextConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, creation.IntentInput{ProjectRef: f.project, VideoTaskID: parent.VideoTaskID, Stage: "variants", Key: "next-sql-set"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	before := variantSnapshot(t, f.db)
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		for _, scenario := range []string{"workspace", "request", "parent", "key", "task", "confirmation", "event_shape", "revision", "header_project", "count", "mutate_set", "delete_member", "mutate_action"} {
			if _, err := tx.Exec(`SAVEPOINT bad_variant`); err != nil {
				t.Fatal(err)
			}
			want := "23503"
			var constraints []string
			var err error
			switch scenario {
			case "event_shape":
				want = "23514"
				constraints = []string{"creation_variant_event_shape"}
				_, err = tx.Exec(`INSERT INTO creation_task_events(id,workspace_id,video_task_id,kind,occurred_at,recorded_at) VALUES($1,$2,$3,'variants_confirmed',$4,$4)`, identity.NewID(), f.wid, parent.VideoTaskID, f.now())
			case "revision", "header_project", "count":
				constraints = []string{"creation_variant_set_confirmation_fk"}
				project, revision, count := f.project, "0", 1
				if scenario == "revision" {
					revision = "1"
				}
				if scenario == "header_project" {
					project = identity.NewID()
				}
				if scenario == "count" {
					count = 0
					want = "23514"
					constraints = []string{"creation_variant_set_count_check"}
				}
				_, err = tx.Exec(`INSERT INTO creation_variant_sets(workspace_id,confirmation_id,project_id,project_revision,request_id,parent_task_id,created_by,created_at,variant_count) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, f.wid, next.ConfirmationID, project, revision, parent.RequestID, parent.VideoTaskID, f.session.UserID, f.now(), count)
			case "mutate_set":
				want = "P0001"
				_, err = tx.Exec(`UPDATE creation_variant_sets SET variant_count=3 WHERE confirmation_id=$1`, intent.ConfirmationID)
			case "delete_member":
				want = "P0001"
				_, err = tx.Exec(`DELETE FROM creation_variant_members WHERE confirmation_id=$1`, intent.ConfirmationID)
			case "mutate_action":
				want = "P0001"
				_, err = tx.Exec(`UPDATE creation_variant_actions SET business_key='changed' WHERE confirmation_id=$1`, intent.ConfirmationID)
			default:
				if _, err := tx.Exec(`INSERT INTO creation_variant_sets(workspace_id,confirmation_id,project_id,project_revision,request_id,parent_task_id,created_by,created_at,variant_count) VALUES($1,$2,$3,0,$4,$5,$6,$7,1)`, f.wid, next.ConfirmationID, f.project, parent.RequestID, parent.VideoTaskID, f.session.UserID, f.now()); err != nil {
					t.Fatal(err)
				}
				wid, request, pid, key, task, cid := f.wid, parent.RequestID, parent.VideoTaskID, set.Tasks[0].VariantKey, set.Tasks[0].ID, next.ConfirmationID
				constraints = []string{"creation_variant_member_set_fk", "creation_variant_member_task_fk"}
				switch scenario {
				case "workspace":
					wid = identity.NewID()
				case "request":
					request = identity.NewID()
				case "parent":
					pid = identity.NewID()
				case "key":
					key = "wrong-key"
					constraints = []string{"creation_variant_member_task_fk"}
				case "task":
					task = parent.VideoTaskID
					constraints = []string{"creation_variant_member_task_fk"}
				case "confirmation":
					cid = identity.NewID()
					constraints = []string{"creation_variant_member_set_fk"}
				}
				_, err = tx.Exec(`INSERT INTO creation_variant_members(workspace_id,confirmation_id,request_id,parent_task_id,variant_key,video_task_id) VALUES($1,$2,$3,$4,$5,$6)`, wid, cid, request, pid, key, task)
			}
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) || pgerr.Code != want {
				t.Fatalf("%s: expected %s, got %v", scenario, want, err)
			}
			if len(constraints) > 0 {
				matched := false
				for _, name := range constraints {
					if pgerr.ConstraintName == name {
						matched = true
					}
				}
				if !matched {
					t.Fatalf("%s: wrong rejecting constraint %s (want %v)", scenario, pgerr.ConstraintName, constraints)
				}
			}
			if _, err := tx.Exec(`ROLLBACK TO SAVEPOINT bad_variant`); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(`RELEASE SAVEPOINT bad_variant`); err != nil {
				t.Fatal(err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, variantSnapshot(t, f.db)) {
		t.Fatal("rejected SQL probe changed confirmed identities")
	}
}

func TestVariantConfirmationRequiresLiveAuthorizationAndCurrentProject(t *testing.T) {
	for _, scenario := range []string{"restricted", "revoked", "stale"} {
		t.Run(scenario, func(t *testing.T) {
			f, _, intent := variantFixture(t)
			ctx := context.Background()
			want := identity.ErrConflict
			switch scenario {
			case "restricted":
				want = identity.ErrWorkspaceRestricted
				if _, err := f.db.Exec(`UPDATE workspaces SET restricted_at=$1,restriction_reason='synthetic batch restriction',restricted_by=(SELECT id FROM admin_users ORDER BY id LIMIT 1) WHERE id=$2`, f.now(), f.wid); err != nil {
					t.Fatal(err)
				}
			case "revoked":
				want = identity.ErrUnauthenticated
				if _, err := f.db.Exec(`DELETE FROM merchant_sessions WHERE user_id=$1`, f.session.UserID); err != nil {
					t.Fatal(err)
				}
			case "stale":
				if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
					return creationstore.Projects(tx, f.creation).AdoptProject(ctx, f.wid, f.project, func(int64) (bool, error) { return true, nil })
				}); err != nil {
					t.Fatal(err)
				}
			}
			before := variantSnapshot(t, f.db)
			_, err := f.service.ConfirmVariantTasks(ctx, f.session, f.wid, creation.VariantTaskInput{ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, Key: "policy-set", VariantKeys: []string{"v1", "v2"}})
			if !errors.Is(err, want) {
				t.Fatal("policy gate failed", err)
			}
			if !reflect.DeepEqual(before, variantSnapshot(t, f.db)) {
				t.Fatal("rejected materialization changed identities")
			}
		})
	}
}
