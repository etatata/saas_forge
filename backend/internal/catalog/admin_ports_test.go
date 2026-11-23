package catalog

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
)

const memorySkillID = "11111111-1111-1111-1111-111111111111"
const memoryVersionID = "22222222-2222-2222-2222-222222222222"
const memoryContentID = "33333333-3333-3333-3333-333333333333"
const memoryContentVersionID = "44444444-4444-4444-4444-444444444444"

// 本夹具只实现技能及内容发布所需端口。事务入口复制实际写入状态，失败时回滚；
// 未用到的记录/列表端口不替代 PostgreSQL 适配器回归。
type adminMemory struct {
	contentHeadOverride int
	AdminStore
	state                          facts.SkillState
	versions                       map[string]SkillVersion
	dependencies                   []facts.CapabilityDependency
	publications                   []Publication
	auditErr                       error
	content                        ContentDetail
	allowSkillPublish, assetUsable bool
}

func (m *adminMemory) LockSkill(_ context.Context, id string) (facts.SkillState, error) {
	if id != memorySkillID {
		return facts.SkillState{}, identity.ErrNotFound
	}
	return m.state, nil
}
func (m *adminMemory) ReadSkillVersion(_ context.Context, id, version string) (SkillVersion, error) {
	v, ok := m.versions[version]
	if !ok || v.SkillID != id {
		return SkillVersion{}, identity.ErrNotFound
	}
	return v, nil
}
func (m *adminMemory) LockDependencies(context.Context, string) error { return nil }
func (m *adminMemory) ReadCapabilityDependencies(context.Context, string) ([]facts.CapabilityDependency, error) {
	return m.dependencies, nil
}
func (m *adminMemory) ReadCapabilityIDs(context.Context, []string) (map[string]string, error) {
	return map[string]string{"video.image_to_video": "capability"}, nil
}
func (m *adminMemory) InsertSkillVersion(_ context.Context, id, skill string, version int, d SkillDraft, _ []string, actor string, at time.Time) error {
	m.versions[id] = SkillVersion{ID: id, SkillID: skill, Version: version, State: "draft", SkillDraft: d, CreatedBy: actor, CreatedAt: at}
	return nil
}
func (m *adminMemory) AdvanceSkillDraft(_ context.Context, _ string, next int, _ time.Time) error {
	m.state.Latest = next
	m.state.Revision++
	return nil
}
func (m *adminMemory) PublishSkillVersion(_ context.Context, id, actor string, at time.Time) error {
	v := m.versions[id]
	v.State = "published"
	v.PublishedBy = &actor
	v.PublishedAt = &at
	m.versions[id] = v
	return nil
}
func (m *adminMemory) AdvanceSkillPublication(_ context.Context, _, id string, _ time.Time) error {
	v := m.versions[id]
	m.state.PublishedID = &id
	m.state.PublishedVersion = &v.Version
	m.state.Revision++
	return nil
}
func (m *adminMemory) AppendSkillPublication(_ context.Context, event, skill string, from *string, fromVersion *int, to string, toVersion int, actor string, at time.Time) error {
	m.publications = append(m.publications, Publication{ID: event, FromVersionID: from, FromVersion: fromVersion, ToVersionID: to, ToVersion: toVersion, PublishedBy: actor, PublishedAt: at})
	return nil
}
func (m *adminMemory) Audit(context.Context, string, string, string, map[string]any) error {
	return m.auditErr
}
func (m *adminMemory) ReadSkillSummary(_ context.Context, id string) (facts.SkillSummaryRecord, error) {
	if id != memorySkillID {
		return facts.SkillSummaryRecord{}, identity.ErrNotFound
	}
	var latest SkillVersion
	for _, v := range m.versions {
		if v.Version == m.state.Latest {
			latest = v
		}
	}
	return facts.SkillSummaryRecord{Summary: SkillSummary{ID: id, Code: m.state.Code, Status: m.state.Status, Revision: strconv.FormatInt(m.state.Revision, 10), LatestVersion: m.state.Latest, LatestVersionID: latest.ID, Workflow: latest.Workflow, PublishedVersionID: m.state.PublishedID, PublishedVersion: m.state.PublishedVersion}, Display: latest.Display}, nil
}
func (m *adminMemory) ReadPublications(context.Context, string) ([]Publication, error) {
	return append([]Publication{}, m.publications...), nil
}
func (m *adminMemory) ReadContent(_ context.Context, id string, _ bool) (ContentDetail, error) {
	if id != m.content.ID {
		return ContentDetail{}, identity.ErrNotFound
	}
	return m.content, nil
}
func (m *adminMemory) ReadContentHeadVersion(context.Context, string) (int, error) {
	if m.contentHeadOverride != 0 {
		return m.contentHeadOverride, nil
	}
	return m.content.Latest.Version, nil
}
func (m *adminMemory) HasPermission(context.Context, string, string) (bool, error) {
	return m.allowSkillPublish, nil
}
func (m *adminMemory) ReadSkillStatusShared(context.Context, string) (string, error) {
	return m.state.Status, nil
}
func (m *adminMemory) TemplateAssetUsable(context.Context, string) (bool, error) {
	return m.assetUsable, nil
}
func (m *adminMemory) PublishContent(_ context.Context, _, version, actor string, at time.Time) error {
	m.content.Latest.State = "published"
	m.content.PublishedID = &version
	m.content.Revision = "4"
	return nil
}
func adminDomain(m *adminMemory, at time.Time) *Service {
	return &Service{now: func() time.Time { return at }, locales: []string{"zh-CN"}, admin: func(ctx context.Context, session identity.Session, permission string, fn func(AdminStore, string) error) error {
		if session.UserID != "admin" {
			return identity.ErrForbidden
		}
		state, content := m.state, m.content
		versions := map[string]SkillVersion{}
		for k, v := range m.versions {
			versions[k] = v
		}
		publications := append([]Publication{}, m.publications...)
		err := fn(m, "actual-admin")
		if err != nil {
			m.state = state
			m.content = content
			m.versions = versions
			m.publications = publications
		}
		return err
	}}
}
func newAdminMemory() *adminMemory {
	return &adminMemory{state: facts.SkillState{Code: "marketing_video", Status: "active", Revision: 7, Latest: 3}, versions: map[string]SkillVersion{memoryVersionID: {ID: memoryVersionID, SkillID: memorySkillID, Version: 3, State: "draft", SkillDraft: zhDraft()}}, dependencies: []facts.CapabilityDependency{{Code: "video.image_to_video", Published: true, Routed: true, AnyTierPriced: true, RoutedTierPriced: true}}, allowSkillPublish: true, assetUsable: true}
}
func TestAdminSkillPublicationKeepsRevisionVersionAndAuditRollbackWithoutSQL(t *testing.T) {
	ctx := context.Background()
	session := identity.Session{UserID: "admin"}
	at := time.Date(2026, 11, 11, 0, 0, 0, 1234, time.UTC)
	m := newAdminMemory()
	svc := adminDomain(m, at)
	if _, err := svc.PublishSkill(ctx, session, memorySkillID, "6", memoryVersionID); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("stale revision: %v", err)
	}
	m.dependencies[0].RoutedTierPriced = false
	if _, err := svc.PublishSkill(ctx, session, memorySkillID, "7", memoryVersionID); !errors.Is(err, ErrPublishBlocked) {
		t.Fatalf("missing price: %v", err)
	}
	m.dependencies[0].RoutedTierPriced = true
	m.auditErr = errors.New("audit rejected")
	if _, err := svc.PublishSkill(ctx, session, memorySkillID, "7", memoryVersionID); !errors.Is(err, m.auditErr) {
		t.Fatalf("audit failure: %v", err)
	}
	if m.state.Revision != 7 || m.versions[memoryVersionID].State != "draft" || len(m.publications) != 0 || m.state.PublishedID != nil {
		t.Fatal("failed publication escaped transaction")
	}
	m.auditErr = nil
	first, err := svc.PublishSkill(ctx, session, memorySkillID, "7", memoryVersionID)
	if err != nil || first.Skill.Publication != "published" || first.Skill.Revision != "8" || len(first.Publications) != 1 || first.Publications[0].FromVersionID != nil || first.Publications[0].PublishedBy != "actual-admin" || !first.Publications[0].PublishedAt.Equal(at.Truncate(time.Microsecond)) {
		t.Fatalf("first publication: %+v %v", first, err)
	}
	changed, err := svc.SaveSkillDraft(ctx, session, memorySkillID, "8", zhDraft())
	if err != nil || changed.Latest.Version != 4 || changed.Skill.Publication != "changed" || changed.Published == nil || changed.Published.ID != memoryVersionID {
		t.Fatalf("new draft: %+v %v", changed, err)
	}
	last, err := svc.PublishSkill(ctx, session, memorySkillID, "9", changed.Latest.ID)
	if err != nil || last.Latest.ID == memoryVersionID || last.Skill.Publication != "published" || len(m.publications) != 2 || m.publications[1].FromVersionID == nil || *m.publications[1].FromVersionID != memoryVersionID || m.publications[1].ToVersion != 4 || m.versions[memoryVersionID].State != "published" {
		t.Fatalf("next publication/history: %+v %v", last, err)
	}
}
func TestReadinessCollectsOrderedDomainFailuresFromDependencyFacts(t *testing.T) {
	m := newAdminMemory()
	m.dependencies = []facts.CapabilityDependency{{Code: "video.image_to_video"}, {Code: "audio.tts", Published: true, AnyTierPriced: true, RoutedTierPriced: true}}
	svc := adminDomain(m, time.Now())
	unknown := "not_registered"
	missing, err := svc.readiness(context.Background(), m, "!invalid", SkillVersion{SkillDraft: SkillDraft{Workflow: &unknown}})
	want := []MissingItem{{Code: "code_invalid", Field: "code"}, {Code: "workflow_unregistered", Field: "not_registered"}, {Code: "inputs_missing", Field: ""}, {Code: "confirmations_missing", Field: ""}, {Code: "copy_missing", Field: "zh-CN.name"}, {Code: "copy_missing", Field: "zh-CN.description"}, {Code: "capabilities_missing", Field: ""}, {Code: "capability_unpublished", Field: "video.image_to_video"}, {Code: "route_missing", Field: "video.image_to_video"}, {Code: "tier_price_missing", Field: "video.image_to_video"}, {Code: "route_missing", Field: "audio.tts"}}
	if err != nil || !reflect.DeepEqual(missing, want) {
		t.Fatalf("ordered missing facts: %+v %v", missing, err)
	}
}
func TestContentPublicationKeepsSeparatePermissionsAndAuditedGate(t *testing.T) {
	ctx := context.Background()
	session := identity.Session{UserID: "admin"}
	at := time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC)
	m := newAdminMemory()
	v := m.versions[memoryVersionID]
	v.State = "published"
	m.versions[memoryVersionID] = v
	m.content = ContentDetail{ID: memoryContentID, Code: "template", Revision: "3", Latest: ContentVersion{ID: memoryContentVersionID, Version: 2, State: "draft", ContentDraft: ContentDraft{Title: map[string]string{"zh-CN": "模板"}, SkillID: memorySkillID, SkillVersionID: memoryVersionID, AssetFileIDs: []string{"55555555-5555-5555-5555-555555555555"}, License: ContentLicense{RightsBasis: "synthetic", EvidenceRef: "evidence:test", Purposes: []string{"marketing"}, ValidFrom: at.Add(-time.Hour), ValidUntil: at.Add(time.Hour)}}}}
	svc := adminDomain(m, at)
	publish := func() (ContentDetail, error) {
		return svc.PublishContent(ctx, session, memoryContentID, "3", memoryContentVersionID, "发布")
	}
	m.allowSkillPublish = false
	if _, err := publish(); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("independent skill.publish permission: %v", err)
	}
	m.allowSkillPublish = true
	m.assetUsable = false
	m.state.Status = "disabled"
	_, err := publish()
	missing := missingSet(err)
	if !missing["skill_unavailable:skillVersionId"] || !missing["asset_unavailable:55555555-5555-5555-5555-555555555555"] {
		t.Fatalf("combined content dependencies: %v", err)
	}
	m.assetUsable = true
	m.state.Status = "active"
	m.auditErr = errors.New("audit failure")
	if _, err := publish(); !errors.Is(err, m.auditErr) {
		t.Fatalf("content audit: %v", err)
	}
	if m.content.Latest.State != "draft" || m.content.PublishedID != nil {
		t.Fatal("content audit failure committed")
	}
	m.auditErr = nil
	m.contentHeadOverride = 1
	if _, err := publish(); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("parent head/version mismatch published: %v", err)
	}
	m.contentHeadOverride = 0
	out, err := publish()
	if err != nil || out.Latest.State != "published" || out.PublishedID == nil || *out.PublishedID != memoryContentVersionID {
		t.Fatalf("content publication: %+v %v", out, err)
	}
}
func TestSkillSummaryDerivesNameAndPublicationFromFacts(t *testing.T) {
	svc := &Service{locales: []string{"en"}}
	published, version := "previous", 2
	row := facts.SkillSummaryRecord{Summary: SkillSummary{LatestVersion: 3, PublishedVersionID: &published, PublishedVersion: &version}, Display: map[string]SkillDisplay{"zh-CN": {Name: "中文"}, "en": {Name: "English"}}}
	got := svc.summarize(row)
	if got.Name != "English" || got.Publication != "changed" {
		t.Fatalf("enabled locale and changed publication: %+v", got)
	}
	row.Summary.LatestVersion = 2
	got = svc.summarize(row)
	if got.Publication != "published" {
		t.Fatalf("live publication: %+v", got)
	}
	row.Summary.PublishedVersionID = nil
	got = svc.summarize(row)
	if got.Publication != "unpublished" {
		t.Fatalf("unpublished: %+v", got)
	}
}

