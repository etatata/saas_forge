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

// Alignment previews may read current licenses, but must not update dependency
// projections or audit facts before the user's explicit adoption.
func StoryboardAlignmentAccess(create *creation.Service, now func() time.Time) func(context.Context, *sql.Tx, identity.Session, string, string, creation.StoryboardContent) error {
	if now == nil {
		now = time.Now
	}
	return func(ctx context.Context, tx *sql.Tx, _ identity.Session, wid, _ string, c creation.StoryboardContent) error {
		return assets.RequireReferenceLicenses(ctx, assetmerchant.New(tx, creationstore.Projects(tx, create)), wid, c.LicenseRegion, storyboardLicenseReferences(c), now().UTC())
	}
}

func StoryboardDependencies(asset *assets.Service, create *creation.Service) func(context.Context, *sql.Tx, identity.Session, string, string, creation.StoryboardContent, bool) error {
	return func(ctx context.Context, tx *sql.Tx, session identity.Session, wid, project string, c creation.StoryboardContent, confirm bool) error {
		if asset == nil {
			return creation.ErrUnavailable
		}
		refs := storyboardLicenseReferences(c)
		return asset.RegisterStoryboardDependencies(ctx, assetmerchant.New(tx, creationstore.Projects(tx, create)), session, wid, project, c.LicenseRegion, refs, confirm)
	}
}

func storyboardLicenseReferences(c creation.StoryboardContent) []assets.StoryboardReference {
	voices := map[string]bool{}
	for _, shot := range c.Shots {
		if shot.VoiceCharacterID != nil {
			voices[*shot.VoiceCharacterID] = true
		}
	}
	refs := []assets.StoryboardReference{}
	for _, r := range c.Characters {
		refs = append(refs, assets.StoryboardReference{Kind: "character", ID: r.ID, VersionID: r.VersionID, Voice: voices[r.ID]})
	}
	for _, shot := range c.Shots {
		if shot.KeyframeVersionID != nil {
			refs = append(refs, assets.StoryboardReference{Kind: "file", ID: *shot.KeyframeVersionID})
		}
	}
	for _, track := range c.AudioTracks {
		refs = append(refs, assets.StoryboardReference{Kind: "file", ID: track.FileVersionID})
	}
	return refs
}
