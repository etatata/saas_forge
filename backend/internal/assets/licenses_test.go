package assets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
)

func readyAudio(t *testing.T, f uploadFixture, key string) Upload {
	t.Helper()
	raw := append([]byte("RIFF"), bytes.Repeat([]byte{1}, 40)...)
	hash := sha256.Sum256(raw)
	ctx := context.Background()
	u, err := f.s.Create(ctx, f.session, f.wid, Input{Name: key + ".wav", ContentType: "audio/wav", ByteSize: int64(len(raw)), SHA256: hex.EncodeToString(hash[:]), RightsBasis: "self_owned"}, key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.Complete(ctx, f.session, f.wid, u.ID); err != nil {
		t.Fatal(err)
	}
	return u
}

func licenseNow(f uploadFixture) time.Time { return time.Unix(f.clock.Load(), 0).UTC() }

func licenseFor(subjectType, subjectID string, starts, expires time.Time) LicenseInput {
	return LicenseInput{SubjectType: subjectType, SubjectID: subjectID, RightsBasis: "self_owned", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: starts.Format(time.RFC3339), ExpiresAt: expires.Format(time.RFC3339), EvidenceRef: "合同-001"}
}

func licensedCharacter(t *testing.T, f uploadFixture, name string, voice bool) Character {
	t.Helper()
	ctx := context.Background()
	in := CharacterInput{Name: name, ImageFileVersionID: profileReadyImage(t, f, f.wid, name+"-image", 30).VersionID}
	if voice {
		v := readyAudio(t, f, name+"-voice").VersionID
		in.VoiceFileVersionID = &v
	}
	c, err := f.s.CreateCharacter(ctx, f.session, f.wid, in)
	if err != nil {
		t.Fatal(err)
	}
	now := licenseNow(f)
	subjects := []string{"character"}
	if voice {
		subjects = append(subjects, "voice")
	}
	for _, s := range subjects {
		if _, err := f.s.CreateLicense(ctx, f.session, f.wid, licenseFor(s, c.ID, now.Add(-time.Hour), now.Add(24*time.Hour))); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func evaluateAt(t *testing.T, f uploadFixture, subjectType, subjectID, region string, at time.Time) LicenseItem {
	t.Helper()
	var item LicenseItem
	err := f.s.with(context.Background(), f.session, f.wid, func(tx Store) error {
		var err error
		item, err = evaluateLicense(context.Background(), tx, f.wid, subjectType, subjectID, "marketing", region, at)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func gate(f uploadFixture, project string, at time.Time) error {
	return f.s.with(context.Background(), f.session, f.wid, func(tx Store) error {
		return f.s.RequireProjectLicenses(context.Background(), tx, f.wid, project, at)
	})
}

func TestLicenseRecordsRequireCompleteScopeAndAreAppendOnly(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	c := licensedCharacter(t, f, "店员小岚", false)
	now := licenseNow(f)
	valid := licenseFor("character", c.ID, now, now.Add(time.Hour))
	for _, mutate := range []func(*LicenseInput){
		func(in *LicenseInput) { in.Purpose = "generation" },
		func(in *LicenseInput) { in.RightsBasis = "" },
		func(in *LicenseInput) { in.RightsBasis = "licensed_external" },
		func(in *LicenseInput) { in.Scope = "global" },
		func(in *LicenseInput) { in.Region = "cn" },
		func(in *LicenseInput) { in.EvidenceRef = " " },
		func(in *LicenseInput) { in.ExpiresAt = in.StartsAt },
		func(in *LicenseInput) { in.SubjectType = "music" },
	} {
		in := valid
		mutate(&in)
		if _, err := f.s.CreateLicense(ctx, f.session, f.wid, in); !errors.Is(err, identity.ErrInvalid) {
			t.Fatalf("invalid license %+v accepted: %v", in, err)
		}
	}
	if _, err := f.s.CreateLicense(ctx, f.session, f.wid, licenseFor("character", identity.NewID(), now, now.Add(time.Hour))); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("license for a missing subject: %v", err)
	}
	if _, err := f.s.CreateLicense(ctx, f.session, f.wid, licenseFor("voice", c.ID, now, now.Add(time.Hour))); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("voice license for a character without voice: %v", err)
	}
	f.clock.Add(1)
	first, err := f.s.CreateLicense(ctx, f.session, f.wid, valid, "license-key")
	if err != nil || first.State != "valid" || first.RightsBasis == nil || *first.Scope != "workspace" {
		t.Fatalf("license=%+v err=%v", first, err)
	}
	replay, err := f.s.CreateLicense(ctx, f.session, f.wid, valid, "license-key")
	if err != nil || replay.ID != first.ID {
		t.Fatalf("replay=%+v err=%v", replay, err)
	}
	changed := valid
	changed.Region = "HK"
	if _, err := f.s.CreateLicense(ctx, f.session, f.wid, changed, "license-key"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("changed payload under the same key: %v", err)
	}
	if _, err := f.db.Exec(`UPDATE asset_licenses SET region='US' WHERE id=$1`, first.ID); err == nil {
		t.Fatal("license scope was rewritten")
	}
	if _, err := f.db.Exec(`DELETE FROM asset_licenses WHERE id=$1`, first.ID); err == nil {
		t.Fatal("license was deleted")
	}
	if err := f.s.RevokeLicense(ctx, f.session, f.wid, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.RevokeLicense(ctx, f.session, f.wid, first.ID); err != nil {
		t.Fatalf("repeated revocation: %v", err)
	}
	if _, err := f.db.Exec(`UPDATE asset_licenses SET status='active',revoked_at=NULL WHERE id=$1`, first.ID); err == nil {
		t.Fatal("revoked license was reactivated")
	}
	list, err := f.s.ListLicenses(ctx, f.session, f.wid, "character", c.ID)
	if err != nil || len(list) != 2 || list[0].ID != first.ID || list[0].State != "revoked" || list[0].RevokedAt == nil {
		t.Fatalf("licenses=%+v err=%v", list, err)
	}
	if err := f.s.CheckLicense(ctx, f.session, f.wid, first.ID, "marketing", "CN", now); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("revoked license passed a direct check: %v", err)
	}
}

func TestLicenseEvaluationRejectsExpiredRevokedOutOfScopeNotStartedAndIncomplete(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	now := licenseNow(f)
	c := licensedCharacter(t, f, "咖啡师阿哲", true)
	for _, subject := range []string{"character", "voice"} {
		if got := evaluateAt(t, f, subject, c.ID, "CN", now); got.Result != "valid" || got.LicenseID == nil {
			t.Fatalf("%s: %+v", subject, got)
		}
	}
	if got := evaluateAt(t, f, "character", c.ID, "CN", now.Add(25*time.Hour)); got.Result != "expired" {
		t.Fatalf("expired: %+v", got)
	}
	if got := evaluateAt(t, f, "character", c.ID, "US", now); got.Result != "out_of_scope" {
		t.Fatalf("out of scope: %+v", got)
	}
	file := profileReadyImage(t, f, f.wid, "future", 60).VersionID
	if got := evaluateAt(t, f, "file", file, "CN", now); got.Result != "missing" {
		t.Fatalf("unlicensed file: %+v", got)
	}
	if _, err := f.s.CreateLicense(ctx, f.session, f.wid, licenseFor("file", file, now.Add(time.Hour), now.Add(2*time.Hour))); err != nil {
		t.Fatal(err)
	}
	if got := evaluateAt(t, f, "file", file, "CN", now); got.Result != "not_started" {
		t.Fatalf("not started: %+v", got)
	}
	legacy := profileReadyImage(t, f, f.wid, "legacy", 90).VersionID
	if _, err := f.db.Exec(`INSERT INTO asset_licenses(id,workspace_id,subject_type,subject_id,purpose,region,starts_at,expires_at,evidence_ref) VALUES($1,$2,'file',$3,'marketing','CN',$4,$5,'旧记录')`, identity.NewID(), f.wid, legacy, now.Add(-time.Hour), now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := evaluateAt(t, f, "file", legacy, "CN", now); got.Result != "incomplete" {
		t.Fatalf("license without rights basis or scope: %+v", got)
	}
	licenses, err := f.s.ListLicenses(ctx, f.session, f.wid, "voice", c.ID)
	if err != nil || len(licenses) != 1 {
		t.Fatalf("voice licenses=%+v err=%v", licenses, err)
	}
	if err := f.s.RevokeLicense(ctx, f.session, f.wid, licenses[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := evaluateAt(t, f, "voice", c.ID, "CN", now); got.Result != "revoked" || got.LicenseID == nil || *got.LicenseID != licenses[0].ID {
		t.Fatalf("revoked voice: %+v", got)
	}
	if got := evaluateAt(t, f, "character", c.ID, "CN", now); got.Result != "valid" {
		t.Fatalf("revoking the voice must not revoke the likeness: %+v", got)
	}
}

func TestDerivedFileInheritsEverySourceLicense(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	now := licenseNow(f)
	c := licensedCharacter(t, f, "店员小岚", false)
	source := profileReadyImage(t, f, f.wid, "source", 20).VersionID
	sourceLicense, err := f.s.CreateLicense(ctx, f.session, f.wid, licenseFor("file", source, now.Add(-time.Hour), now.Add(time.Hour)))
	if err != nil {
		t.Fatal(err)
	}
	derived := profileReadyImage(t, f, f.wid, "derived", 40).VersionID
	material := profileReadyImage(t, f, f.wid, "material", 50).VersionID
	record := func(child string, parent LicenseSubject) error {
		return f.s.with(ctx, f.session, f.wid, func(tx Store) error { return RecordLicenseDerivation(ctx, tx, f.wid, child, parent, now) })
	}
	for _, step := range []struct {
		child  string
		parent LicenseSubject
	}{{derived, LicenseSubject{SubjectType: "character", SubjectID: c.ID}}, {derived, LicenseSubject{SubjectType: "file", SubjectID: source}}, {material, LicenseSubject{SubjectType: "file", SubjectID: derived}}} {
		if err := record(step.child, step.parent); err != nil {
			t.Fatal(err)
		}
	}
	if err := record(source, LicenseSubject{SubjectType: "file", SubjectID: material}); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("derivation cycle: %v", err)
	}
	if err := record(source, LicenseSubject{SubjectType: "character", SubjectID: c.ID}); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("a separately licensed file became derived: %v", err)
	}
	if _, err := f.s.CreateLicense(ctx, f.session, f.wid, licenseFor("file", material, now, now.Add(time.Hour))); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("derived file took its own license: %v", err)
	}
	if got := evaluateAt(t, f, "file", material, "CN", now); got.Result != "valid" {
		t.Fatalf("inherited chain: %+v", got)
	}
	if err := f.s.RevokeLicense(ctx, f.session, f.wid, sourceLicense.ID); err != nil {
		t.Fatal(err)
	}
	got := evaluateAt(t, f, "file", material, "CN", now)
	if got.Result != "revoked" || !reflect.DeepEqual(got.Via, []LicenseSubject{{SubjectType: "file", SubjectID: derived}, {SubjectType: "file", SubjectID: source}}) {
		t.Fatalf("revoked source must block the converted material: %+v", got)
	}
	if got := evaluateAt(t, f, "file", material, "CN", now.Add(25*time.Hour)); got.Result != "expired" || got.Via[1].SubjectType != "character" {
		t.Fatalf("expired character must block the chain first: %+v", got)
	}
}

func TestProjectLicenseGateChecksAtSubmitAndRetry(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	now := licenseNow(f)
	c := licensedCharacter(t, f, "店员小岚", true)
	project, err := f.s.CreateProfileProject(ctx, f.session, f.wid, "春季活动", "spring")
	if err != nil {
		t.Fatal(err)
	}
	unlicensed := profileReadyImage(t, f, f.wid, "unlicensed", 70).VersionID
	var blocked *LicenseBlockedError
	if _, err := f.s.AddProjectLicenseRequirement(ctx, f.session, f.wid, project.ID, LicenseRequirement{SubjectType: "file", SubjectID: unlicensed, Purpose: "marketing", Region: "CN"}); !errors.As(err, &blocked) || blocked.Items[0].Result != "missing" {
		t.Fatalf("selecting an unlicensed file: %v", err)
	}
	if _, err := f.s.AddProjectLicenseRequirement(ctx, f.session, f.wid, project.ID, LicenseRequirement{SubjectType: "character", SubjectID: c.ID, Purpose: "marketing", Region: "US"}); !errors.As(err, &blocked) || blocked.Items[0].Result != "out_of_scope" {
		t.Fatalf("selecting outside the licensed region: %v", err)
	}
	status, err := f.s.AddProjectLicenseRequirement(ctx, f.session, f.wid, project.ID, LicenseRequirement{SubjectType: "character", SubjectID: c.ID, Purpose: "marketing", Region: "CN"})
	if err != nil || len(status.Requirements) != 2 || status.Requirements[1].SubjectType != "voice" || status.State != "none" {
		t.Fatalf("status=%+v err=%v", status, err)
	}
	if err := gate(f, project.ID, now); !errors.Is(err, ErrLicenseCheckRequired) {
		t.Fatalf("submission without a license check: %v", err)
	}
	if _, err := f.s.RunProjectLicenseCheck(ctx, f.session, f.wid, project.ID, "1"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("check against a stale project revision: %v", err)
	}
	check, err := f.s.RunProjectLicenseCheck(ctx, f.session, f.wid, project.ID, "0")
	if err != nil || !check.Passed || len(check.Items) != 2 || check.ProjectRevision != "0" {
		t.Fatalf("check=%+v err=%v", check, err)
	}
	if err := gate(f, project.ID, now); !errors.Is(err, ErrLicenseCheckRequired) {
		t.Fatalf("submission with an unconfirmed check: %v", err)
	}
	confirmed, err := f.s.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, project.ID, check.ID, "0")
	if err != nil || confirmed.ConfirmedAt == nil {
		t.Fatalf("confirmed=%+v err=%v", confirmed, err)
	}
	if again, err := f.s.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, project.ID, check.ID, "0"); err != nil || !again.ConfirmedAt.Equal(*confirmed.ConfirmedAt) {
		t.Fatalf("repeated confirmation: %+v %v", again, err)
	}
	if err := gate(f, project.ID, now); err != nil {
		t.Fatalf("submission with valid licenses: %v", err)
	}
	if err := gate(f, project.ID, now.Add(25*time.Hour)); !errors.As(err, &blocked) || blocked.Items[0].Result != "expired" {
		t.Fatalf("retry after expiry: %v", err)
	}
	voice, _ := f.s.ListLicenses(ctx, f.session, f.wid, "voice", c.ID)
	if err := f.s.RevokeLicense(ctx, f.session, f.wid, voice[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := gate(f, project.ID, now); !errors.As(err, &blocked) || blocked.Items[1].Result != "revoked" || blocked.Items[0].Result != "valid" {
		t.Fatalf("retry after revocation: %v", err)
	}
	recheck, err := f.s.RunProjectLicenseCheck(ctx, f.session, f.wid, project.ID, "0")
	if err != nil || recheck.Passed {
		t.Fatalf("recheck=%+v err=%v", recheck, err)
	}
	if _, err := f.s.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, project.ID, recheck.ID, "0"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("confirmed a blocked check: %v", err)
	}
	if status, err := f.s.GetProjectLicenses(ctx, f.session, f.wid, project.ID); err != nil || status.State != "blocked" {
		t.Fatalf("status=%+v err=%v", status, err)
	}
	if _, err := f.db.Exec(`UPDATE project_license_checks SET passed=true WHERE id=$1`, recheck.ID); err == nil {
		t.Fatal("license check result was rewritten")
	}
}

func TestProfileAdoptionAndDependencyChangesInvalidateLicenseCheck(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	now := licenseNow(f)
	c := licensedCharacter(t, f, "店员小岚", false)
	project, err := f.s.CreateProfileProject(ctx, f.session, f.wid, "春季活动", "spring")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.AddProjectLicenseRequirement(ctx, f.session, f.wid, project.ID, LicenseRequirement{SubjectType: "character", SubjectID: c.ID, Purpose: "marketing", Region: "CN"}); err != nil {
		t.Fatal(err)
	}
	check, err := f.s.RunProjectLicenseCheck(ctx, f.session, f.wid, project.ID, "0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, project.ID, check.ID, "0"); err != nil {
		t.Fatal(err)
	}
	p, err := f.s.CreateProfile(ctx, f.session, f.wid, "product", "咖啡")
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.s.SaveProfileVersion(ctx, f.session, f.wid, p.ID, ProfileVersionInput{ExpectedRevision: "0", Data: json.RawMessage(`{"name":"咖啡"}`), Files: []ProfileFile{}})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := f.s.PreviewProfileAdoption(ctx, f.session, f.wid, project.ID, p.ID, v.ID)
	if err != nil || !reflect.DeepEqual(preview.RequiredConfirmations, []string{"licenses"}) {
		t.Fatalf("preview=%+v err=%v", preview.RequiredConfirmations, err)
	}
	if _, err := f.s.AdoptProfileVersion(ctx, f.session, f.wid, ProfileAdoptionInput{ProjectRef: project.ID, ProfileID: p.ID, ProfileVersionID: v.ID, ExpectedProjectRevision: "0", ConfirmChanges: true}); err != nil {
		t.Fatal(err)
	}
	current, err := f.s.GetProfileProject(ctx, f.session, f.wid, project.ID)
	if err != nil || !reflect.DeepEqual(current.RequiredConfirmations, []string{"licenses"}) {
		t.Fatalf("project=%+v err=%v", current, err)
	}
	if _, err := f.s.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, project.ID, check.ID, "1"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("old license check reused after adoption: %v", err)
	}
	if err := gate(f, project.ID, now); !errors.Is(err, ErrLicenseCheckRequired) {
		t.Fatalf("submission on the old license check: %v", err)
	}
	fresh, err := f.s.RunProjectLicenseCheck(ctx, f.session, f.wid, project.ID, "1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, project.ID, fresh.ID, "1"); err != nil {
		t.Fatal(err)
	}
	if current, err = f.s.GetProfileProject(ctx, f.session, f.wid, project.ID); err != nil || len(current.RequiredConfirmations) != 0 {
		t.Fatalf("project=%+v err=%v", current, err)
	}
	if err := gate(f, project.ID, now); err != nil {
		t.Fatal(err)
	}
	other := licensedCharacter(t, f, "咖啡师阿哲", false)
	if _, err := f.s.AddProjectLicenseRequirement(ctx, f.session, f.wid, project.ID, LicenseRequirement{SubjectType: "character", SubjectID: other.ID, Purpose: "marketing", Region: "CN"}); err != nil {
		t.Fatal(err)
	}
	if current, err = f.s.GetProfileProject(ctx, f.session, f.wid, project.ID); err != nil || !reflect.DeepEqual(current.RequiredConfirmations, []string{"licenses"}) {
		t.Fatalf("new dependency must invalidate the check: %+v %v", current, err)
	}
	if err := gate(f, project.ID, now); !errors.Is(err, ErrLicenseCheckRequired) {
		t.Fatalf("submission with an unchecked dependency: %v", err)
	}
	if _, err := f.s.RemoveProjectLicenseRequirement(ctx, f.session, f.wid, project.ID, LicenseRequirement{SubjectType: "character", SubjectID: other.ID, Purpose: "marketing", Region: "CN"}); err != nil {
		t.Fatal(err)
	}
	if err := gate(f, project.ID, now); err != nil {
		t.Fatalf("restoring the checked dependency set: %v", err)
	}
}

func TestCharacterVersionsRequireReadyMediaAndExpectedRevision(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	image := profileReadyImage(t, f, f.wid, "portrait", 10).VersionID
	audio := readyAudio(t, f, "voice").VersionID
	if _, err := f.s.CreateCharacter(ctx, f.session, f.wid, CharacterInput{Name: "店员小岚", ImageFileVersionID: audio}); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("audio accepted as reference image: %v", err)
	}
	if _, err := f.s.CreateCharacter(ctx, f.session, f.wid, CharacterInput{Name: "店员小岚", ImageFileVersionID: image, VoiceFileVersionID: &image}); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("image accepted as voice: %v", err)
	}
	if _, err := f.s.CreateCharacter(ctx, f.session, f.wid, CharacterInput{Name: " ", ImageFileVersionID: image}); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("blank name: %v", err)
	}
	created, err := f.s.CreateCharacter(ctx, f.session, f.wid, CharacterInput{Name: " 店员小岚 ", ImageFileVersionID: image}, "character-key")
	if err != nil || created.Name != "店员小岚" || created.Revision != "1" || created.CurrentVersion.VoiceFileVersionID != nil {
		t.Fatalf("created=%+v err=%v", created, err)
	}
	if replay, err := f.s.CreateCharacter(ctx, f.session, f.wid, CharacterInput{Name: "店员小岚", ImageFileVersionID: image}, "character-key"); err != nil || replay.ID != created.ID {
		t.Fatalf("replay=%+v err=%v", replay, err)
	}
	updated, err := f.s.UpdateCharacter(ctx, f.session, f.wid, created.ID, CharacterInput{ExpectedRevision: "1", Name: "小岚", ImageFileVersionID: image, VoiceFileVersionID: &audio})
	if err != nil || updated.Revision != "2" || updated.CurrentVersion.VoiceFileVersionID == nil || *updated.CurrentVersion.VoiceFileVersionID != audio {
		t.Fatalf("updated=%+v err=%v", updated, err)
	}
	if _, err := f.s.UpdateCharacter(ctx, f.session, f.wid, created.ID, CharacterInput{ExpectedRevision: "1", Name: "旧修订", ImageFileVersionID: image}); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("stale revision: %v", err)
	}
	if _, err := f.db.Exec(`UPDATE asset_character_versions SET name='改写' WHERE character_id=$1`, created.ID); err == nil {
		t.Fatal("character history was rewritten")
	}
	page, err := f.s.ListCharacters(ctx, f.session, f.wid, "小岚", "", 10)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != created.ID {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	raw, mime, err := f.s.CharacterFilePreview(ctx, f.session, f.wid, created.ID, audio)
	if err != nil || mime != "audio/wav" || len(raw) == 0 {
		t.Fatalf("voice preview mime=%s err=%v", mime, err)
	}
	stray := profileReadyImage(t, f, f.wid, "stray", 99).VersionID
	if _, _, err := f.s.CharacterFilePreview(ctx, f.session, f.wid, created.ID, stray); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("preview of an unrelated file: %v", err)
	}
}

