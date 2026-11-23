package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func TestM1SamplePlansPreserveOriginalVideoIdentities(t *testing.T) {
	const unit = "00000000-0000-4000-8000-000000000001"
	content := m1ScriptTemplate(catalog.MarketingPlan{DurationMs: "10000", AspectRatio: "9:16", Resolution: "720p", MaxShots: 1}, "CN")
	content.DurationMs = "30000"
	content.Shots = nil
	for n := 0; n < 3; n++ {
		content.Shots = append(content.Shots, creation.StoryboardShot{
			ID: strconv.Itoa(n), Title: "商品", StartMs: strconv.Itoa(n * 10000),
			EndMs: strconv.Itoa((n + 1) * 10000), CharacterIDs: []string{},
		})
	}
	frame := unit
	for i := range content.Shots {
		content.Shots[i].KeyframeVersionID = &frame
	}
	digest, err := creation.ValidateStoryboardContent(content)
	if err != nil {
		t.Fatal(err)
	}
	doc := creation.StoryboardDocument{Confirmed: true, Content: content, Digest: digest}
	lines := []billing.QuoteLineSnapshot{{QuoteLineSpec: billing.QuoteLineSpec{CapabilityCode: "video.image_to_video", Unit: "second", MaxQuantity: "30", CapabilitySpec: catalogtest.ExecutionSpec("video.image_to_video"), TierSpec: json.RawMessage(`{"resolution":"720P"}`)}}}
	full, err := m1FrozenProductionPlan(doc, lines)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := freezeM1ProductionScope(doc, catalog.SampleFirstV1, unit)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := requireM1ProductionScope(workflow.ExecutionCommand{Storyboard: raw}, catalog.SampleFirstV1, unit); !errors.Is(err, kernel.ErrConflict) {
		t.Fatalf("sample request accepted an unpartitioned command: %v", err)
	}
	plans, err := m1SampleProductionPlans(doc, lines, scope)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans.First.Nodes) != 3 || !reflect.DeepEqual(plans.First.Nodes[:2], full.Nodes[:2]) ||
		!reflect.DeepEqual(plans.Full, full) || !reflect.DeepEqual(plans.Reuse, []string{"video_0", "video_1"}) || scope.UnitID != unit {
		t.Fatalf("original production identity changed: %+v", plans)
	}
	compose := plans.First.Nodes[2]
	if compose.Key == full.Nodes[3].Key || compose.InputDigest == full.Nodes[3].InputDigest ||
		compose.SpecDigest != media.CompositionSpecDigest(media.CompositionSpec{Width: 720, Height: 1280, FPS: 30, DurationMS: 20000}) ||
		!reflect.DeepEqual(compose.Parents, plans.Reuse) {
		t.Fatalf("sample has incorrect composition identity: %+v", compose)
	}
	remainder := plans.Continuation.Nodes
	if len(remainder) != 2 || !reflect.DeepEqual(remainder[0], full.Nodes[2]) ||
		remainder[1].Key != full.Nodes[3].Key || remainder[1].InputDigest != full.Nodes[3].InputDigest ||
		remainder[1].SpecDigest != full.Nodes[3].SpecDigest || !reflect.DeepEqual(remainder[1].Parents, []string{"video_2"}) {
		t.Fatalf("continuation would repeat completed video work or change the full composition: %+v", remainder)
	}
	shortDoc := doc
	shortDoc.Content.Shots, shortDoc.Content.DurationMs = doc.Content.Shots[:1], "10000"
	shortDoc.Digest, err = creation.ValidateStoryboardContent(shortDoc.Content)
	if err != nil {
		t.Fatal(err)
	}
	short, err := freezeM1ProductionScope(shortDoc, catalog.SampleFirstV1, unit)
	if err != nil {
		t.Fatal(err)
	}
	if plan, err := m1SampleProductionPlans(shortDoc, lines, short); err != nil || len(plan.Continuation.Nodes) != 0 {
		t.Fatalf("full-first production acquired a separate continuation: %+v, %v", plan, err)
	}
}

