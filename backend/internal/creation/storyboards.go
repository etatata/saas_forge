package creation

import (
	"context"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"errors"
)

type Storyboard struct {
	ID          string          `json:"id"`
	WorkspaceID string          `json:"workspaceId"`
	ProjectRef  string          `json:"projectRef"`
	Revision    int64           `json:"revision"`
	Confirmed   bool            `json:"confirmed"`
	Content     json.RawMessage `json:"content"`
}

func (s *Service) GetStoryboard(ctx context.Context, session identity.Session, wid, project string) (Storyboard, error) {
	var out Storyboard
	err := s.with(ctx, session, wid, func(store StoryboardStore) error {
		row, err := store.ReadStoryboard(ctx, wid, session.UserID, project, false, false)
		out = row.Storyboard
		return err
	})
	return out, err
}
func sameRevision(a, b *int64) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}
func (s *Service) SaveStoryboard(ctx context.Context, session identity.Session, wid, project string, content []byte, expected int64) (Storyboard, error) {
	if project == "" || !json.Valid(content) {
		return Storyboard{}, identity.ErrInvalid
	}
	var out Storyboard
	err := s.with(ctx, session, wid, func(store StoryboardStore) error {
		var projectRevision *int64
		if projectID.MatchString(project) {
			_, revision, err := s.LoadProject(ctx, store, wid, project, true)
			if err != nil {
				return err
			}
			projectRevision = &revision
		}
		row, err := store.ReadStoryboard(ctx, wid, session.UserID, project, false, true)
		if errors.Is(err, identity.ErrNotFound) {
			if expected != 0 {
				return identity.ErrConflict
			}
			row = StoredStoryboard{Storyboard: Storyboard{ID: identity.NewID(), WorkspaceID: wid, ProjectRef: project, Revision: 1, Content: content}, ProjectRevision: projectRevision}
			err = store.InsertStoryboard(ctx, wid, session.UserID, row)
			out = row.Storyboard
			return err
		}
		if err != nil {
			return err
		}
		if row.Revision != expected || (row.Confirmed && sameRevision(row.ProjectRevision, projectRevision)) {
			return identity.ErrConflict
		}
		row.Revision++
		row.Content = content
		row.Confirmed = false
		row.ProjectRevision = projectRevision
		err = store.UpdateStoryboard(ctx, wid, session.UserID, row, expected)
		out = row.Storyboard
		return err
	})
	return out, err
}
func (s *Service) ConfirmStoryboard(ctx context.Context, session identity.Session, wid, id string) error {
	return s.with(ctx, session, wid, func(store StoryboardStore) error {
		row, err := store.ReadStoryboard(ctx, wid, session.UserID, id, true, false)
		if err != nil {
			return err
		}
		if projectID.MatchString(row.ProjectRef) {
			_, revision, err := s.LoadProject(ctx, store, wid, row.ProjectRef, true)
			if err != nil {
				return err
			}
			if row.ProjectRevision == nil || *row.ProjectRevision != revision {
				return identity.ErrConflict
			}
		}
		return store.ConfirmStoredStoryboard(ctx, wid, session.UserID, id)
	})
}

// ForkStoryboard 保留已确认历史，新修订必须经过独立确认。
func (s *Service) ForkStoryboard(ctx context.Context, session identity.Session, wid, id string, content []byte, expected int64) (Storyboard, error) {
	if !json.Valid(content) {
		return Storyboard{}, identity.ErrInvalid
	}
	var out Storyboard
	err := s.with(ctx, session, wid, func(store StoryboardStore) error {
		row, err := store.ReadStoryboard(ctx, wid, session.UserID, id, true, true)
		if err != nil {
			return err
		}
		if row.Revision != expected || !row.Confirmed {
			return identity.ErrConflict
		}
		if err := store.AppendStoryboardRevision(ctx, row, true); err != nil {
			return err
		}
		row.Revision++
		row.Confirmed = false
		row.Content = content
		if err := store.UpdateStoryboard(ctx, wid, session.UserID, row, expected); err != nil {
			return err
		}
		if err := store.AppendStoryboardRevision(ctx, row, false); err != nil {
			return err
		}
		out = row.Storyboard
		return nil
	})
	return out, err
}
