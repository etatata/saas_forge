package creation

import (
	"errors"
	"strings"
	"testing"

	"dianying.local/backend/internal/kernel"
)

func referenceStageFixture() (ReferenceStageQuote, ReferenceStageQuote, ReferenceRemixSelection) {
	workspace, project, request := kernel.NewID(), kernel.NewID(), kernel.NewID()
	analysisDigest := strings.Repeat("a", 64)
	analysis := ReferenceStageQuote{ID: kernel.NewID(), WorkspaceID: workspace, ProjectID: project, RequestID: request, Stage: ReferenceAnalysisStage, SourceDigest: analysisDigest, Confirmed: true}
	remix := ReferenceStageQuote{ID: kernel.NewID(), WorkspaceID: workspace, ProjectID: project, RequestID: request, Stage: ReferenceRemixStage, SourceDigest: strings.Repeat("b", 64), Confirmed: true}
	selection := ReferenceRemixSelection{AnalysisQuoteID: analysis.ID, RemixQuoteID: remix.ID, WorkspaceID: workspace, ProjectID: project, RequestID: request, AnalysisDigest: analysisDigest, StructureKey: "hook-fast-pace", NewMaterialDigest: remix.SourceDigest, NewMaterialRightsConfirmed: true}
	return analysis, remix, selection
}

func TestReferenceRemixSelectionKeepsAnalysisAndProductionQuotesSeparate(t *testing.T) {
	analysis, remix, selection := referenceStageFixture()
	if err := ValidateReferenceRemixSelection(selection, analysis, remix); err != nil {
		t.Fatal("valid two-stage selection rejected", err)
	}
	for name, mutate := range map[string]func(*ReferenceRemixSelection){
		"missing structure":         func(in *ReferenceRemixSelection) { in.StructureKey = "" },
		"unconfirmed new material":  func(in *ReferenceRemixSelection) { in.NewMaterialRightsConfirmed = false },
		"analysis quote reused":     func(in *ReferenceRemixSelection) { in.RemixQuoteID = in.AnalysisQuoteID },
		"analysis digest drift":     func(in *ReferenceRemixSelection) { in.AnalysisDigest = strings.Repeat("d", 64) },
		"new material digest drift": func(in *ReferenceRemixSelection) { in.NewMaterialDigest = strings.Repeat("e", 64) },
	} {
		t.Run(name, func(t *testing.T) {
			candidate := selection
			mutate(&candidate)
			if err := ValidateReferenceRemixSelection(candidate, analysis, remix); err == nil {
				t.Fatal("invalid remix selection was accepted")
			}
		})
	}
}

func TestReferenceRemixSelectionRejectsUnconfirmedOrCrossScopeQuotes(t *testing.T) {
	analysis, remix, selection := referenceStageFixture()
	analysis.Confirmed = false
	if err := ValidateReferenceRemixSelection(selection, analysis, remix); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("unconfirmed analysis quote returned %v", err)
	}
	analysis, remix, selection = referenceStageFixture()
	remix.ProjectID = kernel.NewID()
	if err := ValidateReferenceRemixSelection(selection, analysis, remix); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("cross-project remix quote returned %v", err)
	}
}

func TestReferenceStageQuoteRequiresExpectedStageAndImmutableDigest(t *testing.T) {
	analysis, _, _ := referenceStageFixture()
	if err := ValidateReferenceStageQuote(analysis, ReferenceRemixStage); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("analysis quote accepted as remix quote: %v", err)
	}
	analysis.SourceDigest = strings.Repeat("0", 64)
	if err := ValidateReferenceStageQuote(analysis, ReferenceAnalysisStage); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("zero source digest accepted: %v", err)
	}
}
