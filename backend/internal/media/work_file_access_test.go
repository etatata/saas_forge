package media

import (
	"context"
	"errors"
	"strings"
	"testing"

	"dianying.local/backend/internal/kernel"
)

func TestExactWorkFilePurposeSeparatesReviewAndDelivery(t *testing.T) {
	ctx := context.Background()
	store, v, o := assessmentFixture(t)
	ref := WorkFileResource{
		ProjectID: v.ProjectID, TaskID: v.TaskID, WorkVersionID: v.ID,
		FileID: o.File.FileID, FileVersionID: o.File.VersionID, SHA256: o.File.SHA256,
	}
	recordAssessmentFixture(t, store, v, o, TechnicalStream, "succeeded", "SPEC_CONFIRMED")
	recordAssessmentFixture(t, store, v, o, ManualReviewStream, "passed", "POLICY_CONFIRMED")
	if got, err := RequireWorkFileAxesTx(ctx, store, v.WorkspaceID, ref, WorkReviewPlayback); !errors.Is(err, kernel.ErrForbidden) || got.Output != nil {
		t.Fatal("unknown machine review admitted playback", got, err)
	}
	recordAssessmentFixture(t, store, v, o, MachineReviewStream, "passed", "POLICY_CONFIRMED")
	if got, err := RequireWorkFileAxesTx(ctx, store, v.WorkspaceID, ref, WorkReviewPlayback); err != nil || got.Output == nil || got.Output.File != o.File {
		t.Fatal("review playback should allow an unaccepted version under the other gates", got, err)
	}
	delivery := []WorkFilePurpose{WorkOriginalDownload, WorkExport, WorkMaterialReuse}
	for _, use := range delivery {
		if _, err := RequireWorkFileAxesTx(ctx, store, v.WorkspaceID, ref, use); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s admitted before quality and acceptance: %v", use, err)
		}
	}
	recordAssessmentFixture(t, store, v, o, QualityStream, "passed", "CONFIRMED_FACTS_MATCH")
	recordAssessmentFixture(t, store, v, o, AcceptanceStream, "accepted", "EXPLICIT_ACCEPTANCE")
	for _, use := range delivery {
		if _, err := RequireWorkFileAxesTx(ctx, store, v.WorkspaceID, ref, use); err != nil {
			t.Errorf("%s denied after all four facts: %v", use, err)
		}
	}
	recordAssessmentFixture(t, store, v, o, ManualReviewStream, "rejected", "POLICY_REJECTED")
	if _, err := RequireWorkFileAxesTx(ctx, store, v.WorkspaceID, ref, WorkReviewPlayback); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatal("manual rejection did not restrict previous machine pass", err)
	}
}

func TestExactWorkFilePurposeRejectsDifferentResourceAndUnknownPurpose(t *testing.T) {
	ctx := context.Background()
	store, v, o := assessmentFixture(t)
	recordAssessmentFixture(t, store, v, o, TechnicalStream, "succeeded", "SPEC_CONFIRMED")
	recordAssessmentFixture(t, store, v, o, MachineReviewStream, "passed", "POLICY_CONFIRMED")
	exact := WorkFileResource{ProjectID: v.ProjectID, TaskID: v.TaskID, WorkVersionID: v.ID, FileID: o.File.FileID, FileVersionID: o.File.VersionID, SHA256: o.File.SHA256}
	for _, c := range []struct {
		name   string
		change func(*WorkFileResource)
	}{
		{"project", func(ref *WorkFileResource) { ref.ProjectID = kernel.NewID() }},
		{"task", func(ref *WorkFileResource) { ref.TaskID = kernel.NewID() }},
		{"file", func(ref *WorkFileResource) { ref.FileID = kernel.NewID() }},
		{"version", func(ref *WorkFileResource) { ref.FileVersionID = kernel.NewID() }},
		{"sha", func(ref *WorkFileResource) { ref.SHA256 = strings.Repeat("e", 64) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			ref := exact
			c.change(&ref)
			if got, err := RequireWorkFileAxesTx(ctx, store, v.WorkspaceID, ref, WorkReviewPlayback); err == nil || got.Output != nil {
				t.Fatalf("changed %s admitted: %v", c.name, err)
			}
		})
	}
	if got, err := RequireWorkFileAxesTx(ctx, store, v.WorkspaceID, exact, WorkFilePurpose("file_preview")); !errors.Is(err, kernel.ErrInvalid) || got.Output != nil {
		t.Fatal("unknown purpose did not fail closed", err)
	}
}
