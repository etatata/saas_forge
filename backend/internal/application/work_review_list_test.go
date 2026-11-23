package application

import (
	"context"
	"strconv"
	"strings"
	"testing"

	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
)

func TestWorkReviewListIncludesBatchVariantsWithIndependentEntries(t *testing.T) {
	f, _, intent := variantFixture(t)
	ctx := context.Background()
	set, err := f.service.ConfirmVariantTasks(ctx, f.session, f.wid, creation.VariantTaskInput{ProjectRef: f.project, ConfirmationID: intent.ConfirmationID, Key: "review-variants", VariantKeys: []string{"first", "second"}})
	if err != nil {
		t.Fatal(err)
	}
	f.service.billing = billingstore.NewService(f.transactions, f.now)
	admin, err := catalogtest.Admin(ctx, f.db, "review-variants-catalog@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Publish(ctx, f.db, admin, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "review-variants", 100); err != nil {
		t.Fatal(err)
	}
	for _, task := range set.Tasks {
		g := newWorkGraphForTask(t, f, task.ID, "review-variant-"+task.VariantKey)
		publishFinalOutcomeNode(t, f, g, "compose", false)
	}
	list, err := f.service.ListWorkReviews(ctx, f.session, f.wid, "")
	if err != nil || len(list.Items) != 2 {
		t.Fatalf("batch variant reviews missing: %+v, %v", list, err)
	}
	seen := map[string]bool{}
	for _, item := range list.Items {
		if item.TaskKind != "variant" || item.VariantKey == "" || seen[item.VariantKey] {
			t.Fatalf("variant review identity was collapsed: %+v", item)
		}
		seen[item.VariantKey] = true
	}
}

func TestWorkReviewIndexPinsAcceptedVersionAcrossNewerOutput(t *testing.T) {
	f, graph := multiComposeOutcomeFixture(t)
	ctx := context.Background()
	first, _ := publishFinalOutcomeNode(t, f, graph, "compose", false)
	second, _ := publishFinalOutcomeNode(t, f, graph, "later", false)

	read := func() WorkReviewEntry {
		t.Helper()
		list, err := f.service.ListWorkReviews(ctx, f.session, f.wid, "")
		if err != nil || len(list.Items) != 1 || list.NextCursor != "" {
			t.Fatalf("wrong work list: %+v, %v", list, err)
		}
		item := list.Items[0]
		if item.ProjectID != f.project || item.WorkID != first.WorkID || item.TaskID != graph.Scope.TaskID ||
			item.RequestID != graph.Scope.RequestID || item.ProjectName == "" || item.Review == nil {
			t.Fatalf("work hierarchy or exact review source missing: %+v", item)
		}
		return item
	}
	if got := read().Review; got.WorkVersionID != second.ID || got.Acceptance != "unaccepted" {
		t.Fatalf("default without acceptance: %+v", got)
	}
	origin := readWorkOutput(t, f, first.ID)
	if _, err := f.service.AcceptWorkVersion(ctx, f.session, f.wid, f.project, first.ID, WorkAcceptanceInput{
		WorkReviewFile: WorkReviewFile{FileID: origin.File.FileID, FileVersionID: origin.File.VersionID, SHA256: origin.File.SHA256},
		ActionID:       identity.NewID(), ExpectedRevision: "0",
	}); err != nil {
		t.Fatal(err)
	}
	if got := read().Review; got.WorkVersionID != first.ID || got.Acceptance != "accepted" || got.PlaybackRequestable || got.DeliveryRequestable {
		t.Fatalf("accepted prior source or independent rights changed: %+v", got)
	}
	if latest := read().Latest; latest == nil || latest.WorkVersionID != second.ID || latest.Acceptance != "unaccepted" {
		t.Fatalf("newer production version cannot be selected independently: %+v", latest)
	}
	history, err := f.service.ListWorkVersionHistory(ctx, f.session, f.wid, first.WorkID, "")
	if err != nil || len(history.Items) != 2 || history.NextCursor != "" ||
		history.Items[0].WorkVersionID != second.ID || history.Items[1].WorkVersionID != first.ID ||
		history.Items[1].DeliveryRequestable || history.Items[1].File == nil {
		t.Fatalf("history failed to retain both exact versions and restricted state: %+v, %v", history, err)
	}
	older, err := f.service.ListWorkVersionHistory(ctx, f.session, f.wid, first.WorkID, history.Items[0].Ordinal)
	if err != nil || len(older.Items) != 1 || older.Items[0].WorkVersionID != first.ID {
		t.Fatalf("history cursor did not seek the exact ordinal: %+v, %v", older, err)
	}
	if _, err := f.service.ListWorkVersionHistory(ctx, f.session, identity.NewID(), first.WorkID, ""); err == nil {
		t.Fatal("wrong workspace returned version history")
	}
	if out, err := f.service.ListWorkReviews(ctx, f.session, identity.NewID(), ""); err == nil || len(out.Items) != 0 {
		t.Fatalf("wrong workspace returned work list: %+v, %v", out, err)
	}
}

func TestWorkVersionHistoryPagesPreserveUnpublishedVersions(t *testing.T) {
	nodes := make([]workflow.DAGNodeSpec, workReviewPageSize-1)
	for index := range nodes {
		nodes[index] = workflow.DAGNodeSpec{
			Key: "unpublished-" + strconv.Itoa(index), Kind: "compose",
			InputDigest: strings.Repeat("a", 64), SpecDigest: strings.Repeat("b", 64),
		}
	}
	f, graph := multiComposeOutcomeFixture(t, nodes...)
	ctx := context.Background()
	first, _ := publishFinalOutcomeNode(t, f, graph, "compose", false)
	second, _ := publishFinalOutcomeNode(t, f, graph, "later", false)
	for _, node := range nodes {
		if _, err := f.service.PrepareWorkVersion(ctx, f.session, f.wid, f.project, WorkVersionInput{GraphID: graph.ID, NodeKey: node.Key}); err != nil {
			t.Fatal(err)
		}
	}
	page, err := f.service.ListWorkVersionHistory(ctx, f.session, f.wid, first.WorkID, "")
	if err != nil || len(page.Items) != workReviewPageSize || page.NextCursor != "2" {
		t.Fatalf("unexpected first history page: %+v, %v", page, err)
	}
	if newest := page.Items[0]; newest.File != nil || newest.Technical != "pending" || newest.DeliveryRequestable {
		t.Fatalf("unpublished version missing or enabled: %+v", newest)
	}
	if last := page.Items[len(page.Items)-1]; last.WorkVersionID != second.ID {
		t.Fatalf("page ended on the wrong version: %+v", last)
	}
	older, err := f.service.ListWorkVersionHistory(ctx, f.session, f.wid, first.WorkID, page.NextCursor)
	if err != nil || len(older.Items) != 1 || older.Items[0].WorkVersionID != first.ID || older.NextCursor != "" {
		t.Fatalf("history cursor lost or repeated versions: %+v, %v", older, err)
	}
}
