package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
)

func variantSnapshot(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, table := range []string{"creation_video_tasks", "creation_task_events", "creation_variant_sets", "creation_variant_members", "creation_variant_actions"} {
		var raw json.RawMessage
		if err := db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text),'[]') FROM ` + table + ` t`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		out[table] = string(raw)
	}
	return out
}

type omitVariantAction struct{ *creationstore.Store }

func (omitVariantAction) InsertVariantAction(context.Context, string, string, string, string) error {
	return nil
}

func TestVariantSetCommitRequiresActionAndExactMembers(t *testing.T) {
	for _, scenario := range []string{"missing_action", "excess_member"} {
		t.Run(scenario, func(t *testing.T) {
			f, _, intent := variantFixture(t)
			ctx := context.Background()
			in := creation.VariantTaskInput{ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, Key: "set-action", VariantKeys: []string{"first", "second"}}
			if scenario == "missing_action" {
				before := variantSnapshot(t, f.db)
				err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
					_, err := f.creation.ConfirmVariantTasksTx(ctx, omitVariantAction{creationstore.New(tx, creationstore.References{})}, f.session, f.wid, in)
					return err
				})
				if err == nil {
					t.Fatal("committed a confirmed list without its first action receipt")
				}
				if !reflect.DeepEqual(before, variantSnapshot(t, f.db)) {
					t.Fatal("missing receipt did not roll back identities")
				}
				return
			}
			set, err := f.service.ConfirmVariantTasks(ctx, f.session, f.wid, in)
			if err != nil {
				t.Fatal(err)
			}
			before := variantSnapshot(t, f.db)
			err = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
				store := creationstore.New(tx, creationstore.References{})
				task := creation.VariantTask{ID: identity.NewID(), VariantKey: "extra", CreatedAt: set.CreatedAt}
				if err := store.InsertVariantTask(ctx, set, task); err != nil {
					return err
				}
				_, err := tx.ExecContext(ctx, `INSERT INTO creation_variant_members(workspace_id,confirmation_id,request_id,parent_task_id,variant_key,video_task_id) VALUES($1,$2,$3,$4,$5,$6)`, f.wid, set.ConfirmationID, set.RequestID, set.ParentTaskID, task.VariantKey, task.ID)
				return err
			})
			if err == nil {
				t.Fatal("appended an extra task to an immutable confirmed list")
			}
			if !reflect.DeepEqual(before, variantSnapshot(t, f.db)) {
				t.Fatal("late member failure did not roll back identities")
			}
		})
	}
}

func TestVariantMaterializationRollsBackEveryWrite(t *testing.T) {
	f, _, intent := variantFixture(t)
	ctx := context.Background()
	in := creation.VariantTaskInput{ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, Key: "rollback-set", VariantKeys: []string{"first", "second"}}
	for _, point := range []struct{ table, condition string }{
		{"creation_video_tasks", `NEW.kind='variant' AND NEW.variant_key='second'`},
		{"creation_task_events", `NEW.kind='admitted' AND EXISTS(SELECT 1 FROM creation_video_tasks WHERE id=NEW.video_task_id AND variant_key='second')`},
		{"creation_variant_sets", `true`},
		{"creation_variant_members", `NEW.variant_key='second'`},
		{"creation_task_events", `NEW.kind='variants_confirmed'`},
		{"creation_variant_actions", `true`},
	} {
		t.Run(point.table+point.condition, func(t *testing.T) {
			before := variantSnapshot(t, f.db)
			query := fmt.Sprintf(`CREATE OR REPLACE FUNCTION variant_write_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF %s THEN RAISE EXCEPTION 'SYNTHETIC_VARIANT_WRITE_FAILURE'; END IF; RETURN NEW; END $$; CREATE TRIGGER variant_write_failure BEFORE INSERT ON %s FOR EACH ROW EXECUTE FUNCTION variant_write_failure()`, point.condition, point.table)
			if _, err := f.db.Exec(query); err != nil {
				t.Fatal(err)
			}
			_, err := f.service.ConfirmVariantTasks(ctx, f.session, f.wid, in)
			if _, dropErr := f.db.Exec(`DROP TRIGGER variant_write_failure ON ` + point.table); dropErr != nil {
				t.Fatal(dropErr)
			}
			if err == nil {
				t.Fatal("write failure was ignored")
			}
			if !reflect.DeepEqual(before, variantSnapshot(t, f.db)) {
				t.Fatal("failed list confirmation partially committed")
			}
		})
	}
	if _, err := f.service.ConfirmVariantTasks(ctx, f.session, f.wid, in); err != nil {
		t.Fatal("retry failed after rolled-back materialization", err)
	}
}
