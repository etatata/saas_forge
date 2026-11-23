package assets

import (
	"context"
	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/migrations"
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestStoryboardLicenseDependenciesReplaceOnlyTheirOwnSource(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	now := licenseNow(f)
	oldFile := profileReadyImage(t, f, f.wid, "old-storyboard", 10).VersionID
	nextFile := profileReadyImage(t, f, f.wid, "next-storyboard", 20).VersionID
	manualFile := profileReadyImage(t, f, f.wid, "manual-project", 30).VersionID
	licenses := map[string]License{}
	for _, id := range []string{oldFile, nextFile, manualFile} {
		l, err := f.s.CreateLicense(ctx, f.session, f.wid, licenseFor("file", id, now.Add(-time.Hour), now.Add(time.Hour)))
		if err != nil {
			t.Fatal(err)
		}
		licenses[id] = l
	}
	project, err := f.s.CreateProfileProject(ctx, f.session, f.wid, "许可来源项目", "storyboard-sources")
	if err != nil {
		t.Fatal(err)
	}
	register := func(refs []StoryboardReference) error {
		return f.s.with(ctx, f.session, f.wid, func(store Store) error {
			return f.s.RegisterStoryboardDependencies(ctx, store, f.session, f.wid, project.ID, "CN", refs, false)
		})
	}
	if err = register([]StoryboardReference{{Kind: "file", ID: oldFile}}); err != nil {
		t.Fatal(err)
	}
	requirement := func(id string) LicenseRequirement {
		return LicenseRequirement{SubjectType: "file", SubjectID: id, Purpose: "marketing", Region: "CN"}
	}
	if _, err = f.s.AddProjectLicenseRequirement(ctx, f.session, f.wid, project.ID, requirement(manualFile)); err != nil {
		t.Fatal(err)
	}
	if err = register([]StoryboardReference{{Kind: "file", ID: nextFile}}); err != nil {
		t.Fatal(err)
	}
	status, err := f.s.GetProjectLicenses(ctx, f.session, f.wid, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Requirements) != 2 {
		t.Fatalf("replaced storyboard kept an old requirement or deleted a manual requirement: %+v", status.Requirements)
	}
	for _, r := range status.Requirements {
		if r.SubjectID == oldFile {
			t.Fatal("removed storyboard file remains required")
		}
	}
	if err = f.s.RevokeLicense(ctx, f.session, f.wid, licenses[oldFile].ID); err != nil {
		t.Fatal(err)
	}
	check, err := f.s.RunProjectLicenseCheck(ctx, f.session, f.wid, project.ID, "0")
	if err != nil || !check.Passed {
		t.Fatal("removed dependency still blocks the current storyboard", check, err)
	}
	// A manual and automatic requirement for one subject must coexist.
	if _, err = f.s.AddProjectLicenseRequirement(ctx, f.session, f.wid, project.ID, requirement(nextFile)); err != nil {
		t.Fatal(err)
	}
	overlap, err := f.s.GetProjectLicenses(ctx, f.session, f.wid, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range overlap.Requirements {
		if r.SubjectID == nextFile && !reflect.DeepEqual(r.Sources, []string{"manual", "storyboard"}) {
			t.Fatal("overlapping sources collapsed", r)
		}
	}
	spoof := requirement(nextFile)
	spoof.Sources = []string{"storyboard"}
	if _, err = f.s.AddProjectLicenseRequirement(ctx, f.session, f.wid, project.ID, spoof); !errors.Is(err, identity.ErrInvalid) {
		t.Fatal("caller selected an authoritative source", err)
	}
	status, err = f.s.RemoveProjectLicenseRequirement(ctx, f.session, f.wid, project.ID, requirement(nextFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Requirements) != 2 {
		t.Fatal("manual removal deleted the current storyboard's requirement", status)
	}
	if _, err = f.s.RemoveProjectLicenseRequirement(ctx, f.session, f.wid, project.ID, requirement(nextFile)); !errors.Is(err, identity.ErrNotFound) {
		t.Fatal("automatic requirement was manually removable", err)
	}
	if err = register(nil); err != nil {
		t.Fatal(err)
	}
	status, err = f.s.GetProjectLicenses(ctx, f.session, f.wid, project.ID)
	if err != nil || len(status.Requirements) != 1 || status.Requirements[0].SubjectID != manualFile {
		t.Fatal("empty storyboard did not clear only its own source", status, err)
	}
}

func TestLicenseSourceMigrationPreservesLegacyRowsForManualReview(t *testing.T) {
	previous := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() >= "0064_" {
			continue
		}
		b, e := fs.ReadFile(migrations.Files, entry.Name())
		if e != nil {
			t.Fatal(e)
		}
		previous[entry.Name()] = &fstest.MapFile{Data: b}
	}
	f := fixture(t, previous)
	ctx := context.Background()
	now := licenseNow(f)
	image := profileReadyImage(t, f, f.wid, "legacy-source", 10).VersionID
	if _, err = f.s.CreateLicense(ctx, f.session, f.wid, licenseFor("file", image, now.Add(-time.Hour), now.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	project, err := f.s.CreateProfileProject(ctx, f.session, f.wid, "历史来源项目", "legacy-sources")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`INSERT INTO project_license_requirements(workspace_id,project_id,subject_type,subject_id,purpose,region,created_by,created_at) VALUES($1,$2,'file',$3,'marketing','CN',$4,$5)`, f.wid, project.ID, image, f.session.UserID, now); err != nil {
		t.Fatal(err)
	}
	legacy, err := f.s.GetProjectLicenses(ctx, f.session, f.wid, project.ID)
	if err != nil || len(legacy.Requirements) != 1 || !reflect.DeepEqual(legacy.Requirements[0].Sources, []string{"legacy"}) {
		t.Fatal("pre-source history must remain readable as legacy", legacy, err)
	}
	var before, after string
	if err = f.db.QueryRow(`SELECT to_jsonb(r)::text FROM project_license_requirements r`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err = database.Migrate(ctx, f.db, migrations.Files); err != nil {
		t.Fatal(err)
	}
	if err = f.db.QueryRow(`SELECT (to_jsonb(r)-'source')::text FROM project_license_requirements r`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatal("migration rewrote an existing requirement", before, after)
	}
	status, err := f.s.GetProjectLicenses(ctx, f.session, f.wid, project.ID)
	if err != nil || len(status.Requirements) != 1 || !reflect.DeepEqual(status.Requirements[0].Sources, []string{"legacy"}) {
		t.Fatal("legacy source inferred or lost", status, err)
	}
	requirement := LicenseRequirement{SubjectType: "file", SubjectID: image, Purpose: "marketing", Region: "CN"}
	if _, err = f.s.AddProjectLicenseRequirement(ctx, f.session, f.wid, project.ID, requirement); err != nil {
		t.Fatal(err)
	}
	if err = f.s.with(ctx, f.session, f.wid, func(store Store) error {
		return f.s.RegisterStoryboardDependencies(ctx, store, f.session, f.wid, project.ID, "CN", []StoryboardReference{{Kind: "file", ID: image}}, false)
	}); err != nil {
		t.Fatal(err)
	}
	status, err = f.s.GetProjectLicenses(ctx, f.session, f.wid, project.ID)
	if err != nil || len(status.Requirements) != 1 || !reflect.DeepEqual(status.Requirements[0].Sources, []string{"legacy", "manual", "storyboard"}) {
		t.Fatal("sources did not coexist", status, err)
	}
	status, err = f.s.RemoveProjectLicenseRequirement(ctx, f.session, f.wid, project.ID, requirement)
	if err != nil || len(status.Requirements) != 1 || !reflect.DeepEqual(status.Requirements[0].Sources, []string{"storyboard"}) {
		t.Fatal("review removal deleted automatic source", status, err)
	}
}

func TestStoryboardSourceReplacementRollsBackDeletionBeforeInsertFailure(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	now := licenseNow(f)
	oldFile := profileReadyImage(t, f, f.wid, "replace-old", 10).VersionID
	nextFile := profileReadyImage(t, f, f.wid, "replace-next", 20).VersionID
	for _, id := range []string{oldFile, nextFile} {
		if _, err := f.s.CreateLicense(ctx, f.session, f.wid, licenseFor("file", id, now.Add(-time.Hour), now.Add(time.Hour))); err != nil {
			t.Fatal(err)
		}
	}
	project, err := f.s.CreateProfileProject(ctx, f.session, f.wid, "来源回滚项目", "source-rollback")
	if err != nil {
		t.Fatal(err)
	}
	register := func(id string) error {
		return f.s.with(ctx, f.session, f.wid, func(store Store) error {
			return f.s.RegisterStoryboardDependencies(ctx, store, f.session, f.wid, project.ID, "CN", []StoryboardReference{{Kind: "file", ID: id}}, false)
		})
	}
	if err = register(oldFile); err != nil {
		t.Fatal(err)
	}
	before, err := f.s.GetProjectLicenses(ctx, f.session, f.wid, project.ID)
	if err != nil {
		t.Fatal(err)
	}
	query := `CREATE FUNCTION reject_storyboard_source() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.source='storyboard' AND NEW.subject_id='` + nextFile + `'::uuid THEN IF EXISTS(SELECT 1 FROM project_license_requirements WHERE source='storyboard' AND subject_id='` + oldFile + `'::uuid) THEN RAISE EXCEPTION 'SOURCE_DELETE_NOT_REACHED'; END IF; RAISE EXCEPTION 'SYNTHETIC_SOURCE_INSERT_AFTER_DELETE'; END IF; RETURN NEW; END $$; CREATE TRIGGER reject_storyboard_source BEFORE INSERT ON project_license_requirements FOR EACH ROW EXECUTE FUNCTION reject_storyboard_source()`
	if _, err = f.db.Exec(query); err != nil {
		t.Fatal(err)
	}
	if err = register(nextFile); err == nil || !strings.Contains(err.Error(), "SYNTHETIC_SOURCE_INSERT_AFTER_DELETE") {
		t.Fatal("fault did not follow automatic source deletion", err)
	}
	after, err := f.s.GetProjectLicenses(ctx, f.session, f.wid, project.ID)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("replacement failure left a partial source set", before, after, err)
	}
}
