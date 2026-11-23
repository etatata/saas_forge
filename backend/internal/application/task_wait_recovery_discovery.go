package application

import (
	"context"
	"database/sql"

	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

const taskWaitRecoveryPageSize = 20

type ProjectTaskWaitRecoveryPage struct {
	Items      []creation.TaskWaitRecoveryCandidate `json:"items"`
	NextCursor *string                              `json:"nextCursor"`
}

func (s *Service) ListProjectTaskWaitRecoveries(ctx context.Context, session identity.Session, wid, project, after string) (ProjectTaskWaitRecoveryPage, error) {
	var page ProjectTaskWaitRecoveryPage
	if s == nil || s.transactions == nil || s.creation == nil {
		return page, creation.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, project) || (after != "" && !resourceIDForOutcome(after)) {
		return page, kernel.ErrInvalid
	}
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		if err := requireWorkspaceConfirmationRole(ctx, tx, session.UserID, wid); err != nil {
			return err
		}
		creates := creationstore.New(tx, creationstore.References{})
		if _, _, err := s.creation.LoadProject(ctx, creates, wid, project, false); err != nil {
			return err
		}
		var exclude []string
		if !s.sampleProductionReady {
			var err error
			exclude, err = workflowstore.New(tx).ListSampleWaitRecoveryRoots(ctx, wid, project)
			if err != nil {
				return err
			}
		}
		items, err := creates.ListProjectTaskWaitRecoveryCandidates(ctx, wid, project, after, taskWaitRecoveryPageSize+1, s.sampleProductionReady, exclude)
		if err != nil {
			return err
		}
		if len(items) > taskWaitRecoveryPageSize {
			cursor := items[taskWaitRecoveryPageSize-1].VideoTaskID
			page.NextCursor = &cursor
			items = items[:taskWaitRecoveryPageSize]
		}
		page.Items = items
		return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
	})
	if err != nil {
		return ProjectTaskWaitRecoveryPage{}, err
	}
	return page, nil
}
