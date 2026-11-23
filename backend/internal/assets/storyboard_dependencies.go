package assets

import (
	"context"
	"dianying.local/backend/internal/identity"
	"time"
)

// StoryboardReference holds a precise character version or file version. The
// adapter shares the project's existing authorized transaction.
type StoryboardReference struct {
	Kind, ID, VersionID string
	Voice               bool
}
type StoryboardCharacterStore interface {
	StoryboardCharacterFiles(context.Context, string, string, string) (string, *string, error)
}

func (s *Service) RegisterStoryboardDependencies(ctx context.Context, store Store, session identity.Session, wid, project, region string, refs []StoryboardReference, confirm bool) error {
	return s.registerStoryboardDependencies(ctx, store, session.UserID, wid, project, region, refs, confirm, "project.storyboard_dependencies")
}

// RegisterGeneratedStoryboardDependencies records the accepted request's
// initiator and exact generated references in an already authorized worker tx.
// It does not fabricate a browser session or confirm licenses for the merchant.
func (s *Service) RegisterGeneratedStoryboardDependencies(ctx context.Context, store Store, initiator, wid, project, region string, refs []StoryboardReference) error {
	if !objectKey.MatchString(initiator) {
		return identity.ErrInvalid
	}
	return s.registerStoryboardDependencies(ctx, store, initiator, wid, project, region, refs, false, "project.generated_storyboard_dependencies")
}
func (s *Service) registerStoryboardDependencies(ctx context.Context, store Store, initiator, wid, project, region string, refs []StoryboardReference, confirm bool, action string) error {
	if !objectKey.MatchString(project) || !licenseRegion.MatchString(region) {
		return identity.ErrInvalid
	}
	_, err := s.projectRevision(ctx, store, wid, project, false)
	if err != nil {
		return err
	}
	requirements, err := referenceLicenseRequirements(ctx, store, wid, region, refs)
	if err != nil {
		return err
	}

	if len(requirements) > 0 {
		var items []LicenseItem
		passed := true
		var e error
		if confirm {
			items, passed, e = evaluateRequirements(ctx, store, wid, requirements, s.now())
		}
		if e != nil {
			return e
		}
		if !passed {
			return &LicenseBlockedError{Items: items}
		}
	}
	if err = store.ReplaceStoryboardRequirements(ctx, wid, project, requirements, initiator, s.now().UTC()); err != nil {
		return err
	}
	if _, err = store.AppendAudit(ctx, identity.NewID(), initiator, wid, project, action); err != nil {
		return err
	}
	if confirm {
		return s.RequireProjectLicenses(ctx, store, wid, project, s.now())
	}
	return nil
}

// RequireReferenceLicenses only evaluates exact frozen references. It never
// changes the current project's dependency projection or writes audit facts.
func RequireReferenceLicenses(ctx context.Context, store Store, wid, region string, refs []StoryboardReference, at time.Time) error {
	if store == nil || !objectKey.MatchString(wid) || !licenseRegion.MatchString(region) {
		return identity.ErrInvalid
	}
	requirements, err := referenceLicenseRequirements(ctx, store, wid, region, refs)
	if err != nil {
		return err
	}
	items, passed, err := evaluateRequirements(ctx, store, wid, requirements, at)
	if err != nil {
		return err
	}
	if !passed {
		return &LicenseBlockedError{Items: items}
	}
	return nil
}

// RequireRecordedPreviewLicense is used after authorizing a published private
// output and its request. A generated output with no license of its own can
// be reviewed there. Any recorded license or derivation still applies.
func RequireRecordedPreviewLicense(ctx context.Context, store Store, wid, version, region string, at time.Time) error {
	item, err := evaluateLicense(ctx, store, wid, "file", version, "marketing", region, at)
	if err != nil {
		return err
	}
	if item.Result == "valid" || item.Result == "missing" && len(item.Via) == 0 {
		return nil
	}
	return &LicenseBlockedError{Items: []LicenseItem{item}}
}
func referenceLicenseRequirements(ctx context.Context, store Store, wid, region string, refs []StoryboardReference) ([]LicenseRequirement, error) {
	requirements := []LicenseRequirement{}
	seen := map[string]bool{}
	add := func(kind, id string) {
		key := kind + ":" + id
		if !seen[key] {
			seen[key] = true
			requirements = append(requirements, LicenseRequirement{SubjectType: kind, SubjectID: id, Purpose: "marketing", Region: region})
		}
	}
	for _, ref := range refs {
		if !objectKey.MatchString(ref.ID) {
			return nil, identity.ErrInvalid
		}
		switch ref.Kind {
		case "character":
			versions, ok := store.(StoryboardCharacterStore)
			if !ok {
				return nil, ErrUnavailable
			}
			image, voice, e := versions.StoryboardCharacterFiles(ctx, wid, ref.ID, ref.VersionID)
			if e != nil {
				return nil, e
			}
			if ref.Voice && voice == nil {
				return nil, identity.ErrInvalid
			}
			add("character", ref.ID)
			add("file", image)
			if voice != nil {
				add("voice", ref.ID)
				add("file", *voice)
			}
		case "product", "store", "brand":
			if !objectKey.MatchString(ref.VersionID) {
				return nil, identity.ErrInvalid
			}
			profile, e := store.LoadProfile(ctx, wid, ref.ID)
			if e != nil {
				return nil, e
			}
			if profile.Kind != ref.Kind {
				return nil, identity.ErrNotFound
			}
			version, e := store.LoadProfileVersion(ctx, wid, ref.ID, ref.VersionID)
			if e != nil {
				return nil, e
			}
			for _, file := range version.Files {
				add("file", file.FileVersionID)
			}
		case "file":
			add("file", ref.ID)
		default:
			return nil, identity.ErrInvalid
		}
	}
	return requirements, nil
}
