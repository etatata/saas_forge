package application

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/workflow"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
)

func TestM1ShotCompilerPinsRunRuleAndCompiledDigestWithoutExtraCalls(t *testing.T) {
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("real decoder required")
	}
	f, _, cfg := m1GenerationFixture(t)
	cfg.Validator = filevault.DockerValidator{Image: image}
	client := m1PreviewClient(t)
	posts := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost {
			posts++
		}
		return client.Transport.RoundTrip(r)
	})}
	runtime, e := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation)
	runM1Stage(t, backend, runtime.Handlers, "stage_start")
	var rule, scriptDigest string
	if e = f.db.QueryRow(`SELECT compilation_rule,compilation_digest FROM ai_attempts WHERE capability_code='script.generate'`).Scan(&rule, &scriptDigest); e != nil || rule != creation.ShotCompilerV1 || len(scriptDigest) != 64 {
		t.Fatal("script rule not pinned", rule, e)
	}
	runM1Stage(t, backend, runtime.Handlers, "keyframe")
	var frameRule, digest string
	if e = f.db.QueryRow(`SELECT compilation_rule,compilation_digest FROM ai_attempts WHERE capability_code='image.generate'`).Scan(&frameRule, &digest); e != nil || frameRule != rule || len(digest) != 64 {
		t.Fatal("frame not bound to original rule", frameRule, digest, e)
	}
	if _, e = f.db.Exec(`UPDATE ai_attempts SET compilation_rule='shot-compiler-future'`); e == nil {
		t.Fatal("compiler proof rewritten")
	}
	if e = runtime.Reconcile(context.Background()); e != nil {
		t.Fatal(e)
	}
	if posts != 2 {
		t.Fatal("local compilation generated extra model calls", posts)
	}
}
func TestM1ShotCompilerStopsLegacyOrUnknownPreparedRuleBeforePost(t *testing.T) {
	for _, rule := range []string{"", "shot-compiler-future"} {
		t.Run(rule, func(t *testing.T) {
			f, _, cfg := m1GenerationFixture(t)
			posts := 0
			cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) { posts++; return m1ScriptResponse(t), nil })}
			h, backend, in := m1ScriptHandler(t, f, cfg)
			g, e := newM1Generator(f.transactions, f.creation, f.service.assets, cfg)
			if e != nil {
				t.Fatal(e)
			}
			e = g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
				scope, e := g.gates(ctx, tx, in)
				if e != nil {
					return e
				}
				line, e := m1StageLine(scope.budget.Lines, "script.generate")
				if e != nil {
					return e
				}
				selection, e := catalogreadmodel.New(tx).ReadExecutionSelection(ctx, line.CapabilityVersionID, line.TierVersionID, cfg.Budget.Provider, cfg.Budget.AccountRef, cfg.Budget.Region)
				if e != nil {
					return e
				}
				_, e = ai.PrepareAttemptTx(ctx, aistore.New(tx), ai.AttemptInput{WorkspaceID: in.Job.WorkspaceID, JobID: in.Job.JobID, RunID: in.Job.RunID, UnitID: scope.budget.BaseUnitID, Number: 1, Selection: ai.AttemptSelection(selection), Metadata: ai.AttemptMetadata{InputDigest: strings.Repeat("a", 64), CompilationRule: rule}}, f.now())
				return e
			})
			if e != nil {
				t.Fatal(e)
			}
			if _, e = h.Execute(context.Background(), in); !errors.Is(e, creation.ErrShotRuleUnavailable) || posts != 0 {
				t.Fatal("unreconstructable rule submitted", e, posts)
			}
			// Simulate a previously observed legacy artifact using the real
			// source ports: recovery must publish its original bytes/content,
			// even though this installation cannot rebuild its old prompt.
			var originalDigest string
			e = g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
				scope, e := g.gates(ctx, tx, in)
				if e != nil {
					return e
				}
				store := aistore.New(tx)
				a, found, e := store.FindAttempt(ctx, in.Job.WorkspaceID, in.Job.JobID, 1)
				if e != nil {
					return e
				}
				if !found {
					return kernel.ErrConflict
				}
				external := "synthetic-historical-script"
				if _, e = ai.RecordExternalIdentityTx(ctx, store, a.WorkspaceID, a.ID, external, f.now()); e != nil {
					return e
				}
				if e = ai.ObserveSubmissionTx(ctx, store, ai.SubmissionObservation{ID: kernel.NewID(), WorkspaceID: a.WorkspaceID, AttemptID: a.ID, State: "succeeded", ExternalID: external, RequestID: external, ObservedAt: f.now()}); e != nil {
					return e
				}
				content := m1ScriptTemplate(scope.plan, *scope.input.Request.LicenseRegion)
				originalDigest, e = creation.ValidateStoryboardContent(content)
				if e != nil {
					return e
				}
				_, e = creation.StageOutputTx(ctx, creationstore.New(tx, creationstore.References{}), creation.StageOutput{ID: kernel.NewID(), WorkspaceID: a.WorkspaceID, ProjectID: in.Command.ProjectID, TaskID: in.Job.VideoTaskID, RequestID: in.Job.RequestID, RunID: a.RunID, JobID: a.JobID, AttemptID: a.ID, CreatorID: scope.creator, Kind: "script", ItemKey: "script", InputDigest: a.Metadata.InputDigest, Digest: originalDigest, Content: &content, CreatedAt: f.now()})
				return e
			})
			if e != nil {
				t.Fatal(e)
			}
			replay, e := h.Execute(context.Background(), in)
			if e != nil || posts != 0 {
				t.Fatal("legacy artifact not reused", e, posts)
			}

			if e = backend.Complete(context.Background(), in.Job, kernel.NewID(), replay); e != nil {
				t.Fatal("legacy publication", e)
			}
			var frame WorkflowStageHandler
			for _, candidate := range g.handlers() {
				if candidate.Route.Kind == "keyframe" {
					frame = candidate
				}
			}
			job, found, e := backend.Claim(context.Background(), kernel.NewID(), []workflow.JobRoute{frame.Route}, time.Minute)
			if e != nil || !found {
				t.Fatal(e, found)
			}
			frameIn, e := backend.Load(context.Background(), job)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = frame.Execute(context.Background(), frameIn); !errors.Is(e, creation.ErrShotRuleUnavailable) || posts != 0 {
				t.Fatal("legacy run created new frame with current rule", e, posts)
			}
			var actualDigest, actualRule string
			if e = f.db.QueryRow(`SELECT o.digest,a.compilation_rule FROM creation_stage_outputs o JOIN ai_attempts a ON a.workspace_id=o.workspace_id AND a.id=o.attempt_id`).Scan(&actualDigest, &actualRule); e != nil || actualDigest != originalDigest || actualRule != rule {
				t.Fatal("legacy source rewritten", e)
			}

		})
	}
}
