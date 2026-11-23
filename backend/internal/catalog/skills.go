package catalog

import (
	catalogperms "dianying.local/backend/internal/catalog/permissions"

	"context"
	"dianying.local/backend/internal/catalog/facts"
	"encoding/base64"
	"strconv"
	"strings"
	"time"

	"dianying.local/backend/internal/identity"
)

type SkillVersion = facts.SkillVersionRecord

// SkillSummary describes a skill identity. Publication is unpublished (never published),
// published (the latest version is live) or changed (a newer draft awaits publication).
type SkillSummary = facts.SkillSummary

type PageInfo = facts.PageInfo

type SkillPage = facts.SkillPage

type SkillQuery = facts.SkillQuery

type Publication = facts.Publication

type SkillDetail = facts.SkillDetail

type InputView = facts.InputView

type ConfirmationView = facts.ConfirmationView

// LocaleView is the copy merchants see for one enabled locale.
type LocaleView = facts.LocaleView

type Readiness = facts.Readiness

type SkillPreview = facts.SkillPreview

type CapabilityOption = facts.CapabilityOption

type SkillOptions = facts.SkillOptions

func (s *Service) summarize(row facts.SkillSummaryRecord) SkillSummary {
	out := row.Summary
	for _, locale := range append(s.EnabledLocales(), SupportedLocales...) {
		if row.Display[locale].Name != "" {
			out.Name = row.Display[locale].Name
			break
		}
	}
	out.Publication = "unpublished"
	if out.PublishedVersionID != nil {
		out.Publication = "changed"
		if out.PublishedVersion != nil && *out.PublishedVersion == out.LatestVersion {
			out.Publication = "published"
		}
	}
	return out
}
func encodeCursor(at time.Time, id string) *string {
	c := base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(at.UnixMicro(), 10) + ":" + id))
	return &c
}

func decodeCursor(cursor string) (time.Time, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || len(cursor) > 128 {
		return time.Time{}, "", identity.ErrInvalid
	}
	micros, id, ok := strings.Cut(string(raw), ":")
	n, err := strconv.ParseInt(micros, 10, 64)
	if !ok || err != nil || !validUUID(id) {
		return time.Time{}, "", identity.ErrInvalid
	}
	return time.UnixMicro(n).UTC(), id, nil
}

func (s *Service) ListSkills(ctx context.Context, session identity.Session, q SkillQuery) (SkillPage, error) {
	if q.Limit == 0 {
		q.Limit = 20
	}
	search, ok := cleanText(q.Search, 100, false)
	if !ok || q.Limit < 1 || q.Limit > 100 {
		return SkillPage{}, identity.ErrInvalid
	}
	if q.Publication != "" && q.Publication != "unpublished" && q.Publication != "published" && q.Publication != "changed" {
		return SkillPage{}, identity.ErrInvalid
	}
	filter := facts.SkillListFilter{Search: search, Publication: q.Publication, Limit: q.Limit + 1}
	if q.Cursor != "" {
		at, id, err := decodeCursor(q.Cursor)
		if err != nil {
			return SkillPage{}, err
		}
		filter.CursorAt = &at
		filter.CursorID = id
	}
	page := SkillPage{Items: []SkillSummary{}}
	err := s.withAdmin(ctx, session, catalogperms.CatalogRead, func(store AdminStore, _ string) error {
		rows, err := store.ReadSkillSummaries(ctx, filter)
		if err != nil {
			return err
		}
		for _, row := range rows {
			page.Items = append(page.Items, s.summarize(row))
		}
		return nil
	})
	if err != nil {
		return SkillPage{}, err
	}
	if len(page.Items) > q.Limit {
		page.Items = page.Items[:q.Limit]
		tail := page.Items[q.Limit-1]
		page.PageInfo.NextCursor = encodeCursor(tail.UpdatedAt, tail.ID)
	}
	return page, nil
}

func (s *Service) Skill(ctx context.Context, session identity.Session, id string) (SkillDetail, error) {
	if !validUUID(id) {
		return SkillDetail{}, identity.ErrNotFound
	}
	var out SkillDetail
	err := s.withAdmin(ctx, session, catalogperms.CatalogRead, func(store AdminStore, _ string) error {
		var err error
		out, err = s.loadDetail(ctx, store, id)
		return err
	})
	return out, err
}

func (s *Service) SkillOptions(ctx context.Context, session identity.Session) (SkillOptions, error) {
	out := SkillOptions{ProductionProfilePresets: []ProductionProfile{StaticProductProfile()}, EnabledLocales: s.EnabledLocales(), SupportedLocales: append([]string(nil), SupportedLocales...), Workflows: Workflows(), Capabilities: []CapabilityOption{}}
	err := s.withAdmin(ctx, session, catalogperms.CatalogRead, func(store AdminStore, _ string) error {
		var err error
		out.Capabilities, err = store.ReadCapabilityOptions(ctx)
		return err
	})
	return out, err
}

