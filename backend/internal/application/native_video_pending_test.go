package application

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// A legal first shot must not spend a native call when another shot in the old
// installed graph cannot be submitted. All preparation uses a real database;
// the script and frame responses are synthetic and make no external requests.
func TestM1NativeAdmissionRejectsPendingVideoOfMixedLegacyGraph(t *testing.T) {
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("isolated decoder required")
	}
	plan := catalog.MarketingPlan{DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", MaxShots: 3, MaxKeyframes: 3}
	f, _, cfg := m1GenerationFixtureWithMetering(t, nil, func(p *catalog.MarketingPlan) { p.MaxShots, p.MaxKeyframes = 3, 3 }, m1MeteringFixture{VideoUnit: "shot"})
	cfg.Validator = filevault.DockerValidator{Image: image}
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), cfg.Objects, cfg.Validator, f.now)
	preview := m1PreviewClient(t)
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		if !strings.Contains(r.URL.Path, "text-generation") {
			return preview.Transport.RoundTrip(r)
		}
		content, _ := json.Marshal(m1ScriptTemplate(plan, "CN"))
		body, _ := json.Marshal(map[string]any{"request_id": "synthetic-mixed-history-script", "output": map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": string(content)}}}}, "usage": map[string]int{"input_tokens": 200, "output_tokens": 300, "total_tokens": 500}})
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})}
	g, err := newM1Generator(f.transactions, f.creation, f.service.assets, cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation, f.now)
	for _, kind := range []string{"stage_start", "keyframe"} {
		runM1Stage(t, backend, g.handlers(), kind)
		if err = g.reconcile(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var frame string
	err = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		outputs, err := creationstore.New(tx, creationstore.References{}).ListTaskStageOutputs(ctx, f.wid, cfg.TaskID)
		for _, output := range outputs {
			if output.Output.Kind == "keyframe" {
				frame = output.Output.FileVersionID
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if frame == "" {
		t.Fatal("preview produced no frame")
	}
	if _, err = f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: frame, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic-mixed-legacy-frame"}); err != nil {
		t.Fatal(err)
	}
	content := m1ScriptTemplate(plan, "CN")
	for i := range content.Shots {
		content.Shots[i].KeyframeVersionID = &frame
	}
	content.Shots[1].EndMs, content.Shots[2].StartMs = "3500", "3500"
	doc, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: content})
	if err != nil {
		t.Fatal(err)
	}
	check, err := f.service.assets.RunProjectLicenseCheck(ctx, f.session, f.wid, f.project, doc.ProjectRevision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.service.assets.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, f.project, check.ID, doc.ProjectRevision); err != nil {
		t.Fatal(err)
	}
	doc, err = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision})
	if err != nil {
		t.Fatal(err)
	}
	var graph workflow.DAGPlan
	err = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		budget, found, err := billingstore.New(tx).ReadMarketingBudget(ctx, f.wid, cfg.TaskID, true)
		if err != nil {
			return err
		}
		if !found {
			return kernel.ErrNotFound
		}
		// The current compiler accepts the edited document; the rejection being
		// tested must come from whole-document native admission before a POST.
		if _, err = m1CompileContent(doc.Content, plan, budget.Lines, creation.ShotCompilerV1); err != nil {
			return err
		}
		graph, err = m1FrozenProductionPlan(doc, budget.Lines)
		if err != nil {
			return err
		}
		var line billing.QuoteLineSnapshot
		line, err = m1StageLine(budget.Lines, "video.image_to_video")
		if err != nil || line.Unit != "shot" {
			return kernel.ErrConflict
		}
		raw, _ := json.Marshal(doc)
		production, err := workflow.ReleaseStoryboardTx(ctx, workflowstore.New(tx), workflow.StoryboardProduction{WorkspaceID: f.wid, ProjectID: f.project, VideoTaskID: cfg.TaskID, BudgetID: budget.ID, Revision: doc.Revision, Digest: doc.Digest, Snapshot: raw}, budget.BaseUnitID, f.now(), workflow.StoryboardAction{ActorID: f.session.UserID, KeyDigest: m1Digest("old-mixed-production"), RequestDigest: m1Digest(doc)})
		if err != nil {
			return err
		}
		return registerTaskExecutionTx(ctx, tx, f.wid, production.JobID, "production")
	})
	if err != nil {
		t.Fatal("old mixed production fixture", err)
	}
	root, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "storyboard_production"}}, time.Minute)
	if err != nil || !found {
		t.Fatal("old mixed production root", found, err)
	}
	if err = backend.Complete(ctx, root, kernel.NewID(), WorkflowStageResult{Status: "succeeded", Publish: func(ctx context.Context, tx *sql.Tx, result workflow.JobResult) error {
		_, err := workflow.InstallDAGTx(ctx, workflowstore.New(tx), result, graph)
		return err
	}}); err != nil {
		t.Fatal(err)
	}
	if err = g.reconcileGraphs(ctx); err != nil {
		t.Fatal(err)
	}
	var input WorkflowStageInput
	for range 3 {
		job, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "video"}}, time.Minute)
		if err != nil || !found {
			t.Fatal("old mixed graph video", found, err)
		}
		input, err = backend.Load(ctx, job)
		if err != nil {
			t.Fatal(err)
		}
		if input.Command.Node.Key == "video_0" {
			break
		}
	}
	if input.Command.Node.Key != "video_0" {
		t.Fatal("legal two-second shot was not selected")
	}
	posts := 0
	g.cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) {
		posts++
		return nil, errors.New("mixed graph attempted a new provider request")
	})}
	before := nativeAdmissionFacts(t, f)
	financial := marketingRepairFinancialSnapshot(t, f)
	if _, err = g.video(ctx, input); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatalf("legal shot submitted before the unsupported peer was rejected: posts=%d error=%v", posts, err)
	}
	if posts != 0 || !reflect.DeepEqual(before, nativeAdmissionFacts(t, f)) || !reflect.DeepEqual(financial, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("old mixed graph created a new attempt, reservation or POST", posts)
	}
}