func TestReadinessRequiresPriceOnRoutedTierAndFallsBackOnlyWithoutRoutes(t *testing.T) {
	for _, test := range []struct {
		name string
		fact facts.CapabilityDependency
		want []MissingItem
	}{
		{"routed tier missing price", facts.CapabilityDependency{Code: "video.image_to_video", Published: true, Routed: true, AnyTierPriced: true}, []MissingItem{{Code: "tier_price_missing", Field: "video.image_to_video"}}},
		{"no routes but another priced tier", facts.CapabilityDependency{Code: "video.image_to_video", Published: true, AnyTierPriced: true}, []MissingItem{{Code: "route_missing", Field: "video.image_to_video"}}},
		{"routed and priced", facts.CapabilityDependency{Code: "video.image_to_video", Published: true, Routed: true, RoutedTierPriced: true, AnyTierPriced: true}, []MissingItem{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			m := newAdminMemory()
			m.dependencies = []facts.CapabilityDependency{test.fact}
			svc := adminDomain(m, time.Now())
			got, err := svc.readiness(context.Background(), m, "marketing_video", SkillVersion{ID: memoryVersionID, SkillDraft: zhDraft()})
			if err != nil || !reflect.DeepEqual(got, test.want) {
				t.Fatalf("route/price policy: %+v %v", got, err)
			}
		})
	}
}
