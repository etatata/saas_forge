package creation

import (
	"strings"

	"dianying.local/backend/internal/kernel"
)

const (
	ReferenceAnalysisStage = "analysis"
	ReferenceRemixStage    = "remix"
)

// ReferenceStageQuote is the small, immutable scope needed to keep reference
// analysis and later re-creation in separate billing stages. Billing owns the
// persisted quote and reservation. Creation only validates that a selection
// cannot combine the two stages or reuse an analysis quote for production.
type ReferenceStageQuote struct {
	ID, WorkspaceID, ProjectID, RequestID string
	Stage                                 string
	SourceDigest                          string
	Confirmed                             bool
}

// ReferenceRemixSelection is the reviewed hand-off from analysis to a new
// production scope. New material rights are supplied by the assets domain and
// are never inferred from the reference analysis result.
type ReferenceRemixSelection struct {
	AnalysisQuoteID, RemixQuoteID string
	WorkspaceID, ProjectID        string
	RequestID                     string
	AnalysisDigest                string
	StructureKey                  string
	NewMaterialDigest             string
	NewMaterialRightsConfirmed    bool
}

func ValidateReferenceStageQuote(quote ReferenceStageQuote, expectedStage string) error {
	if expectedStage != ReferenceAnalysisStage && expectedStage != ReferenceRemixStage {
		return kernel.ErrInvalid
	}
	if !validOutcomeIDs(quote.ID, quote.WorkspaceID, quote.ProjectID, quote.RequestID) || quote.Stage != expectedStage || !referenceHash(quote.SourceDigest) {
		return kernel.ErrInvalid
	}
	if !quote.Confirmed {
		return kernel.ErrConflict
	}
	return nil
}

func ValidateReferenceRemixSelection(in ReferenceRemixSelection, analysis, remix ReferenceStageQuote) error {
	if !validOutcomeIDs(in.AnalysisQuoteID, in.RemixQuoteID, in.WorkspaceID, in.ProjectID, in.RequestID) || in.AnalysisQuoteID == in.RemixQuoteID ||
		!referenceHash(in.AnalysisDigest) || !referenceHash(in.NewMaterialDigest) || strings.TrimSpace(in.StructureKey) == "" || len(in.StructureKey) > 128 || !validActionKey(in.StructureKey) ||
		!in.NewMaterialRightsConfirmed {
		return kernel.ErrInvalid
	}
	if err := ValidateReferenceStageQuote(analysis, ReferenceAnalysisStage); err != nil {
		return err
	}
	if err := ValidateReferenceStageQuote(remix, ReferenceRemixStage); err != nil {
		return err
	}
	if analysis.ID != in.AnalysisQuoteID || remix.ID != in.RemixQuoteID || analysis.WorkspaceID != in.WorkspaceID || remix.WorkspaceID != in.WorkspaceID ||
		analysis.ProjectID != in.ProjectID || remix.ProjectID != in.ProjectID || analysis.RequestID != in.RequestID || remix.RequestID != in.RequestID {
		return kernel.ErrConflict
	}
	if analysis.SourceDigest != in.AnalysisDigest {
		return kernel.ErrConflict
	}
	if remix.SourceDigest != in.NewMaterialDigest {
		return kernel.ErrConflict
	}
	return nil
}
