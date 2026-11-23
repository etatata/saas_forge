package apiserver

import (
	"context"
	"errors"
	"time"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/httpapi/admin"
	"dianying.local/backend/internal/identity"
)

func adminDAGRecoveryActions(recovery *application.AdminDAGRecovery) admin.DAGRecoveryActions {
	if recovery == nil {
		return admin.DAGRecoveryActions{}
	}
	return admin.DAGRecoveryActions{
		Read: func(ctx context.Context, session identity.Session, target admin.DAGRecoveryTarget) (any, error) {
			offer, err := recovery.Read(ctx, session, application.DAGRecoveryTarget(target))
			return struct {
				Offer *application.DAGRecoveryOffer `json:"offer"`
			}{Offer: offer}, err
		},
		Recover: func(ctx context.Context, session identity.Session, target admin.DAGRecoveryTarget, in admin.DAGRecoveryCommand) (any, error) {
			out, err := recovery.Recover(ctx, session, application.DAGRecoveryTarget(target), application.DAGRecoveryInput{
				GraphID: in.GraphID, ActionID: in.ActionID, SourceCycle: in.SourceCycle,
			})
			var blocked *assets.LicenseBlockedError
			switch {
			case errors.Is(err, assets.ErrLicenseCheckRequired), errors.As(err, &blocked),
				errors.Is(err, creation.ErrRequestRegionRequired), errors.Is(err, creation.ErrRequestRegionMismatch):
				return nil, identity.ErrConflict
			case errors.Is(err, creation.ErrUnavailable):
				return nil, admin.ErrDAGRecoveryUnavailable
			case err != nil:
				return nil, err
			}
			return struct {
				GraphID     string    `json:"graphId"`
				ActionID    string    `json:"actionId"`
				SourceCycle int64     `json:"sourceCycle,string"`
				TargetCycle int64     `json:"targetCycle,string"`
				CreatedAt   time.Time `json:"createdAt"`
			}{out.GraphID, out.ActionID, out.SourceCycle, out.TargetCycle, out.CreatedAt}, nil
		},
	}
}
