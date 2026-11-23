package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workspace"
	"github.com/jackc/pgx/v5/pgconn"
)

// Include the private draft and execution facts: a rejected or rolled-back
// admission must neither consume the input nor leave a task/dispatch behind.
func admissionSnapshot(t *testing.T, f admissionFixture) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, table := range []string{
		"creative_drafts", "creative_draft_bodies", "creation_requests", "creation_request_bodies",
		"creation_video_tasks", "creation_task_events", "creation_confirmations",
		"workflow_runs", "workflow_jobs", "workflow_outbox",
	} {
		var raw json.RawMessage
		if err := f.db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)::text),'[]'::jsonb) FROM ` + table + ` t`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		out[table] = string(raw)
	}
	return out
}

func TestAdmissionWriteFailuresRollBackInputTaskAndEvents(t *testing.T) {
	f := admissionFixtureFor(t)
	draft := f.save(t, "atomic-admission", "可恢复的合成输入", "0")
	in := creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "atomic-send"}
	for _, table := range []string{"creation_requests", "creation_request_bodies", "creation_video_tasks", "creation_task_events"} {
		t.Run(table, func(t *testing.T) {
			before := admissionSnapshot(t, f)
			query := fmt.Sprintf(`CREATE FUNCTION fail_admission_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'SYNTHETIC_ADMISSION_WRITE_FAILURE'; END $$; CREATE TRIGGER fail_admission_write BEFORE INSERT ON %s FOR EACH ROW EXECUTE FUNCTION fail_admission_write()`, table)
			if _, err := f.db.Exec(query); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if _, err := f.db.Exec(`DROP FUNCTION fail_admission_write() CASCADE`); err != nil {
					t.Error(err)
				}
			})
			out, err := f.service.SubmitInput(context.Background(), f.session, f.wid, in)
			var pgerr *pgconn.PgError
			if !errors.As(err, &pgerr) || pgerr.Code != "P0001" || pgerr.Message != "SYNTHETIC_ADMISSION_WRITE_FAILURE" {
				t.Fatalf("did not reach admission write failure: %v", err)
			}
			if out != (creation.Admission{}) || !reflect.DeepEqual(before, admissionSnapshot(t, f)) {
				t.Fatal("failed admission returned an identity, consumed input, or partially committed")
			}
		})
	}
	admitted, err := f.service.SubmitInput(context.Background(), f.session, f.wid, in)
	if err != nil || admitted.RequestID == "" || admitted.VideoTaskID == "" {
		t.Fatalf("original action could not recover after rolled-back writes: %+v %v", admitted, err)
	}
	replay, err := f.service.SubmitInput(context.Background(), f.session, f.wid, in)
	if err != nil || replay.RequestID != admitted.RequestID || replay.VideoTaskID != admitted.VideoTaskID {
		t.Fatalf("recovered action duplicated identity: %+v %v", replay, err)
	}
}

func TestAdmissionDenialsPreserveInputWithoutTaskOrDispatch(t *testing.T) {
	for _, scenario := range []string{"invalid_action", "restricted_workspace", "disabled_skill"} {
		t.Run(scenario, func(t *testing.T) {
			f := admissionFixtureFor(t)
			draft := f.save(t, "denied-admission", "被拒后保留的合成输入", "0")
			in := creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "denied-send"}
			var want error
			switch scenario {
			case "invalid_action":
				in.Key = " invalid "
				want = identity.ErrInvalid
			case "restricted_workspace":
				if _, err := f.db.Exec(`UPDATE workspaces SET restricted_at=$1,restriction_reason='synthetic admission restriction',restricted_by=(SELECT id FROM admin_users ORDER BY id LIMIT 1) WHERE id=$2`, f.now(), f.wid); err != nil {
					t.Fatal(err)
				}
				want = workspace.ErrWorkspaceRestricted
			case "disabled_skill":
				if _, err := f.db.Exec(`UPDATE platform_skills SET status='disabled' WHERE id=$1`, f.skillID); err != nil {
					t.Fatal(err)
				}
				want = identity.ErrInvalid
			}
			before := admissionSnapshot(t, f)
			out, err := f.service.SubmitInput(context.Background(), f.session, f.wid, in)
			if err == nil || (want != nil && !errors.Is(err, want)) {
				t.Fatalf("wrong admission denial: %v", err)
			}
			if out != (creation.Admission{}) || !reflect.DeepEqual(before, admissionSnapshot(t, f)) {
				t.Fatal("denied admission changed private input, task identity, or dispatch facts")
			}
		})
	}
}
