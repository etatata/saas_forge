package catalog

import (
	assetsperms "dianying.local/backend/internal/assets/permissions"

	"context"
	"dianying.local/backend/internal/catalog/facts"
	"slices"
	"strings"

	"dianying.local/backend/internal/identity"
)

// ContentLicense is an immutable declaration; expiration is always checked at use time.
type ContentLicense = facts.ContentLicense

type ContentDraft = facts.ContentDraft
type ContentVersion = facts.ContentVersion
type ContentDetail = facts.ContentDetail

func normalizeContent(d ContentDraft) (ContentDraft, error) {
	if d.ProductionProfileKey != nil && *d.ProductionProfileKey != StaticProductProfile().Key {
		return d, identity.ErrInvalid
	}
	title, ok := cleanLabels(d.Title)
	if !ok || !slices.Contains([]string{"template", "example", "hot"}, d.Category) || !validUUID(d.SkillID) || !validUUID(d.SkillVersionID) || len(d.AssetFileIDs) > 30 {
		return d, identity.ErrInvalid
	}
	if d.Category == "hot" {
		if d.HotFrom == nil || d.HotUntil == nil || !d.HotUntil.After(*d.HotFrom) {
			return d, identity.ErrInvalid
		}
	} else if d.HotFrom != nil || d.HotUntil != nil {
		return d, identity.ErrInvalid
	}
	for _, id := range d.AssetFileIDs {
		if !validUUID(id) {
			return d, identity.ErrInvalid
		}
	}
	if len(d.License.Purposes) > 10 || len(d.License.EvidenceRef) > 255 {
		return d, identity.ErrInvalid
	}
	d.Title = title
	return d, nil
}

