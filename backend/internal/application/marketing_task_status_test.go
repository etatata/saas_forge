package application

import (
	"context"
	"errors"
	"testing"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
)

func TestMarketingTaskStatusReturnsPersistedVariant(t *testing.T) {
	f, parent, intent := variantFixture(t)
	ctx := context.Background()
	set, err := f.service.ConfirmVariantTasks(ctx, f.session, f.wid, creation.VariantTaskInput{
		ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, Key: "status-variants", VariantKeys: []string{"first", "second"},
	})
	if err != nil {
		t.Fatal(err)
	}
	child := set.Tasks[0]
	got, err := f.service.ReadMarketingTaskStatus(ctx, f.session, f.wid, f.project, child.ID)
	if err != nil || got.VideoTaskID != child.ID || got.Status != "awaiting_confirmation" ||
		!got.UpdatedAt.Equal(child.CreatedAt) || got.WorkVersionID != nil {
		t.Fatalf("variant status = %+v, %v", got, err)
	}
	if _, err := f.service.ReadMarketingTaskStatus(ctx, f.session, f.wid, f.project, parent.VideoTaskID); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("batch parent status = %v", err)
	}
}
