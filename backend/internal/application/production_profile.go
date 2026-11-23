package application

import (
	"context"
	"database/sql"

	"dianying.local/backend/internal/catalog"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
)

func requireProductionProfileSource(ctx context.Context, tx *sql.Tx, input creation.InputContent, continuing bool) error {
	source := input.ProductionProfile
	if source == nil {
		return nil
	}
	version, status, found, err := catalogreadmodel.New(tx).ReadPublishedSkillControl(ctx, source.SkillVersionID)
	if err != nil {
		return err
	}
	if !found {
		return kernel.ErrForbidden
	}
	return catalog.ValidateProductionProfileUse(version, status, source.Profile.Key, source.Digest, continuing)
}
