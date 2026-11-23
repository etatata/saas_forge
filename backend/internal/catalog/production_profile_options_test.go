package catalog

import (
	"context"
	"dianying.local/backend/internal/identity"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

type profileOptionsMemory struct{ AdminStore }

func (*profileOptionsMemory) ReadCapabilityOptions(context.Context) ([]CapabilityOption, error) {
	return []CapabilityOption{}, nil
}

func TestSkillOptionsExposeRegisteredProfileCandidatesWithoutActivatingThem(t *testing.T) {
	svc := &Service{now: time.Now, locales: []string{"zh-CN"}, admin: func(ctx context.Context, session identity.Session, permission string, fn func(AdminStore, string) error) error {
		if session.UserID != "reader" || permission != "catalog.read" {
			return identity.ErrForbidden
		}
		return fn(&profileOptionsMemory{}, "reader")
	}}
	out, err := svc.SkillOptions(context.Background(), identity.Session{UserID: "reader"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Presets []struct{ Key, Name, Visual, Motion, Captions, Audio, Rhythm, Quality string } `json:"productionProfilePresets"`
	}
	if err = json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Presets) != 1 || body.Presets[0].Key != "product-still" || body.Presets[0].Name != "商品静物" || body.Presets[0].Audio != "uploaded-narration-v1" {
		t.Fatalf("registered candidate missing or widened: %s", raw)
	}
	if _, err = svc.SkillOptions(context.Background(), identity.Session{UserID: "other"}); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("options authorization: %v", err)
	}
}