func (s *Service) Content(ctx context.Context, a identity.Session, id string) (ContentDetail, error) {
	var d ContentDetail
	if !validUUID(id) {
		return d, identity.ErrInvalid
	}
	err := s.withAdmin(ctx, a, assetsperms.ContentRead, func(store AdminStore, _ string) error {
		var e error
		d, e = store.ReadContent(ctx, id, false)
		return e
	})
	return d, err
}
func (s *Service) ListContent(ctx context.Context, a identity.Session) ([]ContentDetail, error) {
	out := []ContentDetail{}
	err := s.withAdmin(ctx, a, assetsperms.ContentRead, func(store AdminStore, _ string) error {
		ids, e := store.ReadContentIDs(ctx)
		if e != nil {
			return e
		}
		for _, id := range ids {
			d, e := store.ReadContent(ctx, id, false)
			if e != nil {
				return e
			}
			out = append(out, d)
		}
		return nil
	})
	return out, err
}
func (s *Service) CreateContent(ctx context.Context, a identity.Session, code string, d ContentDraft) (ContentDetail, error) {
	return s.writeContent(ctx, a, "", "", code, d)
}
func (s *Service) SaveContent(ctx context.Context, a identity.Session, id, rev string, d ContentDraft) (ContentDetail, error) {
	if !validUUID(id) || !revisionPattern.MatchString(rev) {
		return ContentDetail{}, identity.ErrInvalid
	}
	return s.writeContent(ctx, a, id, rev, "", d)
}
func (s *Service) writeContent(ctx context.Context, a identity.Session, id, rev, code string, d ContentDraft) (ContentDetail, error) {
	var out ContentDetail
	var err error
	d, err = normalizeContent(d)
	if err != nil {
		return out, err
	}
	if id == "" && !skillCodePattern.MatchString(code) {
		return out, identity.ErrInvalid
	}
	err = s.withAdmin(ctx, a, assetsperms.ContentConfigure, func(store AdminStore, actor string) error {
		var before any
		if id != "" {
			old, e := store.ReadContent(ctx, id, true)
			if e != nil {
				return e
			}
			if old.Revision != rev {
				return identity.ErrConflict
			}
			code = old.Code
			before = old
		} else {
			exists, e := store.ContentCodeExists(ctx, code)
			if e != nil {
				return e
			}
			if exists {
				return ErrCodeTaken
			}
		}
		exists, e := store.SkillVersionPublished(ctx, d.SkillID, d.SkillVersionID)
		if e != nil {
			return e
		}
		if !exists {
			return identity.ErrInvalid
		}
		if d.ProductionProfileKey != nil {
			skill, err := loadVersion(ctx, store, d.SkillID, d.SkillVersionID)
			if err != nil {
				return err
			}
			if !hasProductionProfile(skill.SkillDraft, *d.ProductionProfileKey) {
				return identity.ErrInvalid
			}
		}
		id, e = store.SaveContentDraft(ctx, code, d, actor, s.now())
		if e != nil {
			return e
		}
		out, e = store.ReadContent(ctx, id, false)
		if e != nil {
			return e
		}
		return store.Audit(ctx, actor, id, "content.draft", map[string]any{"before": before, "after": out})
	})
	return out, err
}
func (s *Service) PublishContent(ctx context.Context, a identity.Session, id, rev, versionID, reason string) (ContentDetail, error) {
	var out ContentDetail
	if !validUUID(id) || !validUUID(versionID) || !revisionPattern.MatchString(rev) || strings.TrimSpace(reason) == "" || len(reason) > 500 {
		return out, identity.ErrInvalid
	}
	err := s.withAdmin(ctx, a, assetsperms.ContentPublish, func(store AdminStore, actor string) error {
		// Preserve the previously established independent template publication permission.
		allowed, e := store.HasPermission(ctx, actor, "skill.publish")
		if e != nil {
			return e
		}
		if !allowed {
			return identity.ErrForbidden
		}
		old, e := store.ReadContent(ctx, id, true)
		if e != nil {
			return e
		}
		if old.Revision != rev || old.Latest.ID != versionID || old.Latest.State != "draft" {
			return identity.ErrConflict
		}
		v := old.Latest
		missing := []MissingItem{}
		for _, locale := range s.locales {
			if v.Title[locale] == "" {
				missing = append(missing, MissingItem{Code: "copy_missing", Field: locale + ".title"})
			}
		}
		if !v.License.Valid(s.now(), "marketing") {
			missing = append(missing, MissingItem{Code: "license_invalid", Field: "license"})
		}
		status, e := store.ReadSkillStatusShared(ctx, v.SkillID)
		if e != nil {
			return e
		}
		skill, e := loadVersion(ctx, store, v.SkillID, v.SkillVersionID)
		if e != nil {
			return e
		}
		if status != "active" || skill.State != "published" {
			missing = append(missing, MissingItem{Code: "skill_unavailable", Field: "skillVersionId"})
		}
		if e = lockDependencies(ctx, store, skill.ID); e != nil {
			return e
		}
		deps, e := s.readiness(ctx, store, "bound_skill", skill)
		if e != nil {
			return e
		}
		missing = append(missing, deps...)
		if v.ProductionProfileKey != nil && !hasProductionProfile(skill.SkillDraft, *v.ProductionProfileKey) {
			missing = append(missing, MissingItem{Code: "production_profile_unavailable", Field: "productionProfileKey"})
		}
		for _, file := range v.AssetFileIDs {
			valid, e := store.TemplateAssetUsable(ctx, file)
			if e != nil {
				return e
			}
			if !valid {
				missing = append(missing, MissingItem{Code: "asset_unavailable", Field: file})
			}
		}
		if len(missing) > 0 {
			return &PublishBlockedError{Missing: missing}
		}
		head, e := store.ReadContentHeadVersion(ctx, id)
		if e != nil {
			return e
		}
		if head != v.Version {
			return identity.ErrConflict
		}
		if e = store.PublishContent(ctx, id, versionID, actor, s.now()); e != nil {
			return e
		}
		out, e = store.ReadContent(ctx, id, false)
		if e != nil {
			return e
		}
		return store.Audit(ctx, actor, id, "content.publish", map[string]any{"before": old, "after": out, "reason": reason})
	})
	return out, err
}
func (s *Service) SetContentListing(ctx context.Context, a identity.Session, id, rev string, listed bool, order int, reason string) (ContentDetail, error) {
	var out ContentDetail
	if !validUUID(id) || !revisionPattern.MatchString(rev) || order < -1000000 || order > 1000000 || strings.TrimSpace(reason) == "" || len(reason) > 500 {
		return out, identity.ErrInvalid
	}
	err := s.withAdmin(ctx, a, assetsperms.ContentPublish, func(store AdminStore, actor string) error {
		old, e := store.ReadContent(ctx, id, true)
		if e != nil {
			return e
		}
		if old.Revision != rev {
			return identity.ErrConflict
		}
		if listed && old.PublishedID == nil {
			return identity.ErrConflict
		}
		if e = store.SetContentListing(ctx, id, listed, order, s.now()); e != nil {
			return e
		}
		out, e = store.ReadContent(ctx, id, false)
		if e != nil {
			return e
		}
		return store.Audit(ctx, actor, id, "content.listing", map[string]any{"before": old, "after": out, "reason": reason})
	})
	return out, err
}
