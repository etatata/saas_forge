package application

import (
	"context"
	"database/sql"
	"strconv"

	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

type WorkVersionInput struct{ GraphID, NodeKey string }

// PrepareWorkVersion is an internal identity operation, not rendering, delivery
// or a user-facing generation endpoint. Every call rechecks current membership.
func (s *Service) PrepareWorkVersion(ctx context.Context, session identity.Session, wid, project string, in WorkVersionInput) (media.WorkVersion, error) {
	if s == nil || s.transactions == nil || s.creation == nil || s.assets == nil {
		return media.WorkVersion{}, identity.ErrInvalid
	}
	var out media.WorkVersion
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		create := creationstore.New(tx, s.admissionReferences.Bind(tx))
		_, revision, err := s.creation.LoadProject(ctx, create, wid, project, true)
		if err != nil {
			return err
		}
		origin, err := workflow.CompositionSourceTx(ctx, workflowstore.New(tx), wid, in.GraphID, in.NodeKey)
		if err != nil {
			return err
		}
		if origin.Scope.ProjectID != project {
			return identity.ErrNotFound
		}
		task, err := create.LockTaskWorkSource(ctx, wid, origin.Scope.TaskID)
		if err != nil {
			return err
		}
		if task.ProjectID != project || task.RequestID != origin.Scope.RequestID {
			return identity.ErrConflict
		}
		source := media.VersionSource{WorkScope: media.WorkScope{WorkspaceID: wid, ProjectID: project, RequestID: task.RequestID, TaskID: task.TaskID, TaskKind: task.Kind, VariantKey: task.VariantKey}, CompositionOrigin: media.CompositionOrigin{RunID: origin.Scope.RunID, GraphID: origin.GraphID, NodeKey: origin.Node.Key, InputDigest: origin.Node.InputDigest, SpecDigest: origin.Node.SpecDigest}}
		source.ProductionRange = workProductionRange(origin.Scope.Production)
		store := mediastore.New(tx)
		if _, found, err := store.FindVersionByOrigin(ctx, wid, in.GraphID, in.NodeKey); err != nil {
			return err
		} else if !found {
			if revision != origin.Scope.ProjectRevision {
				return identity.ErrConflict
			}
			switch task.Status {
			case "awaiting_confirmation", "queued", "running":
			default:
				return identity.ErrConflict
			}
			switch origin.Scope.CommandKind {
			case "stage_start":
				if _, err := s.creation.RequireCurrentConfirmationTx(ctx, create, wid, project, origin.Scope.ConfirmationID); err != nil {
					return err
				}
			case "storyboard_production":
				doc, err := s.projectDocument(ctx, tx, wid, project, StoryboardProductionInput{VideoTaskID: task.TaskID, ExpectedRevision: origin.Scope.CommandRevision, ExpectedProjectRevision: strconv.FormatInt(origin.Scope.ProjectRevision, 10)}, true)
				if err != nil {
					return err
				}
				if doc.Digest != origin.Scope.CommandDigest {
					return identity.ErrConflict
				}
			default:
				return identity.ErrConflict
			}
			if err := workspace.RequireUnrestricted(ctx, workspacestore.New(tx), wid); err != nil {
				return err
			}
			if err := s.assets.RequireProjectLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, s.creation)), wid, project, s.now().UTC()); err != nil {
				return err
			}
		}
		out, err = media.PrepareWorkVersionTx(ctx, store, source)
		return err
	})
	if err != nil {
		return media.WorkVersion{}, err
	}
	return out, nil
}
