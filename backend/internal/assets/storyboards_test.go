package assets

import (
	"context"
	"dianying.local/backend/internal/identity"
	"errors"
	"testing"
)

func TestStoryboardRevisionAndConfirmationAreImmutable(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	s, err := f.creation.SaveStoryboard(ctx, f.session, f.wid, "project-1", []byte(`{"shots":[]}`), 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.creation.SaveStoryboard(ctx, f.session, f.wid, "project-1", []byte(`{"stale":true}`), 0); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("stale storyboard revision accepted")
	}
	if err := f.creation.ConfirmStoryboard(ctx, f.session, f.wid, s.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.creation.SaveStoryboard(ctx, f.session, f.wid, "project-1", []byte(`{"changed":true}`), s.Revision); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("confirmed storyboard remained mutable")
	}
}
