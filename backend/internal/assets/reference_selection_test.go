package assets

import (
	"context"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
	"testing"
	"time"
)

const selectionWorkspace = "11111111-1111-4111-8111-111111111111"
const selectionEntity = "22222222-2222-4222-8222-222222222222"
const selectionVersion = "33333333-3333-4333-8333-333333333333"

type selectionReader struct {
	Store
	state, media string
	expired      bool
}

func (m selectionReader) LockUpload(_ context.Context, _ string, wid, id string) (filevault.Record, error) {
	if wid != selectionWorkspace || id != selectionEntity {
		return filevault.Record{}, identity.ErrNotFound
	}
	return filevault.Record{Upload: filevault.Upload{ID: id, WorkspaceID: wid, VersionID: selectionVersion, Name: "合成首帧", State: m.state, Media: &filevault.Media{Kind: m.media}}}, nil
}
func (m selectionReader) LicenseSubjectExists(context.Context, string, string, string) (bool, error) {
	return true, nil
}
func (m selectionReader) LicenseParents(context.Context, string, string, string) ([]LicenseSubject, error) {
	return nil, nil
}
func (m selectionReader) SubjectLicenses(context.Context, string, string, string, int) ([]License, error) {
	rights, scope := "synthetic", "workspace"
	end := time.Unix(2000, 0)
	if m.expired {
		end = time.Unix(999, 0)
	}
	return []License{{ID: selectionEntity, Status: "active", RightsBasis: &rights, Scope: &scope, Purpose: "marketing", Region: "CN", EvidenceRef: "合成许可", StartsAt: time.Unix(1, 0), ExpiresAt: end}}, nil
}
func TestReferenceSelectionSeparatesExactReadyLicensedUseAndNeverWrites(t *testing.T) {
	input := ReferenceSelectionInput{Kind: "file", ID: selectionEntity, VersionID: selectionVersion, Purpose: "first_frame", Region: "CN"}
	for _, tc := range []struct {
		name, state, media, purpose, version string
		expired, allowed                     bool
	}{
		{"valid", "ready", "image", "first_frame", selectionVersion, false, true},
		{"not_ready", "uploaded", "image", "first_frame", selectionVersion, false, false},
		{"expired", "ready", "image", "first_frame", selectionVersion, true, false},
		{"wrong_media", "ready", "audio", "first_frame", selectionVersion, false, false},
		{"visual_unsupported", "ready", "image", "visual_reference", selectionVersion, false, false},
		{"exact_version_missing", "ready", "image", "first_frame", selectionEntity, false, false},
		{"audio", "ready", "audio", "composition_audio", selectionVersion, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := input
			in.Purpose = tc.purpose
			in.VersionID = tc.version
			view, err := checkReferenceSelection(context.Background(), selectionReader{state: tc.state, media: tc.media, expired: tc.expired}, selectionWorkspace, in, time.Unix(1000, 0))
			if err != nil || view.Available != tc.allowed || view.VersionID != tc.version {
				t.Fatal("wrong selection decision", view, err)
			}
			if !tc.allowed && view.Reason == "" {
				t.Fatal("blocked selection lacked readable reason")
			}
		})
	}
}
