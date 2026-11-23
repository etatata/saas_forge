package catalog

import (
	"context"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
	"errors"
	"testing"
	"time"
)

type merchantMemory struct {
	sourceMissing     bool
	usable            bool
	source            facts.TemplateSource
	actions           []ExploreAction
	favorites         map[string]bool
	skills            []SkillResult
	current, previous facts.PublishedSkillRecord
	appendErr         error
}

func (m *merchantMemory) TemplateUsable(context.Context, string) (bool, error) { return m.usable, nil }
func (m *merchantMemory) AddTemplateFavorite(_ context.Context, wid, user, id string, _ time.Time) error {
	m.favorites[wid+":"+user+":"+id] = true
	return nil
}
func (m *merchantMemory) ReadTemplateSource(context.Context, string) (facts.TemplateSource, bool, error) {
	return m.source, !m.sourceMissing, nil
}
func (m *merchantMemory) AppendExploreAction(_ context.Context, id, wid, user, template string, source facts.TemplateSource, action string, at time.Time) error {
	if m.appendErr != nil {
		return m.appendErr
	}
	m.actions = append(m.actions, ExploreAction{ID: id, TemplateID: template, SourceVersionID: source.VersionID, AppliedSkillVersionID: source.SkillVersionID, Action: action, CreatedAt: at})
	return nil
}
func (m *merchantMemory) ReadExplore(_ context.Context, wid, user, category, query string) ([]ExploreItem, error) {
	if query != "商品" || category != "template" {
		return nil, identity.ErrInvalid
	}
	return []ExploreItem{{TemplateID: "template", Category: "template", Available: m.usable}}, nil
}
func (m *merchantMemory) ReadTemplateFavorites(context.Context, string, string) ([]ExploreItem, error) {
	return []ExploreItem{}, nil
}
func (m *merchantMemory) SkillPublished(context.Context, string) (bool, error) { return m.usable, nil }
func (m *merchantMemory) AddSkillFavorite(_ context.Context, wid, user, id string, _ time.Time) error {
	m.favorites[wid+":"+user+":"+id] = true
	return nil
}
func (m *merchantMemory) ReadSkillSearch(_ context.Context, wid, user, query string) ([]SkillResult, error) {
	if query != "营销" {
		return nil, identity.ErrInvalid
	}
	return append([]SkillResult(nil), m.skills...), nil
}
func (m *merchantMemory) ReadMerchantSkill(_ context.Context, id string, exact bool) (facts.PublishedSkillRecord, error) {
	if exact && id == m.previous.VersionID {
		return m.previous, nil
	}
	if !exact && id == m.current.SkillID {
		return m.current, nil
	}
	return facts.PublishedSkillRecord{}, identity.ErrNotFound
}
func merchantDomain(m *merchantMemory, at time.Time) *Service {
	return &Service{now: func() time.Time { return at }, locales: []string{"zh-CN"}, merchant: func(ctx context.Context, session identity.Session, wid string, fn func(facts.MerchantStore) error) error {
		if session.UserID != "merchant" || wid != "workspace" {
			return identity.ErrForbidden
		}
		return fn(m)
	}}
}
func TestTemplateDomainPreservesNonGeneratingActionsAndRejectsUnavailable(t *testing.T) {
	ctx := context.Background()
	session := identity.Session{UserID: "merchant"}
	at := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)
	m := &merchantMemory{source: facts.TemplateSource{VersionID: "template-v3", SkillVersionID: "skill-v1"}, favorites: map[string]bool{}}
	svc := merchantDomain(m, at)
	if err := svc.FavoriteTemplate(ctx, session, "workspace", "template"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("unavailable favorite: %v", err)
	}
	if _, err := svc.UseTemplate(ctx, session, "workspace", "template", "template"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("unavailable use: %v", err)
	}
	if len(m.actions) != 0 || len(m.favorites) != 0 {
		t.Fatal("unavailable template changed state")
	}
	m.usable = true
	if err := svc.FavoriteTemplate(ctx, session, "workspace", "template"); err != nil {
		t.Fatal(err)
	}
	if !m.favorites["workspace:merchant:template"] {
		t.Fatal("favorite lost merchant/workspace scope")
	}
	for _, action := range []string{"template", "reference"} {
		got, err := svc.UseTemplate(ctx, session, "workspace", "template", action)
		if err != nil || got.Generates || got.Action != action || got.SourceVersionID != "template-v3" || got.AppliedSkillVersionID != "skill-v1" {
			t.Fatalf("non-generating source: %#v %v", got, err)
		}
	}
	if len(m.actions) != 2 || m.actions[0].Action != "template" || m.actions[1].Action != "reference" || !m.actions[0].CreatedAt.Equal(at) || m.actions[0].ID == m.actions[1].ID {
		t.Fatalf("action persistence: %+v", m.actions)
	}
	m.sourceMissing = true
	if _, err := svc.UseTemplate(ctx, session, "workspace", "template", "template"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("lost source after availability check: %v", err)
	}
	if len(m.actions) != 2 {
		t.Fatal("missing source recorded an action")
	}
	m.sourceMissing = false
	m.appendErr = errors.New("action persistence unavailable")
	got, err := svc.UseTemplate(ctx, session, "workspace", "template", "template")
	if !errors.Is(err, m.appendErr) || got.TemplateID != "" || len(m.actions) != 2 {
		t.Fatalf("failed write returned success: %+v %v", got, err)
	}
}
func TestMerchantDomainValidatesInputAndKeepsAuthorizationErrors(t *testing.T) {
	ctx := context.Background()
	session := identity.Session{UserID: "merchant"}
	m := &merchantMemory{usable: true, favorites: map[string]bool{}, skills: []SkillResult{{ID: "known", Workflow: "marketing_video"}, {ID: "unknown", Workflow: "future_workflow", Available: true}}}
	svc := merchantDomain(m, time.Now())
	if _, err := svc.UseTemplate(ctx, session, "workspace", "template", "generate"); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("invalid action: %v", err)
	}
	if _, err := svc.ListExplore(ctx, session, "workspace", "invalid", ""); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("invalid category: %v", err)
	}
	list, err := svc.ListExplore(ctx, session, "workspace", "template", "  商品  ")
	if err != nil || len(list) != 1 || !list[0].Available {
		t.Fatalf("explore normalization: %+v %v", list, err)
	}
	skills, err := svc.SearchSkills(ctx, session, "workspace", "  营销  ")
	if err != nil || len(skills) != 2 || !skills[0].Available || skills[1].Available {
		t.Fatalf("workflow availability: %+v %v", skills, err)
	}
	for _, wid := range []string{"other-workspace", ""} {
		if err := svc.FavoriteSkill(ctx, session, wid, "skill"); !errors.Is(err, identity.ErrForbidden) {
			t.Fatalf("workspace authorization: %v", err)
		}
	}
	if len(m.favorites) != 0 || len(m.actions) != 0 {
		t.Fatal("invalid or unauthorized action changed state")
	}
	m.usable = false
	if err := svc.FavoriteSkill(ctx, session, "workspace", "skill"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("unpublished skill favorite: %v", err)
	}
	var absent *Service
	if _, err := absent.SearchSkills(ctx, session, "workspace", ""); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("missing assembly: %v", err)
	}
}
func TestMerchantPublishedSkillKeepsExactVersionAndEnabledLocaleCopy(t *testing.T) {
	ctx := context.Background()
	session := identity.Session{UserID: "merchant"}
	workflow := "marketing_video"
	skillID := "11111111-1111-1111-1111-111111111111"
	oldID := "22222222-2222-2222-2222-222222222222"
	newID := "33333333-3333-3333-3333-333333333333"
	draft := SkillDraft{Workflow: &workflow, Capabilities: []string{"video.image_to_video"}, Display: map[string]SkillDisplay{"zh-CN": {Name: "旧标题"}, "en": {Name: "Old title"}}, Inputs: []SkillInput{{Key: "prompt", Kind: "text", Required: true, Labels: map[string]string{"zh-CN": "输入"}}}, Confirmations: []SkillConfirmation{{Key: "script", Labels: map[string]string{"zh-CN": "确认"}}}}
	at := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)
	m := &merchantMemory{previous: facts.PublishedSkillRecord{SkillID: skillID, VersionID: oldID, Version: 1, Code: "marketing", Draft: draft, PublishedAt: at}, current: facts.PublishedSkillRecord{SkillID: skillID, VersionID: newID, Version: 2, Code: "marketing", Draft: SkillDraft{Display: map[string]SkillDisplay{"zh-CN": {Name: "新标题"}}}, PublishedAt: at}}
	svc := merchantDomain(m, at)
	current, err := svc.PublishedSkill(ctx, session, "workspace", skillID)
	if err != nil || current.VersionID != newID || current.Version != 2 || current.Locales[0].Name != "新标题" {
		t.Fatalf("current version: %+v %v", current, err)
	}
	old, err := svc.PublishedSkillVersion(ctx, session, "workspace", oldID)
	if err != nil || old.VersionID != oldID || old.Version != 1 || old.Workflow != "marketing_video" || len(old.Locales) != 1 || old.Locales[0].Name != "旧标题" || old.Locales[0].Inputs[0].Label != "输入" || old.Locales[0].Confirmations[0].Label != "确认" || !old.PublishedAt.Equal(at) {
		t.Fatalf("recorded version: %+v %v", old, err)
	}
	if _, err := svc.PublishedSkill(ctx, session, "workspace", "invalid"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("invalid id: %v", err)
	}
	if _, err := svc.PublishedSkillVersion(ctx, session, "other-workspace", oldID); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("published read authorization: %v", err)
	}
}