func (s *Service) PreviewSkill(ctx context.Context, session identity.Session, id, versionID string) (SkillPreview, error) {
	if !validUUID(id) || !validUUID(versionID) {
		return SkillPreview{}, identity.ErrNotFound
	}
	var out SkillPreview
	err := s.withAdmin(ctx, session, catalogperms.CatalogRead, func(store AdminStore, _ string) error {
		summary, err := s.loadSummary(ctx, store, id)
		if err != nil {
			return err
		}
		version, err := loadVersion(ctx, store, id, versionID)
		if err != nil {
			return err
		}
		missing, err := s.readiness(ctx, store, summary.Code, version)
		if err != nil {
			return err
		}
		out = SkillPreview{Skill: summary, Version: version, Locales: s.localeViews(version.SkillDraft), Readiness: Readiness{Publishable: len(missing) == 0, Missing: missing}}
		return nil
	})
	return out, err
}

func (s *Service) CreateSkill(ctx context.Context, session identity.Session, code string, draft SkillDraft) (SkillDetail, error) {
	code = strings.TrimSpace(code)
	d, err := normalizeDraft(draft)
	if err != nil || !skillCodePattern.MatchString(code) {
		return SkillDetail{}, identity.ErrInvalid
	}
	var out SkillDetail
	err = s.withAdmin(ctx, session, catalogperms.CatalogConfigure, func(store AdminStore, actor string) error {
		capabilities, err := capabilityIDs(ctx, store, d.Capabilities)
		if err != nil {
			return err
		}
		id, now := identity.NewID(), s.stamp()
		inserted, err := store.InsertSkill(ctx, id, code, actor, now)
		if err != nil {
			return err
		}
		if !inserted {
			return ErrCodeTaken
		}
		versionID, err := insertVersion(ctx, store, id, 1, d, capabilities, actor, now)
		if err != nil {
			return err
		}
		if err := store.Audit(ctx, actor, id, "catalog_skill_created", map[string]any{"code": code, "version": 1, "versionId": versionID}); err != nil {
			return err
		}
		out, err = s.loadDetail(ctx, store, id)
		return err
	})
	return out, err
}

// SaveSkillDraft appends a new draft version; existing versions are never edited.
func (s *Service) SaveSkillDraft(ctx context.Context, session identity.Session, id, expectedRevision string, draft SkillDraft) (SkillDetail, error) {
	revision, ok := parseRevision(expectedRevision)
	d, err := normalizeDraft(draft)
	if err != nil || !ok {
		return SkillDetail{}, identity.ErrInvalid
	}
	if !validUUID(id) {
		return SkillDetail{}, identity.ErrNotFound
	}
	var out SkillDetail
	err = s.withAdmin(ctx, session, catalogperms.CatalogConfigure, func(store AdminStore, actor string) error {
		current, err := lockSkill(ctx, store, id)
		if err != nil {
			return err
		}
		if current.Revision != revision {
			return identity.ErrConflict
		}
		capabilities, err := capabilityIDs(ctx, store, d.Capabilities)
		if err != nil {
			return err
		}
		now, next := s.stamp(), current.Latest+1
		versionID, err := insertVersion(ctx, store, id, next, d, capabilities, actor, now)
		if err != nil {
			return err
		}
		if err := store.AdvanceSkillDraft(ctx, id, next, now); err != nil {
			return err
		}
		if err := store.Audit(ctx, actor, id, "catalog_skill_draft_saved", map[string]any{"code": current.Code, "version": next, "versionId": versionID}); err != nil {
			return err
		}
		out, err = s.loadDetail(ctx, store, id)
		return err
	})
	return out, err
}

