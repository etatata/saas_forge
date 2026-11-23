package application

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/assets"
	assetmerchant "dianying.local/backend/internal/assets/store/merchant"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"time"
)

func requireRequestReferenceLicenses(ctx context.Context, tx *sql.Tx, create *creation.Service, wid string, input creation.InputContent, at time.Time) error {
	refs := []assets.StoryboardReference{}
	for _, attachment := range input.Attachments {
		if attachment.FileVersionID == nil {
			return identity.ErrNotFound
		}
		refs = append(refs, assets.StoryboardReference{Kind: "file", ID: *attachment.FileVersionID})
	}
	for _, mention := range input.Mentions {
		refs = append(refs, assets.StoryboardReference{Kind: mention.Kind, ID: mention.ID, VersionID: mention.VersionID})
	}
	if len(refs) == 0 {
		return nil
	}
	if input.LicenseRegion == nil || !creation.ValidLicenseRegion(*input.LicenseRegion) {
		return creation.ErrRequestRegionRequired
	}
	return assets.RequireReferenceLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, create)), wid, *input.LicenseRegion, refs, at)
}
func (s *Service) requestPolicySourceTx(ctx context.Context, tx *sql.Tx, in creation.RequestExecutionIdentity, continuing bool) (creation.InputContent, error) {
	return requestPolicySourceTx(ctx, tx, s.creation, s.now, in, continuing)
}
func requestPolicySourceTx(ctx context.Context, tx *sql.Tx, create *creation.Service, now func() time.Time, in creation.RequestExecutionIdentity, continuing bool) (creation.InputContent, error) {
	source, err := create.RequestSourceForPolicyTx(ctx, creationstore.New(tx, creationstore.References{}), in)
	if err != nil {
		return creation.InputContent{}, err
	}
	if err = requireProductionProfileSource(ctx, tx, source, continuing); err != nil {
		return creation.InputContent{}, err
	}
	if err = requireRequestReferenceLicenses(ctx, tx, create, in.WorkspaceID, source, now().UTC()); err != nil {
		return creation.InputContent{}, err
	}
	return source, nil
}
func requireFrozenStoryboardLicenses(ctx context.Context, tx *sql.Tx, create *creation.Service, wid string, source creation.InputContent, doc creation.StoryboardDocument, at time.Time) error {
	if doc.WorkspaceID != wid {
		return identity.ErrNotFound
	}
	digest, err := creation.ValidateStoryboardContent(doc.Content)
	if err != nil || digest != doc.Digest {
		return identity.ErrConflict
	}
	if source.LicenseRegion != nil && *source.LicenseRegion != doc.Content.LicenseRegion {
		return creation.ErrRequestRegionMismatch
	}
	return assets.RequireReferenceLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, create)), wid, doc.Content.LicenseRegion, storyboardLicenseReferences(doc.Content), at)
}
