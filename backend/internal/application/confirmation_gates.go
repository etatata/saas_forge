package application

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/assets"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

// confirmationGatesTx reads current facts inside the original authorized
// transaction. Project/workspace/account locks are already held; it takes no new
// project or wallet lock, and does not execute external work.
func (s *Service) confirmationGatesTx(ctx context.Context, tx *sql.Tx, session identity.Session, wid, project string, intent creation.StageIntent) (string, error) {
	if err := s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid); err != nil {
		return "", err
	}
	if err := workspace.RequireUnrestricted(ctx, workspacestore.New(tx), wid); err != nil {
		if errors.Is(err, workspace.ErrWorkspaceRestricted) {
			return "WORKSPACE_RESTRICTED", err
		}
		return "", err
	}
	if err := s.assets.RequireProjectLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, s.creation)), wid, project, s.now().UTC()); err != nil {
		var blocked *assets.LicenseBlockedError
		if errors.Is(err, identity.ErrForbidden) || errors.Is(err, assets.ErrLicenseCheckRequired) || errors.As(err, &blocked) {
			return "LICENSE_BLOCKED", err
		}
		return "", err
	}
	if intent.ConfirmationID != "" {
		source, err := s.requestPolicySourceTx(ctx, tx, creation.RequestExecutionIdentity{WorkspaceID: wid, ProjectID: project, TaskID: intent.VideoTaskID, RequestID: intent.RequestID, WorkflowType: intent.WorkflowType}, false)
		if err != nil {
			var blocked *assets.LicenseBlockedError
			if errors.Is(err, creation.ErrRequestRegionRequired) || errors.As(err, &blocked) {
				return "LICENSE_BLOCKED", err
			}
			return "", err
		}
		if source.SamplePolicy != "" {
			configured, err := catalogreadmodel.New(tx).ReadMarketingPlanVersion(ctx, *source.SkillVersionID)
			if err != nil {
				return "", err
			}
			if configured.Plan == nil {
				return "", creation.ErrUnavailable
			}
			if err := s.requireSampleQuoteReady(source.SamplePolicy, *configured.Plan); err != nil {
				return "", err
			}
		}
	}
	err := requireWorkspaceConfirmationRole(ctx, tx, session.UserID, wid)
	if errors.Is(err, identity.ErrForbidden) {
		return "CONFIRMATION_FORBIDDEN", err
	}
	return "", err
}

func requireWorkspaceConfirmationRole(ctx context.Context, tx *sql.Tx, actor, wid string) error {
	_, role, err := workspace.NameAndRole(ctx, workspacestore.New(tx), actor, wid, false)
	if err != nil {
		return err
	}
	if role != "owner" && role != "admin" && role != "member" {
		return identity.ErrForbidden
	}
	return nil
}