func TestExactStoryboardVoiceSurvivesCurrentCharacterRemovingVoice(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	now := licenseNow(f)
	original := licensedCharacter(t, f, "历史声音角色", true)
	for _, id := range []string{original.CurrentVersion.ImageFileVersionID, *original.CurrentVersion.VoiceFileVersionID} {
		if _, err := f.s.CreateLicense(ctx, f.session, f.wid, licenseFor("file", id, now.Add(-time.Hour), now.Add(time.Hour))); err != nil {
			t.Fatal(err)
		}
	}
	project, err := f.s.CreateProfileProject(ctx, f.session, f.wid, "精确历史声音", "exact-voice-project")
	if err != nil {
		t.Fatal(err)
	}
	refs := []StoryboardReference{{Kind: "character", ID: original.ID, VersionID: original.CurrentVersion.ID, Voice: true}}
	register := func(confirm bool) error {
		return f.s.with(ctx, f.session, f.wid, func(store Store) error {
			return f.s.RegisterStoryboardDependencies(ctx, store, f.session, f.wid, project.ID, "CN", refs, confirm)
		})
	}
	if err = register(false); err != nil {
		t.Fatal(err)
	}
	check, err := f.s.RunProjectLicenseCheck(ctx, f.session, f.wid, project.ID, "0")
	if err != nil || !check.Passed {
		t.Fatal(check, err)
	}
	if _, err = f.s.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, project.ID, check.ID, "0"); err != nil {
		t.Fatal(err)
	}
	if err = register(true); err != nil {
		t.Fatal("original voice confirmation", err)
	}
	current, err := f.s.UpdateCharacter(ctx, f.session, f.wid, original.ID, CharacterInput{ExpectedRevision: original.Revision, Name: "当前无声音角色", ImageFileVersionID: original.CurrentVersion.ImageFileVersionID}, "remove-current-voice")
	if err != nil {
		t.Fatal(err)
	}
	if current.CurrentVersion.VoiceFileVersionID != nil || current.CurrentVersion.ID == original.CurrentVersion.ID {
		t.Fatal("fixture did not create a separate voiceless version")
	}
	if err = register(true); err != nil {
		t.Fatal("current version change invalidated the exact historical voice", err)
	}
	// Choosing the current voiceless version must not silently select its old voice.
	next, err := f.s.CreateProfileProject(ctx, f.session, f.wid, "当前无声音项目", "current-voiceless-project")
	if err != nil {
		t.Fatal(err)
	}
	status, err := f.s.AddProjectLicenseRequirement(ctx, f.session, f.wid, next.ID, LicenseRequirement{SubjectType: "character", SubjectID: original.ID, Purpose: "marketing", Region: "CN"})
	if err != nil {
		t.Fatal(err)
	}
	if len(status.Requirements) != 1 || status.Requirements[0].SubjectType != "character" {
		t.Fatalf("current selection inherited historical voice: %+v", status.Requirements)
	}
	refs[0].VersionID = current.CurrentVersion.ID
	if err = register(true); !errors.Is(err, identity.ErrInvalid) {
		t.Fatal("voiceless exact version accepted for voice", err)
	}
	refs[0].VersionID = original.CurrentVersion.ID
	licenses, err := f.s.ListLicenses(ctx, f.session, f.wid, "voice", original.ID)
	if err != nil || len(licenses) != 1 {
		t.Fatal(licenses, err)
	}
	if err = f.s.RevokeLicense(ctx, f.session, f.wid, licenses[0].ID); err != nil {
		t.Fatal(err)
	}
	var blocked *LicenseBlockedError
	if err = register(true); !errors.As(err, &blocked) {
		t.Fatal("revoked historical voice was accepted", err)
	}
}
