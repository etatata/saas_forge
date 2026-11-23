package application

import (
	"context"
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSharedStoryboardSourceAndConfirmedHistoryRollbackTogether(t *testing.T) {
	f, _, license := frozenRequestLicenseFixture(t)
	ctx := context.Background()
	oldFile := license.SubjectID
	file, nextFile := identity.NewID(), identity.NewID()
	if _, err := f.db.Exec(`INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES($1,$2,$3,'second synthetic metadata image',clock_timestamp());`, file, f.wid, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO file_versions(id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at) SELECT $1,workspace_id,$2,state,sha256,byte_size,media,policy_version,created_at FROM file_versions WHERE id=$3`, nextFile, file, oldFile); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: nextFile, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic:storyboard-atomic-source"}); err != nil {
		t.Fatal(err)
	}
	refs := f.service.admissionReferences
	refs.DocumentDependencies = StoryboardDependencies(f.service.assets, f.creation)
	creative := creationstore.NewService(f.transactions, f.now, refs)
	content := storyboardContent()
	content.Shots[0].KeyframeVersionID = &oldFile
	doc, err := creative.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: content})
	if err != nil {
		t.Fatal(err)
	}
	check, err := f.service.assets.RunProjectLicenseCheck(ctx, f.session, f.wid, f.project, "0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.assets.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, f.project, check.ID, "0"); err != nil {
		t.Fatal(err)
	}
	if _, err = creative.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0"}); err != nil {
		t.Fatal(err)
	}
	snapshot := func() map[string]string {
		out := map[string]string{}
		for _, table := range []string{"creation_storyboard_documents", "creation_storyboard_versions", "project_license_requirements", "identity_audit"} {
			var raw string
			if e := f.db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY to_jsonb(x)::text),'[]')::text FROM ` + table + ` x`).Scan(&raw); e != nil {
				t.Fatal(e)
			}
			out[table] = raw
		}
		return out
	}
	before := snapshot()
	query := `CREATE FUNCTION reject_history_after_source() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.revision=2 THEN IF NOT EXISTS(SELECT 1 FROM project_license_requirements WHERE source='storyboard' AND subject_id='` + nextFile + `'::uuid) OR EXISTS(SELECT 1 FROM project_license_requirements WHERE source='storyboard' AND subject_id='` + oldFile + `'::uuid) THEN RAISE EXCEPTION 'SOURCE_REPLACEMENT_NOT_REACHED'; END IF; RAISE EXCEPTION 'SYNTHETIC_HISTORY_AFTER_SOURCE_REPLACEMENT'; END IF; RETURN NEW; END $$; CREATE TRIGGER reject_history_after_source BEFORE INSERT ON creation_storyboard_versions FOR EACH ROW EXECUTE FUNCTION reject_history_after_source()`
	if _, err = f.db.Exec(query); err != nil {
		t.Fatal(err)
	}
	content.Shots[0].KeyframeVersionID = &nextFile
	write := creation.DocumentWrite{ExpectedRevision: "1", ExpectedProjectRevision: "0", Content: content}
	if _, err = creative.SaveDocument(ctx, f.session, f.wid, f.project, write); err == nil || !strings.Contains(err.Error(), "SYNTHETIC_HISTORY_AFTER_SOURCE_REPLACEMENT") {
		t.Fatal("history fault did not follow source replacement", err)
	}
	if after := snapshot(); !reflect.DeepEqual(before, after) {
		t.Fatal("failed revision partially changed sources, head, history or audit")
	}
	if _, err = f.db.Exec(`DROP TRIGGER reject_history_after_source ON creation_storyboard_versions`); err != nil {
		t.Fatal(err)
	}
	if _, err = creative.SaveDocument(ctx, f.session, f.wid, f.project, write); err != nil {
		t.Fatal(err)
	}
	old, err := creative.GetDocumentVersion(ctx, f.session, f.wid, f.project, "1")
	if err != nil || !old.Confirmed || old.Content.Shots[0].KeyframeVersionID == nil || *old.Content.Shots[0].KeyframeVersionID != oldFile {
		t.Fatal("confirmed historical input changed", old, err)
	}
	current, err := f.service.assets.GetProjectLicenses(ctx, f.session, f.wid, f.project)
	if err != nil || len(current.Requirements) != 1 || current.Requirements[0].SubjectID != nextFile {
		t.Fatal(current, err)
	}
}
