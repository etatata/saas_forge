package catalog

import (
	"context"
	"dianying.local/backend/internal/catalog/facts"
	"dianying.local/backend/internal/identity"
	"errors"
	"testing"
)

type skillFactsMemory struct {
	current  map[string]facts.SkillVersion
	versions map[string]facts.SkillVersion
}

func (m skillFactsMemory) ReadCurrentPublishedSkill(_ context.Context, code string) (facts.SkillVersion, bool, error) {
	row, ok := m.current[code]
	return row, ok, nil
}
func (m skillFactsMemory) ReadPublishedSkillVersion(_ context.Context, id string) (facts.SkillVersion, bool, error) {
	row, ok := m.versions[id]
	return row, ok, nil
}
func (m skillFactsMemory) ListPublishedSkills(context.Context) ([]facts.SkillVersion, error) {
	out := []facts.SkillVersion{}
	for _, row := range m.current {
		out = append(out, row)
	}
	return out, nil
}
func TestDraftSkillPolicyKeepsDefaultAndExactPublishedSelection(t *testing.T) {
	ctx := context.Background()
	s := &Service{}
	old := facts.SkillVersion{SkillID: "skill", VersionID: "old", Code: "marketing_video", Name: "营销旧版", Workflow: "marketing_video"}
	current := old
	current.VersionID = "current"
	store := skillFactsMemory{current: map[string]facts.SkillVersion{"marketing_video": current}, versions: map[string]facts.SkillVersion{"old": old, "other": {SkillID: "other", VersionID: "other", Code: "other", Workflow: "unavailable_workflow"}}}
	selected, err := s.DraftSkillTx(ctx, store, "")
	if err != nil || !selected.Defaulted || !selected.Available || selected.VersionID == nil || *selected.VersionID != "current" {
		t.Fatal(selected, err)
	}
	exact, err := s.DraftSkillTx(ctx, store, "old")
	if err != nil || exact.Defaulted || exact.VersionID == nil || *exact.VersionID != "old" {
		t.Fatal(exact, err)
	}
	unsupported, err := s.DraftSkillTx(ctx, store, "other")
	if err != nil || unsupported.Available {
		t.Fatal(unsupported, err)
	}
	empty := skillFactsMemory{current: map[string]facts.SkillVersion{}, versions: map[string]facts.SkillVersion{}}
	unavailable, err := s.DraftSkillTx(ctx, empty, "")
	if err != nil || !unavailable.Defaulted || unavailable.Available || unavailable.VersionID != nil || unavailable.Code != "marketing_video" {
		t.Fatal(unavailable, err)
	}
}
func TestInvalidTierSelectionDoesNotReachPersistence(t *testing.T) {
	// 零值端口不可调用；非法 ID 必须先由领域拒绝。
	var store facts.TierPriceReader
	if _, err := ReadTierPriceSnapshot(context.Background(), store, "not-a-tier-id"); !errors.Is(err, identity.ErrInvalid) {
		t.Fatal(err)
	}
}
