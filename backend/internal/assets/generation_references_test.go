package assets

import (
	"context"
	"errors"
	"testing"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/identity"
)

type generationReferenceMemory struct {
	version facts.ProfileVersion
	name    string
	schema  int
}

func (m generationReferenceMemory) FindDraftMention(_ context.Context, wid, kind, id, version string) (facts.DraftMention, bool, error) {
	return facts.DraftMention{Name: m.name, Data: m.version.Data, SchemaVersion: m.schema}, wid == "11111111-1111-4111-8111-111111111111" && id == m.version.ProfileID && version == m.version.ID, nil
}
func (m generationReferenceMemory) LoadProfileVersion(_ context.Context, wid, id, version string) (facts.ProfileVersion, error) {
	if id != m.version.ProfileID || version != m.version.ID {
		return facts.ProfileVersion{}, identity.ErrNotFound
	}
	return m.version, nil
}
func (m generationReferenceMemory) StoryboardCharacterFiles(context.Context, string, string, string) (string, *string, error) {
	return "44444444-4444-4444-8444-444444444444", nil, nil
}
func TestGenerationReferencesResolveExactDataAndRolesWithoutCurrentHead(t *testing.T) {
	const wid = "11111111-1111-4111-8111-111111111111"
	m := generationReferenceMemory{schema: 2, version: facts.ProfileVersion{ID: "22222222-2222-4222-8222-222222222222", ProfileID: "33333333-3333-4333-8333-333333333333", SchemaVersion: 2, Revision: "1", Data: []byte(`{"name":"杯","description":"原版白色陶瓷"}`), Files: []facts.ProfileFile{{Role: "image", FileVersionID: "44444444-4444-4444-8444-444444444444"}}}}
	out, e := ResolveGenerationReference(context.Background(), m, wid, "product", m.version.ProfileID, m.version.ID)
	if e != nil || out.Name != "杯" || out.Text != `{"name":"杯","description":"原版白色陶瓷"}` || out.Revision != "1" || len(out.Files) != 1 || out.Files[0].Role != "product_image" {
		t.Fatal("original facts/role lost", out, e)
	}
	if _, e = ResolveGenerationReference(context.Background(), m, "55555555-5555-4555-8555-555555555555", "product", m.version.ProfileID, m.version.ID); !errors.Is(e, identity.ErrNotFound) {
		t.Fatal("cross workspace source accepted", e)
	}
	m.schema = 1
	if _, e = ResolveGenerationReference(context.Background(), m, wid, "product", m.version.ProfileID, m.version.ID); e == nil {
		t.Fatal("legacy facts were invented")
	}
}
