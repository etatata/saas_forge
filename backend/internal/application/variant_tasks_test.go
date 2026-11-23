package application

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
)

func variantFixture(t *testing.T) (admissionFixture, creation.Admission, creation.StageIntent) {
	t.Helper()
	f := admissionFixtureFor(t)
	ctx := context.Background()
	draft := f.save(t, "batch-draft", "批量任务私有输入", "0")
	parent, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "send-batch", Batch: true})
	if err != nil {
		t.Fatal(err)
	}
	var intent creation.StageIntent
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		intent, err = f.creation.PrepareConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, creation.IntentInput{ProjectRef: f.project, VideoTaskID: parent.VideoTaskID, Stage: "variants"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return f, parent, intent
}

func TestBatchMarketingPlanCommitsIdentityAndFrozenScopesTogether(t *testing.T) {
	f, _, intent := variantFixture(t)
	ctx := context.Background()
	shared := []billing.QuoteLineSpec{{Key: "script", CapabilityCode: "text.generate", Unit: "call", Quantity: "1", MaxQuantity: "1"}}
	variants := map[string][]billing.QuoteLineSpec{
		"first":  {{Key: "keyframes", CapabilityCode: "image.generate", Unit: "call", Quantity: "2", MaxQuantity: "2"}},
		"second": {{Key: "keyframes", CapabilityCode: "image.generate", Unit: "call", Quantity: "3", MaxQuantity: "3"}},
	}
	input := BatchMarketingPlanInput{VariantTaskInput: creation.VariantTaskInput{ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, Key: "batch-plan", VariantKeys: []string{"first", "second"}}, Shared: shared, Variants: variants}
	confirmed, err := f.service.ConfirmBatchMarketingPlan(ctx, f.session, f.wid, input)
	if err != nil {
		t.Fatal(err)
	}
	if len(confirmed.Set.Tasks) != 2 || len(confirmed.Plan.Shared) != 1 || len(confirmed.Plan.Variants) != 2 {
		t.Fatalf("batch plan lost shared or variant scope: %#v", confirmed)
	}
	var children int
	if err := f.db.QueryRow(`SELECT count(*) FROM creation_video_tasks WHERE kind='variant'`).Scan(&children); err != nil || children != 2 {
		t.Fatal(children, err)
	}

	bad := input
	bad.Key = "batch-plan-bad"
	bad.Variants = map[string][]billing.QuoteLineSpec{"first": shared}
	if _, err := f.service.ConfirmBatchMarketingPlan(ctx, f.session, f.wid, bad); err == nil {
		t.Fatal("shared line copy accepted")
	}
	if err := f.db.QueryRow(`SELECT count(*) FROM creation_video_tasks WHERE kind='variant'`).Scan(&children); err != nil || children != 2 {
		t.Fatal("invalid plan changed persisted identities", children, err)
	}
}
func TestVariantConfirmationCreatesChildrenOnceAndReusesTheirIdentity(t *testing.T) {
	f, parent, intent := variantFixture(t)
	ctx := context.Background()
	in := creation.VariantTaskInput{ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, Key: "confirm-variants", VariantKeys: []string{"second", "first"}}
	out, err := f.service.ConfirmVariantTasks(ctx, f.session, f.wid, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Tasks) != 2 || out.Tasks[0].VariantKey != "first" || out.Tasks[1].VariantKey != "second" || out.ParentTaskID != parent.VideoTaskID || out.RequestID != parent.RequestID {
		t.Fatal("wrong child identities", out)
	}
	firstID := out.Tasks[0].ID
	in.VariantKeys = []string{"first", "second"}
	for _, key := range []string{"confirm-variants", "another-action"} {
		in.Key = key
		again, err := f.service.ConfirmVariantTasks(ctx, f.session, f.wid, in)
		if err != nil || len(again.Tasks) != 2 || again.Tasks[0].ID != firstID {
			t.Fatal("repeat created child", again, err)
		}
	}
	in.VariantKeys = []string{"first", "third"}
	if _, err := f.service.ConfirmVariantTasks(ctx, f.session, f.wid, in); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("same confirmation accepted another list", err)
	}
	var next creation.StageIntent
	if err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		var err error
		next, err = f.creation.BeginNextConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, creation.IntentInput{ProjectRef: f.project, VideoTaskID: parent.VideoTaskID, Stage: "variants", Key: "next-list"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	in.ConfirmationID = next.ConfirmationID
	in.Key = "next-list-confirm"
	nextSet, err := f.service.ConfirmVariantTasks(ctx, f.session, f.wid, in)
	if err != nil || len(nextSet.Tasks) != 2 || nextSet.Tasks[0].ID != firstID || nextSet.Tasks[1].ID == out.Tasks[1].ID {
		t.Fatal("new list reset existing task identity", nextSet, err)
	}
	in.ConfirmationID = intent.ConfirmationID
	in.Key = "confirm-variants"
	in.VariantKeys = []string{"first", "second"}
	if replay, err := f.service.ConfirmVariantTasks(ctx, f.session, f.wid, in); err != nil || replay.Tasks[0].ID != firstID {
		t.Fatal("superseded list lost successful receipt", err)
	}
	var tasks, children, requests, reservations, runs int
	if err := f.db.QueryRow(`SELECT count(*),count(*) FILTER(WHERE kind='variant'),(SELECT count(*) FROM creation_requests),(SELECT count(*) FROM billing_reservations),(SELECT count(*) FROM workflow_runs) FROM creation_video_tasks`).Scan(&tasks, &children, &requests, &reservations, &runs); err != nil {
		t.Fatal(err)
	}
	if tasks != 4 || children != 3 || requests != 1 || reservations != 0 || runs != 0 {
		t.Fatalf("identity materialization changed financial/execution state: %d/%d/%d/%d/%d", tasks, children, requests, reservations, runs)
	}
}
