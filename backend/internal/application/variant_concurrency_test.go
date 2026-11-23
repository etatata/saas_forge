package application

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
)

// The blocker proves a real lock wait rather than relying on goroutine timing.
func pauseVariantInsert(t *testing.T, f admissionFixture, table, condition string) (func(), func(context.Context, int)) {
	t.Helper()
	blocker, err := f.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	const key = 772244
	var pid int
	if err := blocker.QueryRow(`SELECT pg_backend_pid() FROM pg_advisory_xact_lock($1)`, key).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	query := fmt.Sprintf(`CREATE FUNCTION pause_variant_insert() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF %s THEN PERFORM pg_advisory_xact_lock(%d); END IF; RETURN NEW; END $$;CREATE TRIGGER pause_variant_insert BEFORE INSERT ON %s FOR EACH ROW EXECUTE FUNCTION pause_variant_insert()`, condition, key, table)
	if _, err := f.db.Exec(query); err != nil {
		t.Fatal(err)
	}
	release := func() { _ = blocker.Rollback() }
	t.Cleanup(func() { release(); _, _ = f.db.Exec(`DROP TRIGGER IF EXISTS pause_variant_insert ON ` + table) })
	wait := func(ctx context.Context, count int) {
		t.Helper()
		for {
			var waiting int
			if err := f.db.QueryRowContext(ctx, `WITH RECURSIVE waiting AS (SELECT pid FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)) UNION SELECT a.pid FROM pg_stat_activity a JOIN waiting w ON w.pid=ANY(pg_blocking_pids(a.pid))) SELECT count(*) FROM waiting`, pid).Scan(&waiting); err != nil {
				t.Fatal(err)
			}
			if waiting >= count {
				return
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	return release, wait
}

func TestVariantActionCollisionAcrossProjectsReturnsConflict(t *testing.T) {
	f, _, first := variantFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var project string
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		project, _, err = f.creation.CreateProject(ctx, creationstore.New(tx, creationstore.References{}), f.wid, f.session.UserID, "另一批量项目", "other-batch-project")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	draft := f.save(t, "other-batch-draft", "另一请求的私有输入", "0")
	other, err := f.service.SubmitInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: project, DraftID: draft.ID, Revision: draft.Revision, Key: "other-batch", Batch: true})
	if err != nil {
		t.Fatal(err)
	}
	var second creation.StageIntent
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		second, err = f.creation.PrepareConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, creation.IntentInput{ProjectRef: project, VideoTaskID: other.VideoTaskID, Stage: "variants"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	release, wait := pauseVariantInsert(t, f, "creation_variant_actions", fmt.Sprintf(`NEW.confirmation_id='%s'::uuid`, first.ConfirmationID))
	result := make(chan error, 1)
	go func() {
		_, err := f.service.ConfirmVariantTasks(ctx, f.session, f.wid, creation.VariantTaskInput{ProjectRef: f.project, ConfirmationID: first.ConfirmationID, Key: "same-action", VariantKeys: []string{"v1"}})
		result <- err
	}()
	wait(ctx, 1)
	otherResult := make(chan error, 1)
	go func() {
		_, err := f.service.ConfirmVariantTasks(ctx, f.session, f.wid, creation.VariantTaskInput{ProjectRef: project, ConfirmationID: second.ConfirmationID, Key: "same-action", VariantKeys: []string{"v2"}})
		otherResult <- err
	}()
	wait(ctx, 2)
	release()
	if err := <-result; err != nil {
		t.Fatal("first action failed", err)
	}
	if err := <-otherResult; !errors.Is(err, identity.ErrConflict) {
		t.Fatal("waiting action drift must conflict", err)
	}
	var firstChildren, sets, actions int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM creation_video_tasks WHERE parent_task_id=$1),(SELECT count(*) FROM creation_variant_sets),(SELECT count(*) FROM creation_variant_actions)`, other.VideoTaskID).Scan(&firstChildren, &sets, &actions); err != nil {
		t.Fatal(err)
	}
	if firstChildren != 0 || sets != 1 || actions != 1 {
		t.Fatalf("losing action partially committed: %d/%d/%d", firstChildren, sets, actions)
	}
}

func TestVariantConfirmationByTwoMembersKeepsOneChildSet(t *testing.T) {
	f, _, intent := variantFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	uid := identity.NewID()
	if _, err := f.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) SELECT $1,'batch-member@example.test',password_hash,$2 FROM merchant_users WHERE id=$3`, uid, f.now(), f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'member')`, f.wid, uid); err != nil {
		t.Fatal(err)
	}
	member, _, err := f.auth.Login(ctx, identity.Merchant, "batch-member@example.test", "input-admission-fixture-only", "", "batch-member")
	if err != nil {
		t.Fatal(err)
	}
	release, wait := pauseVariantInsert(t, f, "creation_variant_sets", `true`)
	type result struct {
		set creation.VariantTaskSet
		err error
	}
	results := make(chan result, 2)
	confirm := func(session identity.Session, key string) {
		set, err := f.service.ConfirmVariantTasks(ctx, session, f.wid, creation.VariantTaskInput{ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, Key: key, VariantKeys: []string{"v1", "v2"}})
		results <- result{set, err}
	}
	go confirm(f.session, "owner-list")
	wait(ctx, 1)
	go confirm(member, "member-list")
	wait(ctx, 2)
	release()
	first, second := <-results, <-results
	if first.err != nil || second.err != nil || len(first.set.Tasks) != 2 || len(second.set.Tasks) != 2 || first.set.Tasks[0].ID != second.set.Tasks[0].ID {
		t.Fatal("members duplicated child tasks", first, second)
	}
	var children, sets, actions int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM creation_video_tasks WHERE kind='variant'),(SELECT count(*) FROM creation_variant_sets),(SELECT count(*) FROM creation_variant_actions)`).Scan(&children, &sets, &actions); err != nil {
		t.Fatal(err)
	}
	if children != 2 || sets != 1 || actions != 2 {
		t.Fatalf("duplicate set: %d/%d/%d", children, sets, actions)
	}
}
