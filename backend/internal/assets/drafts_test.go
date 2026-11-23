package assets

import (
	"context"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
	"errors"
	"testing"
)

func TestDraftModeSwitchPreservesContentAndRejectsStaleRevision(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	service := privateDraftService(t, f)
	content := creativeInput("商品展示")
	draft, err := service.SaveInput(ctx, f.session, f.wid, "draft-1", creation.InputWrite{ExpectedRevision: "0", Mode: "guided", Content: content})
	if err != nil {
		t.Fatal(err)
	}
	advanced, err := service.SaveInput(ctx, f.session, f.wid, draft.ID, creation.InputWrite{ExpectedRevision: draft.Revision, Mode: "advanced", Content: *draft.Content})
	if err != nil || advanced.Content.Prompt != draft.Content.Prompt || advanced.Mode != "advanced" {
		t.Fatalf("mode switch lost draft content: %#v %v", advanced, err)
	}
	if _, err := service.SaveInput(ctx, f.session, f.wid, draft.ID, creation.InputWrite{ExpectedRevision: draft.Revision, Mode: "guided", Content: creativeInput("stale")}); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("stale draft revision accepted: %v", err)
	}
}