func TestSampleProductionScopeAndFinalityInPostgres(t *testing.T) {
	for _, tc := range []struct {
		name     string
		explicit bool
		shots    int
	}{
		{"long_sample", true, 3},
		{"short_final", true, 1},
		{"legacy_default", false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			duration := strconv.Itoa(tc.shots * 10000)
			spec, _ := json.Marshal(map[string]any{"durationMs": duration, "aspectRatio": "9:16", "resolution": "720p", "schemaVersion": 1})
			f, admitted, cfg := m1GenerationFixtureWithMetering(t, func(f admissionFixture, input *creation.InputContent) {
				if tc.explicit {
					var version string
					if err := f.db.QueryRow(`SELECT published_version_id::text FROM platform_skills WHERE id=$1`, f.skillID).Scan(&version); err != nil {
						t.Fatal(err)
					}
					input.SkillVersionID = &version
				}
			}, func(plan *catalog.MarketingPlan) {
				plan.SamplePolicy = catalog.SampleFirstV1
				plan.DurationMs, plan.MaxShots, plan.MaxKeyframes = duration, tc.shots, tc.shots
			}, m1MeteringFixture{VideoUnit: "second", ScriptTierSpec: spec, SampleScopeFixture: tc.explicit && tc.shots == 3})
			completeSyntheticPreview(t, f, admitted.VideoTaskID, cfg.Objects)
			content := storyboardContent()
			content.DurationMs = strconv.Itoa(tc.shots * 10000)
			content.Shots = nil
			for i := 0; i < tc.shots; i++ {
				content.Shots = append(content.Shots, creation.StoryboardShot{
					ID: "shot-" + strconv.Itoa(i), Title: "商品", StartMs: strconv.Itoa(i * 10000),
					EndMs: strconv.Itoa((i + 1) * 10000), CharacterIDs: []string{},
				})
			}
			doc, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: content})
			if err != nil {
				t.Fatal(err)
			}
			doc, err = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision})
			if err != nil {
				t.Fatal(err)
			}
			in := StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, Key: "sample-production"}
			budget, err := f.service.GetMarketingBudget(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
			if err != nil {
				t.Fatal(err)
			}
			var quote struct {
				Summary struct {
					SampleComposition json.RawMessage `json:"sampleComposition"`
				} `json:"summary"`
			}
			if err := json.Unmarshal(budget.SourceScope, &quote); err != nil {
				t.Fatal(err)
			}
			if tc.explicit && tc.shots == 3 {
				var included struct {
					MaxDurationMS        int64  `json:"maxDurationMs"`
					IncludedCompositions int    `json:"includedCompositions"`
					Coverage             string `json:"coverage"`
					Reuse                string `json:"reuse"`
				}
				if err := json.Unmarshal(quote.Summary.SampleComposition, &included); err != nil || included.MaxDurationMS != 20000 || included.IncludedCompositions != 1 ||
					included.Coverage != "complete_shot_prefix" || included.Reuse != "exact_clips_and_narration" || len(budget.Lines) != 3 {
					t.Fatalf("confirmed quote does not freeze the included sample without an added pricing line: %+v, %d, %v", included, len(budget.Lines), err)
				}
				verifySampleQuoteHistory(t, f, admitted.VideoTaskID, budget.BaseUnitID)
			} else if len(quote.Summary.SampleComposition) != 0 {
				t.Fatalf("quote outside the long sample policy advertises sample composition: %s", quote.Summary.SampleComposition)
			}
			policy := ""
			if tc.explicit {
				policy = catalog.SampleFirstV1
			}
			expected, err := freezeM1ProductionScope(doc, policy, budget.BaseUnitID)
			if err != nil {
				t.Fatal(err)
			}
			releaseProduction := f.service.ReleaseStoryboardProduction
			if expected.IsSample() {
				f.service.sampleProductionReady = false
				if _, err := releaseProduction(ctx, f.session, f.wid, f.project, in); !errors.Is(err, creation.ErrUnavailable) {
					t.Fatalf("public entry point admitted a sample before worker support: %v", err)
				}
				var commands int
				if err := f.db.QueryRow(`SELECT count(*) FROM workflow_storyboard_releases`).Scan(&commands); err != nil || commands != 0 {
					t.Fatalf("disabled sample queued %d commands: %v", commands, err)
				}
				f.service.sampleProductionReady = true
			}
			release, err := releaseProduction(ctx, f.session, f.wid, f.project, in)
			if err != nil || release.Production != expected {
				t.Fatalf("frozen production scope: %+v, want %+v, %v", release.Production, expected, err)
			}
			if replay, err := releaseProduction(ctx, f.session, f.wid, f.project, in); err != nil || replay.Production != expected || replay.ID != release.ID {
				t.Fatalf("changed replay: %+v, %v", replay, err)
			}
			if _, err := f.db.Exec(`UPDATE workflow_storyboard_releases SET production_scope=NULL WHERE id=$1`, release.ID); err == nil {
				t.Fatal("frozen command accepted an update")
			}

			leases := workflowstore.NewLeases(f.transactions)
			root, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "storyboard_production"}}, 30*time.Second)
			if err != nil || !found {
				t.Fatal(found, err)
			}
			loaded, err := NewWorkflowExecutionBackend(f.transactions, f.creation, f.now).Load(ctx, root)
			if err != nil || loaded.Command.Production != expected || loaded.Request.SamplePolicy != policy {
				t.Fatalf("wrong execution source: %+v, %q, %v", loaded.Command.Production, loaded.Request.SamplePolicy, err)
			}
			plan := syntheticSampleDAG(release.Production)
			var graph workflow.DAG
			install := func(plan workflow.DAGPlan) error {
				return workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
					store := workflowstore.New(tx)
					_, err := workflow.CompleteJobTx(ctx, store, root.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, result workflow.JobResult) error {
						var err error
						graph, err = workflow.InstallDAGTx(ctx, store, result, plan)
						return err
					})
					return err
				})
			}
			if expected.IsSample() {
				if err := install(syntheticSampleDAG(workflow.ProductionScope{})); !errors.Is(err, kernel.ErrConflict) {
					t.Fatal("sample accepted a full-film composition graph", err)
				}
			}
			if err := install(plan); err != nil {
				t.Fatal(err)
			}
			if _, err := f.db.Exec(`UPDATE workflow_dag_nodes SET input_digest=$2 WHERE graph_id=$1`, graph.ID, strings.Repeat("f", 64)); err == nil {
				t.Fatal("installed graph accepted an update")
			}
			for range expected.FirstShotCount {
				job, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "video"}}, 30*time.Second)
				if err != nil || !found {
					t.Fatal(found, err)
				}
				finishDAGNode(t, f, job, "succeeded")
			}
			if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
				_, err := workflow.ReconcileDAGTx(ctx, workflowstore.New(tx), f.wid, graph.ID)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			key := plan.Nodes[len(plan.Nodes)-1].Key
			v, result := publishFinalOutcomeNode(t, f, graph, key, !expected.IsSample())
			if v.ProductionRange != workProductionRange(expected) {
				t.Fatalf("wrong work source: %+v", v.ProductionRange)
			}
			if expected.IsSample() {
				if _, err := f.db.Exec(`INSERT INTO creation_task_final_outputs(workspace_id,scope_id,work_version_id,result_id,cycle) VALUES($1,$2,$3,$4,$5)`, f.wid, graph.RootJobID, v.ID, result.ID, graph.CurrentCycle); err == nil || !strings.Contains(err.Error(), "TASK_FINAL_SAMPLE_FORBIDDEN") {
					t.Fatal("sample could become an explicit final output", err)
				}
				assertSampleReviewOnly(t, f, v)
			}
			if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
				_, found, err := creationstore.New(tx, creationstore.References{}).FindFinalTaskOutput(ctx, f.wid, graph.RootJobID, graph.CurrentCycle)
				if found == expected.IsSample() {
					t.Fatal("default final output has wrong purpose")
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if got := reconcileTask(t, f, graph.Scope.TaskID, TaskOutcomeTrigger{}); (got.Status == "succeeded") == expected.IsSample() {
				t.Fatalf("wrong task outcome after composition: %+v", got)
			}
			if expected.IsSample() {
				var waiting bool
				if err := f.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM creation_task_waits WHERE workspace_id=$1 AND video_task_id=$2 AND kind='sample')`, f.wid, graph.Scope.TaskID).Scan(&waiting); err != nil || waiting {
					t.Fatal("sample with no composition binding opened an actionable wait", waiting, err)
				}
			}
		})
	}
}

func verifySampleQuoteHistory(t *testing.T, f admissionFixture, task, unit string) {
	t.Helper()
	ctx := context.Background()
	const legacyID = "legacy-sample-quote"
	var current MarketingTotalQuote
	err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		store := billingstore.New(tx)
		id, err := store.GenerationQuoteID(ctx, f.wid, unit)
		if err != nil {
			return err
		}
		row, err := store.ReadQuote(ctx, f.wid, id, false)
		if err != nil {
			return err
		}
		current, err = marketingQuoteView(row)
		if err != nil {
			return err
		}
		var scope marketingQuoteScope
		var snapshot map[string]json.RawMessage
		if err := json.Unmarshal(row.Scope, &scope); err != nil {
			return err
		}
		if err := json.Unmarshal(row.Snapshot, &snapshot); err != nil {
			return err
		}
		scope.Summary.SampleComposition = nil
		row.Scope, err = json.Marshal(scope)
		if err != nil {
			return err
		}
		snapshot["scope"] = row.Scope
		row.Snapshot, err = json.Marshal(snapshot)
		if err != nil {
			return err
		}
		row.ID, row.Key = kernel.NewID(), "quote:"+legacyID
		inserted, err := store.InsertQuote(ctx, f.wid, row)
		if err != nil {
			return err
		}
		if !inserted {
			return kernel.ErrConflict
		}
		view, err := marketingQuoteView(row)
		if err != nil {
			return err
		}
		if view.Summary.SampleComposition != nil {
			return errors.New("historical quote gained sample terms on read")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConfirmMarketingTotalQuote(ctx, f.session, f.wid, f.project, task, legacyID, "legacy-sample-confirmation"); !errors.Is(err, billing.ErrQuoteExpired) {
		t.Fatalf("unconfirmed historical sample must request a new reviewed quote: %v", err)
	}
	f.service.sampleProductionReady = false
	defer func() { f.service.sampleProductionReady = true }()
	replayed, err := f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, task, current.Summary.Digest, "m1-quote")
	if err != nil || !reflect.DeepEqual(replayed, current) {
		t.Fatalf("stored quote replay changed with current availability: %v", err)
	}
	if err := f.service.ConfirmMarketingTotalQuote(ctx, f.session, f.wid, f.project, task, current.QuoteID, "m1-confirm"); err != nil {
		t.Fatalf("committed confirmation could not recover its receipt: %v", err)
	}
}

func assertSampleReviewOnly(t *testing.T, f admissionFixture, v media.WorkVersion) {
	t.Helper()
	ctx := context.Background()
	output := readWorkOutput(t, f, v.ID)
	a := NewWorkAssessments(f.transactions, f.service, axesConfig())
	if _, err := a.RecordMachineReview(ctx, f.wid, axesInput(v, output, media.MachineReviewStream, "passed", "POLICY_CONFIRMED", 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RecordAdminDecision(ctx, axesAdmin(t, f), f.wid, axesInput(v, output, media.QualityStream, "passed", "CONFIRMED_FACTS_MATCH", 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RecordAcceptance(ctx, f.session, f.wid, f.project, axesInput(v, output, media.AcceptanceStream, "accepted", "EXPLICIT_ACCEPTANCE", 0)); err != nil {
		t.Fatal(err)
	}
	view, err := f.service.ReadWorkReviewVersion(ctx, f.session, f.wid, f.project, v.ID)
	if err != nil || !view.PlaybackRequestable || view.DeliveryRequestable {
		t.Fatalf("sample purpose lost in review view: %+v, %v", view, err)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := mediastore.New(tx)
		ref := media.WorkFileResource{ProjectID: v.ProjectID, TaskID: v.TaskID, WorkVersionID: v.ID, FileID: output.File.FileID, FileVersionID: output.File.VersionID, SHA256: output.File.SHA256}
		if _, err := media.RequireWorkFileAxesTx(ctx, store, f.wid, ref, media.WorkReviewPlayback); err != nil {
			return err
		}
		for _, use := range []media.WorkFilePurpose{media.WorkOriginalDownload, media.WorkExport, media.WorkMaterialReuse} {
			if _, err := media.RequireWorkFileAxesTx(ctx, store, f.wid, ref, use); !errors.Is(err, kernel.ErrForbidden) {
				t.Fatalf("accepted sample authorized %s: %v", use, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func syntheticSampleDAG(scope workflow.ProductionScope) workflow.DAGPlan {
	p := workflow.DAGPlan{}
	digest := strings.Repeat("a", 64)
	compose := workflow.DAGNodeSpec{Key: "compose", Kind: "compose", InputDigest: digest, SpecDigest: digest}
	if scope.IsSample() {
		compose.Key = workflow.SampleComposeNode
	}
	for i := range scope.FirstShotCount {
		key := m1NodeKey("video", i)
		p.Nodes = append(p.Nodes, workflow.DAGNodeSpec{Key: key, Kind: "video", InputDigest: digest, SpecDigest: digest})
		compose.Parents = append(compose.Parents, key)
	}
	p.Nodes = append(p.Nodes, compose)
	return p
}
