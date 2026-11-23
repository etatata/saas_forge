package application

import (
	"context"
	"database/sql"
	"strconv"

	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
)

type WorkReviewVersion struct {
	WorkVersionID       string              `json:"workVersionId"`
	WorkID              string              `json:"workId"`
	ProjectID           string              `json:"projectId"`
	TaskID              string              `json:"taskId"`
	Ordinal             string              `json:"ordinal"`
	Technical           string              `json:"technical"`
	MachineReview       string              `json:"machineReview"`
	ManualReview        string              `json:"manualReview"`
	Quality             string              `json:"quality"`
	Acceptance          string              `json:"acceptance"`
	AcceptanceRevision  string              `json:"acceptanceRevision"`
	PlaybackRequestable bool                `json:"playbackRequestable"`
	DeliveryRequestable bool                `json:"deliveryRequestable"`
	File                *WorkReviewFile     `json:"file,omitempty"`
	LatestAppeal        *WorkAppealReceipt  `json:"latestAppeal,omitempty"`
	SampleCoverage      *WorkSampleCoverage `json:"sampleCoverage,omitempty"`
}

type WorkSampleCoverage struct {
	EndMS      int64 `json:"endMs"`
	DurationMS int64 `json:"durationMs"`
}

type WorkReviewFile struct {
	FileID        string `json:"fileId"`
	FileVersionID string `json:"fileVersionId"`
	SHA256        string `json:"sha256"`
}

// ReadWorkReviewVersion returns the exact version and the current axes for
// merchant review. The separate byte proxy authorizes each requested use.
func (s *Service) ReadWorkReviewVersion(ctx context.Context, session identity.Session, wid, project, id string) (WorkReviewVersion, error) {
	if s == nil || s.transactions == nil || s.creation == nil {
		return WorkReviewVersion{}, media.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, project, id) {
		return WorkReviewVersion{}, identity.ErrInvalid
	}
	var out WorkReviewVersion
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		if _, _, err := s.creation.LoadProject(ctx, creationstore.New(tx, s.admissionReferences.Bind(tx)), wid, project, false); err != nil {
			return err
		}
		var err error
		out, err = readWorkReviewVersionTx(ctx, tx, wid, project, id)
		if err != nil {
			return err
		}
		return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
	})
	if err != nil {
		return WorkReviewVersion{}, err
	}
	return out, nil
}

func readWorkReviewVersionTx(ctx context.Context, tx *sql.Tx, wid, project, id string) (WorkReviewVersion, error) {
	axes, err := media.ReadVersionAxesTx(ctx, mediastore.New(tx), wid, id)
	if err != nil {
		return WorkReviewVersion{}, err
	}
	if axes.Version.ProjectID != project {
		return WorkReviewVersion{}, identity.ErrNotFound
	}
	return workReviewWithAppeal(ctx, tx, axes)
}

func workReviewWithAppeal(ctx context.Context, tx *sql.Tx, axes media.VersionAxes) (WorkReviewVersion, error) {
	out := workReviewFromAxes(axes)
	var err error
	if out.File != nil {
		out.LatestAppeal, err = latestWorkAppealReceipt(ctx, tx, axes.Version.WorkspaceID, out.WorkVersionID)
	}
	return out, err
}

func workReviewFromAxes(axes media.VersionAxes) WorkReviewVersion {
	version := axes.Version
	gate := media.EvaluateVersionAxes(axes)
	out := WorkReviewVersion{
		WorkVersionID: version.ID, WorkID: version.WorkID, ProjectID: version.ProjectID, TaskID: version.TaskID, Ordinal: strconv.FormatInt(version.Ordinal, 10),
		Technical: axes.Technical.State, MachineReview: axes.Review.Machine.State, ManualReview: axes.Review.Manual.State,
		Quality: axes.Quality.State, Acceptance: axes.Acceptance.State,
		AcceptanceRevision:  strconv.FormatInt(axes.Acceptance.Revision, 10),
		PlaybackRequestable: gate.Technical && gate.Review,
		DeliveryRequestable: version.AllowsFinal() && gate.Technical && gate.Review && gate.Quality && gate.Accepted,
	}
	if axes.Output != nil {
		f := axes.Output.File
		out.File = &WorkReviewFile{FileID: f.FileID, FileVersionID: f.VersionID, SHA256: f.SHA256}
	}
	if version.Purpose == media.SampleProduction {
		out.SampleCoverage = &WorkSampleCoverage{EndMS: version.EndMS, DurationMS: version.DurationMS}
	}
	return out
}

func (s *Service) ReadWorkVersion(ctx context.Context, session identity.Session, wid, project, id string) (media.WorkVersionView, error) {
	if s == nil || s.transactions == nil || s.creation == nil {
		return media.WorkVersionView{}, media.ErrUnavailable
	}
	var out media.WorkVersionView
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		if _, _, err := s.creation.LoadProject(ctx, creationstore.New(tx, s.admissionReferences.Bind(tx)), wid, project, false); err != nil {
			return err
		}
		var err error
		out, err = media.ReadWorkVersionTx(ctx, mediastore.New(tx), wid, id)
		if err != nil {
			return err
		}
		if out.Version.ProjectID != project {
			return identity.ErrNotFound
		}
		return nil
	})
	if err != nil {
		return media.WorkVersionView{}, err
	}
	return out, nil
}