// PublishSkill publishes the latest draft version once every requirement is met. The
// expected revision guards against overwriting a concurrent edit or publication.
func (s *Service) PublishSkill(ctx context.Context, session identity.Session, id, expectedRevision, versionID string) (SkillDetail, error) {
	revision, ok := parseRevision(expectedRevision)
	if !ok {
		return SkillDetail{}, identity.ErrInvalid
	}
	if !validUUID(id) || !validUUID(versionID) {
		return SkillDetail{}, identity.ErrNotFound
	}
	var out SkillDetail
	err := s.withAdmin(ctx, session, catalogperms.SkillPublish, func(store AdminStore, actor string) error {
		current, err := lockSkill(ctx, store, id)
		if err != nil {
			return err
		}
		if current.Revision != revision {
			return identity.ErrConflict
		}
		version, err := loadVersion(ctx, store, id, versionID)
		if err != nil {
			return err
		}
		if version.Version != current.Latest || version.State != "draft" {
			return identity.ErrConflict
		}
		if err := lockDependencies(ctx, store, version.ID); err != nil {
			return err
		}
		missing, err := s.readiness(ctx, store, current.Code, version)
		if err != nil {
			return err
		}
		if len(missing) > 0 {
			return &PublishBlockedError{Missing: missing}
		}
		now := s.stamp()
		if err := store.PublishSkillVersion(ctx, version.ID, actor, now); err != nil {
			return err
		}
		if err := store.AdvanceSkillPublication(ctx, id, version.ID, now); err != nil {
			return err
		}
		fromID, fromVersion := current.PublishedID, current.PublishedVersion
		if err := store.AppendSkillPublication(ctx, identity.NewID(), id, fromID, fromVersion, version.ID, version.Version, actor, now); err != nil {
			return err
		}
		if err := store.Audit(ctx, actor, id, "catalog_skill_published", map[string]any{"code": current.Code, "fromVersion": fromVersion, "toVersion": version.Version, "versionId": version.ID}); err != nil {
			return err
		}
		out, err = s.loadDetail(ctx, store, id)
		return err
	})
	return out, err
}

func (s *Service) stamp() time.Time { return s.now().UTC().Truncate(time.Microsecond) }

func parseRevision(value string) (int64, bool) {
	if !revisionPattern.MatchString(value) {
		return 0, false
	}
	n, err := strconv.ParseInt(value, 10, 64)
	return n, err == nil
}

func lockSkill(ctx context.Context, store AdminStore, id string) (facts.SkillState, error) {
	return store.LockSkill(ctx, id)
}
func lockDependencies(ctx context.Context, store AdminStore, id string) error {
	return store.LockDependencies(ctx, id)
}
func capabilityIDs(ctx context.Context, store AdminStore, codes []string) ([]string, error) {
	ids := make([]string, len(codes))
	if len(codes) == 0 {
		return ids, nil
	}
	found, err := store.ReadCapabilityIDs(ctx, codes)
	if err != nil {
		return nil, err
	}
	for i, code := range codes {
		if found[code] == "" {
			return nil, identity.ErrInvalid
		}
		ids[i] = found[code]
	}
	return ids, nil
}
func insertVersion(ctx context.Context, store AdminStore, skill string, version int, d SkillDraft, capabilities []string, actor string, at time.Time) (string, error) {
	id := identity.NewID()
	err := store.InsertSkillVersion(ctx, id, skill, version, d, capabilities, actor, at)
	return id, err
}
func loadVersion(ctx context.Context, store AdminStore, skill, version string) (SkillVersion, error) {
	return store.ReadSkillVersion(ctx, skill, version)
}
func (s *Service) loadSummary(ctx context.Context, store AdminStore, id string) (SkillSummary, error) {
	row, err := store.ReadSkillSummary(ctx, id)
	if err != nil {
		return SkillSummary{}, err
	}
	return s.summarize(row), nil
}
func (s *Service) loadDetail(ctx context.Context, store AdminStore, id string) (SkillDetail, error) {
	summary, err := s.loadSummary(ctx, store, id)
	if err != nil {
		return SkillDetail{}, err
	}
	out := SkillDetail{Skill: summary, Publications: []Publication{}}
	if out.Latest, err = store.ReadSkillVersion(ctx, id, summary.LatestVersionID); err != nil {
		return SkillDetail{}, err
	}
	if summary.PublishedVersionID != nil {
		v, err := store.ReadSkillVersion(ctx, id, *summary.PublishedVersionID)
		if err != nil {
			return SkillDetail{}, err
		}
		out.Published = &v
	}
	out.Publications, err = store.ReadPublications(ctx, id)
	if err != nil {
		return SkillDetail{}, err
	}
	return out, nil
}

func (s *Service) localeViews(d SkillDraft) []LocaleView {
	out := []LocaleView{}
	for _, locale := range s.locales {
		view := LocaleView{Locale: locale, Name: d.Display[locale].Name, Description: d.Display[locale].Description, Inputs: []InputView{}, Confirmations: []ConfirmationView{}}
		for _, input := range d.Inputs {
			view.Inputs = append(view.Inputs, InputView{Key: input.Key, Kind: input.Kind, Required: input.Required, Label: input.Labels[locale]})
		}
		for _, node := range d.Confirmations {
			view.Confirmations = append(view.Confirmations, ConfirmationView{Key: node.Key, Label: node.Labels[locale]})
		}
		out = append(out, view)
	}
	return out
}
