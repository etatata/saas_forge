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

const workReviewPageSize = 20

type WorkReviewEntry struct {
	WorkID       string                  `json:"workId"`
	ProjectID    string                  `json:"projectId"`
	ProjectName  string                  `json:"projectName"`
	RequestID    string                  `json:"requestId"`
	TaskID       string                  `json:"taskId"`
	TaskKind     string                  `json:"taskKind"`
	VariantKey   string                  `json:"variantKey,omitempty"`
	Review       *WorkReviewVersion      `json:"review,omitempty"`
	ReviewWindow *media.InspectionWindow `json:"reviewWindow,omitempty"`
	Latest       *WorkReviewVersion      `json:"latest,omitempty"`
	Sample       *WorkReviewVersion      `json:"sample,omitempty"`
}

type WorkReviewList struct {
	Items      []WorkReviewEntry `json:"items"`
	NextCursor string            `json:"nextCursor,omitempty"`
}

func (s *Service) ListWorkReviews(ctx context.Context, session identity.Session, wid, after string) (WorkReviewList, error) {
	if s == nil || s.transactions == nil || s.creation == nil {
		return WorkReviewList{}, media.ErrUnavailable
	}
	if !resourceIDForOutcome(wid) || (after != "" && !resourceIDForOutcome(after)) {
		return WorkReviewList{}, identity.ErrInvalid
	}
	out := WorkReviewList{Items: []WorkReviewEntry{}}
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		items, err := mediastore.New(tx).ListReviewWorks(ctx, wid, after, workReviewPageSize+1)
		if err != nil {
			return err
		}
		if len(items) > workReviewPageSize {
			items = items[:workReviewPageSize]
			out.NextCursor = items[len(items)-1].WorkID
		}
		projects := creationstore.New(tx, s.admissionReferences.Bind(tx))
		for _, item := range items {
			name, _, err := s.creation.LoadProject(ctx, projects, wid, item.ProjectID, false)
			if err != nil {
				return err
			}
			entry := WorkReviewEntry{WorkID: item.WorkID, ProjectID: item.ProjectID, ProjectName: name, RequestID: item.RequestID, TaskID: item.TaskID, TaskKind: item.TaskKind, VariantKey: item.VariantKey}
			if err := readWorkListVersions(ctx, tx, wid, item, &entry); err != nil {
				return err
			}
			out.Items = append(out.Items, entry)
		}
		return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
	})
	if err != nil {
		return WorkReviewList{}, err
	}
	return out, nil
}

func readWorkListVersions(ctx context.Context, tx *sql.Tx, wid string, item mediastore.ReviewWorkPosition, entry *WorkReviewEntry) error {
	store := mediastore.New(tx)
	for _, candidate := range []struct {
		id          string
		destination **WorkReviewVersion
	}{
		{item.DefaultVersionID, &entry.Review},
		{item.LatestVersionID, &entry.Latest},
		{item.SampleVersionID, &entry.Sample},
	} {
		if candidate.id == "" {
			continue
		}
		axes, err := media.ReadVersionAxesTx(ctx, store, wid, candidate.id)
		if err != nil {
			return err
		}
		v := axes.Version
		if v.WorkID != item.WorkID || v.ProjectID != item.ProjectID || v.TaskID != item.TaskID || v.RequestID != item.RequestID ||
			(candidate.destination == &entry.Sample) != (v.Purpose == media.SampleProduction) {
			return identity.ErrConflict
		}
		review, err := workReviewWithAppeal(ctx, tx, axes)
		if err != nil {
			return err
		}
		*candidate.destination = &review
		if candidate.destination == &entry.Review {
			_, window, _, err := workInspectionSourceTx(ctx, tx, axes, WorkQualityPolicy)
			if err != nil {
				return err
			}
			if window.EndMS > window.StartMS {
				entry.ReviewWindow = &window
			}
		}
	}
	return nil
}

type WorkVersionHistory struct {
	Items      []WorkReviewVersion `json:"items"`
	NextCursor string              `json:"nextCursor,omitempty"`
}

func (s *Service) ListWorkVersionHistory(ctx context.Context, session identity.Session, wid, work, after string) (WorkVersionHistory, error) {
	if s == nil || s.transactions == nil || s.creation == nil {
		return WorkVersionHistory{}, media.ErrUnavailable
	}
	var before int64
	if after != "" {
		value, err := strconv.ParseInt(after, 10, 64)
		if err != nil || value <= 0 || strconv.FormatInt(value, 10) != after {
			return WorkVersionHistory{}, identity.ErrInvalid
		}
		before = value
	}
	if !resourceIDForOutcome(wid, work) {
		return WorkVersionHistory{}, identity.ErrInvalid
	}
	out := WorkVersionHistory{Items: []WorkReviewVersion{}}
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		store := mediastore.New(tx)
		parent, err := store.ReadSingleWorkHistory(ctx, wid, work)
		if err != nil {
			return err
		}
		if _, _, err := s.creation.LoadProject(ctx, creationstore.New(tx, s.admissionReferences.Bind(tx)), wid, parent.ProjectID, false); err != nil {
			return err
		}
		ids, err := store.ListFinalWorkVersionIDs(ctx, wid, work, before, workReviewPageSize+1)
		if err != nil {
			return err
		}
		for _, id := range ids[:min(workReviewPageSize, len(ids))] {
			axes, err := media.ReadVersionAxesTx(ctx, store, wid, id)
			if err != nil {
				return err
			}
			if axes.Version.WorkID != work || axes.Version.ProjectID != parent.ProjectID ||
				axes.Version.TaskID != parent.TaskID || axes.Version.Purpose == media.SampleProduction {
				return identity.ErrConflict
			}
			out.Items = append(out.Items, workReviewFromAxes(axes))
		}
		if len(ids) > workReviewPageSize {
			out.NextCursor = out.Items[len(out.Items)-1].Ordinal
		}
		return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
	})
	if err != nil {
		return WorkVersionHistory{}, err
	}
	return out, nil
}
