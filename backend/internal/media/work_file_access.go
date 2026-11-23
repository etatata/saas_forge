package media

import (
	"context"

	"dianying.local/backend/internal/kernel"
)

type WorkFileResource struct {
	ProjectID, TaskID, WorkVersionID string
	FileID, FileVersionID, SHA256    string
}

func (r WorkFileResource) Valid() bool {
	for _, id := range []string{r.ProjectID, r.TaskID, r.WorkVersionID, r.FileID, r.FileVersionID} {
		if !workID.MatchString(id) {
			return false
		}
	}
	return workDigest.MatchString(r.SHA256)
}

type WorkFilePurpose string

const (
	WorkReviewPlayback   WorkFilePurpose = "review_playback"
	WorkOriginalDownload WorkFilePurpose = "original_download"
	WorkExport           WorkFilePurpose = "export"
	WorkMaterialReuse    WorkFilePurpose = "material_reuse"
)

// RequireWorkFileAxesTx checks the exact work and file facts for the requested
// use. A caller still needs current authorization, licensing, storage and billing.
func RequireWorkFileAxesTx(ctx context.Context, queries AssessmentQueries, wid string, ref WorkFileResource, use WorkFilePurpose) (VersionAxes, error) {
	requiresAcceptance := true
	switch use {
	case WorkReviewPlayback:
		requiresAcceptance = false
	case WorkOriginalDownload, WorkExport, WorkMaterialReuse:
	default:
		return VersionAxes{}, kernel.ErrInvalid
	}
	if !ref.Valid() {
		return VersionAxes{}, kernel.ErrInvalid
	}
	axes, err := ReadVersionAxesTx(ctx, queries, wid, ref.WorkVersionID)
	if err != nil {
		return VersionAxes{}, err
	}
	if axes.Version.ProjectID != ref.ProjectID || axes.Version.TaskID != ref.TaskID {
		return VersionAxes{}, kernel.ErrNotFound
	}
	if axes.Output == nil {
		return VersionAxes{}, kernel.ErrForbidden
	}
	origin := axes.Output
	file := origin.File
	if origin.RunID != axes.Version.RunID || origin.GraphID != axes.Version.GraphID || origin.NodeKey != axes.Version.NodeKey ||
		file.WorkspaceID != wid || file.FileID != ref.FileID || file.VersionID != ref.FileVersionID || file.SHA256 != ref.SHA256 || file.Kind != "video" || file.ByteSize < 1 {
		return VersionAxes{}, kernel.ErrConflict
	}
	gate := EvaluateVersionAxes(axes)
	if !gate.Technical || !gate.Review || requiresAcceptance && (!axes.Version.AllowsFinal() || !gate.Quality || !gate.Accepted) {
		return VersionAxes{}, kernel.ErrForbidden
	}
	return axes, nil
}
