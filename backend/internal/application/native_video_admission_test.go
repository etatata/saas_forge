package application

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func TestM1VideoSecondsRejectsImplicitPaddingAndRounding(t *testing.T) {
	for _, tc := range []struct {
		milliseconds string
		seconds      int
	}{
		{"0", 0}, {"1000", 0}, {"1500", 0}, {"2000", 2},
		{"2500", 0}, {"6000", 6}, {"15000", 15}, {"15001", 0},
	} {
		t.Run(tc.milliseconds, func(t *testing.T) {
			actual, err := m1VideoSeconds(creation.StoryboardShot{StartMs: "0", EndMs: tc.milliseconds})
			if tc.seconds == 0 {
				if err == nil {
					t.Fatalf("unsupported %s ms silently planned as %d seconds", tc.milliseconds, actual)
				}
			} else if err != nil || actual != tc.seconds {
				t.Fatalf("%s ms: seconds=%d error=%v", tc.milliseconds, actual, err)
			}
		})
	}
}

func TestM1VideoHoldUsesExactNativeShotDuration(t *testing.T) {
	raw := json.RawMessage(`{"resolution":"720P"}`)
	g := &m1Generator{cfg: M1GenerationConfig{Models: map[string]M1ModelLimit{"video.image_to_video": {Model: "wan-approved", PerSecondMicros: 600000, SpecDigest: m1SpecDigest(raw)}}, Budget: ai.ExecutionBudgetPolicy{LimitMicros: 50000000}}}
	for _, tc := range []struct {
		endMs   string
		seconds int
		allowed bool
	}{{"6000", 6, true}, {"6000", 5, false}, {"5500", 6, false}, {"1000", 2, false}} {
		scope := m1GenerationScope{shot: creation.StoryboardShot{StartMs: "0", EndMs: tc.endMs}, attempt: ai.Attempt{AttemptInput: ai.AttemptInput{Selection: ai.AttemptSelection{CapabilityCode: "video.image_to_video", Model: "wan-approved"}}}, line: billing.QuoteLineSnapshot{QuoteLineSpec: billing.QuoteLineSpec{TierSpec: raw}}}
		amount, err := g.requestHold(scope, ai.EvidenceMetadata{Model: "wan-approved", Duration: tc.seconds, Resolution: "720P"})
		if tc.allowed {
			if err != nil || amount != 3600000 {
				t.Fatal("exact native duration cannot reserve its fixed cost", amount, err)
			}
		} else if !errors.Is(err, kernel.ErrInvalid) || amount != 0 {
			t.Fatal("different or implicitly rounded duration obtained a cost hold", tc, amount, err)
		}
	}
}

func TestM1ProductionPlanRejectsNativeDurationRegardlessOfCreditUnit(t *testing.T) {
	for _, unit := range []string{"second", "shot", "request"} {
		for _, first := range []string{"1000", "2500"} {
			t.Run(unit+"/"+first, func(t *testing.T) {
				content := nativeAdmissionContent(first)
				version := "00000000-0000-4000-8000-000000000001"
				for i := range content.Shots {
					content.Shots[i].KeyframeVersionID = &version
				}
				digest, err := creation.ValidateStoryboardContent(content)
				if err != nil {
					t.Fatal("editor timeline must remain valid", err)
				}
				line := billing.QuoteLineSnapshot{QuoteLineSpec: billing.QuoteLineSpec{CapabilityCode: "video.image_to_video", Unit: unit, MaxQuantity: "20", CapabilitySpec: catalogtest.ExecutionSpec("video.image_to_video"), TierSpec: json.RawMessage(`{"resolution":"720P"}`)}}
				if _, err = m1ProductionPlan(creation.StoryboardDocument{Content: content, Digest: digest, Confirmed: true}, []billing.QuoteLineSnapshot{line}); err == nil {
					t.Fatal("DAG accepted a timeline that the provider request binder rejects")
				}
			})
		}
	}
}

func TestM1FrozenVideoPlanRetainsOriginalDigestsWithoutAllowingNewPost(t *testing.T) {
	c := nativeAdmissionContent("2500")
	v := "00000000-0000-4000-8000-000000000001"
	for i := range c.Shots {
		c.Shots[i].KeyframeVersionID = &v
	}
	const digest = "35a983879ae41a1ccb0e5bc7247ee7559c746b17c47471c02bcc2833d97c4797"
	doc := creation.StoryboardDocument{Content: c, Digest: digest, Confirmed: true}
	line := billing.QuoteLineSnapshot{QuoteLineSpec: billing.QuoteLineSpec{CapabilityCode: "video.image_to_video", Unit: "second", MaxQuantity: "7", CapabilitySpec: catalogtest.ExecutionSpec("video.image_to_video"), TierSpec: json.RawMessage(`{"resolution":"720P"}`)}}
	plan, err := m1FrozenProductionPlan(doc, []billing.QuoteLineSnapshot{line})
	expected := workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{
		{Key: "video_0", Kind: "video", InputDigest: "a41c0841b2e6be2f0d5b07298992636e3569b902ecc68b406885b100624ac200", SpecDigest: "d8deca7f8b5c5b80810d858cefce59adc9216a30681587ce945a5f8999ddbaaa", Parents: []string{}},
		{Key: "video_1", Kind: "video", InputDigest: "0f0c09aebd2475140ad46d351230ee118ccc6ec5f113c12699a0ae60218ecb13", SpecDigest: "d8deca7f8b5c5b80810d858cefce59adc9216a30681587ce945a5f8999ddbaaa", Parents: []string{}},
		{Key: "compose", Kind: "compose", InputDigest: "2bd25209da8af15491d505e8032a24f78d40101faf50be7e2074c4a6a51cca91", SpecDigest: "a91d89646bf1dad05163258f9379baed08217aab7196240b021718a7159558cb", Parents: []string{"video_0", "video_1"}},
	}}
	if err != nil || !reflect.DeepEqual(plan, expected) {
		t.Fatalf("frozen graph identity changed: %+v %v", plan, err)
	}
	if _, err = m1ProductionPlan(doc, []billing.QuoteLineSnapshot{line}); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("frozen compatibility granted a new plan", err)
	}
	scope := m1GenerationScope{shot: c.Shots[0]}
	if _, err = m1RecoveryVideoSeconds(scope); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("unsubmitted attempt used legacy rounding", err)
	}
	scope.history = []ai.SubmissionObservation{{State: "unknown"}}
	if _, err = m1RecoveryVideoSeconds(scope); !errors.Is(err, ai.ErrSubmissionUnknown) {
		t.Fatal("unknown submission was reinterpreted as a new duration failure", err)
	}
	scope.externalID = "original-provider-task"
	if seconds, err := m1RecoveryVideoSeconds(scope); err != nil || seconds != 3 {
		t.Fatal("existing provider identity lost original duration", seconds, err)
	}
}

func nativeAdmissionContent(first string) creation.StoryboardContent {
	c := m1ScriptTemplate(catalog.MarketingPlan{DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", MaxShots: 2, MaxKeyframes: 2}, "CN")
	c.Shots[0].EndMs = first
	c.Shots[1].StartMs = first
	return c
}

func TestM1ProductionPlanUsesActualShotsAgainstFrozenNativeSet(t *testing.T) {
	var spec struct {
		Execution catalog.ExecutionConstraints `json:"execution"`
	}
	if err := json.Unmarshal(catalogtest.ExecutionSpec("video.image_to_video"), &spec); err != nil {
		t.Fatal(err)
	}
	spec.Execution.Seconds = catalog.NumberConstraint{State: "set", Values: []int{2, 4, 6}}
	raw, _ := json.Marshal(spec)
	line := billing.QuoteLineSnapshot{QuoteLineSpec: billing.QuoteLineSpec{CapabilityCode: "video.image_to_video", Unit: "shot", MaxQuantity: "2", CapabilitySpec: raw, TierSpec: json.RawMessage(`{"resolution":"720P"}`)}}
	version := "00000000-0000-4000-8000-000000000001"
	for _, first := range []string{"3000", "2000"} {
		content := nativeAdmissionContent(first)
		for i := range content.Shots {
			content.Shots[i].KeyframeVersionID = &version
		}
		digest, err := creation.ValidateStoryboardContent(content)
		if err != nil {
			t.Fatal(err)
		}
		_, err = m1ProductionPlan(creation.StoryboardDocument{Content: content, Digest: digest, Confirmed: true}, []billing.QuoteLineSnapshot{line})
		if first == "3000" && !errors.Is(err, catalog.ErrExecutionViolation) || first == "2000" && err != nil {
			t.Fatal("plan ignored actual native durations", first, err)
		}
	}
}

func TestM1RepairPlanRejectsLegacyDurationBeforeCreatingGraph(t *testing.T) {
	c := storyboardContent()
	c.DurationMs, c.Shots[0].EndMs = "5500", "5500"
	v := "00000000-0000-4000-8000-000000000001"
	c.Shots[0].KeyframeVersionID = &v
	digest, err := creation.ValidateStoryboardContent(c)
	if err != nil {
		t.Fatal(err)
	}
	scope := m1RepairScope{document: creation.StoryboardDocument{Content: c, Digest: digest, Confirmed: true}, authority: ai.RepairExecutionAuthority{Stages: []ai.RepairExecutionStage{
		{Selection: ai.AttemptSelection{CapabilityCode: "image.generate"}},
		{Selection: ai.AttemptSelection{CapabilityCode: "video.image_to_video"}},
	}}}
	lines := []billing.QuoteLineSnapshot{
		{QuoteLineSpec: billing.QuoteLineSpec{CapabilityCode: "image.generate", Unit: "image", MaxQuantity: "1", TierSpec: json.RawMessage(`{"width":928,"height":1664}`)}},
		{QuoteLineSpec: billing.QuoteLineSpec{CapabilityCode: "video.image_to_video", Unit: "second", MaxQuantity: "6", CapabilitySpec: catalogtest.ExecutionSpec("video.image_to_video"), TierSpec: json.RawMessage(`{"resolution":"720P"}`)}},
	}
	if _, err = m1RepairPlan(scope, lines); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("old authorization created a new implicitly rounded repair graph", err)
	}
	if plan, err := m1FrozenRepairPlan(scope, lines); err != nil || len(plan.Nodes) != 3 {
		t.Fatal("existing graph can no longer verify its original identity", err)
	}
}

func TestM1NativeAdmissionRejectsNewRepairGraphFromOldFractionalAuthority(t *testing.T) {
	f, cfg, admin, version, event := nativeVideoHistorySourceFixture(t)
	ctx := context.Background()
	const business = "old-fractional-repair-authority"
	execution, err := startNativeRepairFixture(t, f, admin, version, event, business)
	if err != nil {
		t.Fatal(err)
	}
	var plan M1RepairNativePlan
	var legacy ai.RepairExecutionAuthority
	err = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := aistore.New(tx)
		p, err := store.ReadExecutionBudgetPolicy(ctx, cfg.Budget.Reference)
		if err != nil {
			return err
		}
		_, used, err := store.LockExecutionBudget(ctx, p)
		if err != nil {
			return err
		}
		plan = M1RepairNativePlan{Budget: p, Models: cfg.Models, ExpectedCalls: used.Calls, ExpectedMicros: used.Micros}
		legacy = ai.RepairExecutionAuthority{ID: execution.Receipt.Request.ID, WorkspaceID: f.wid, TaskID: execution.Run.VideoTaskID, RequestID: execution.Run.RequestID, RunID: execution.Run.ID, UnitID: execution.Run.UnitID, Reference: p.Reference, ProfileDigest: m1ExecutionProfile(f.wid, execution.Run.VideoTaskID, cfg.Models), SourceDigest: execution.Receipt.Request.Source.ScopeDigest, CompilerRule: "shot-compiler-v1", ExpectedCalls: used.Calls, ExpectedMicros: used.Micros}
		outputs, err := creationstore.New(tx, creationstore.References{}).ListTaskStageOutputs(ctx, f.wid, version.TaskID)
		if err != nil {
			return err
		}
		for n, kind := range []string{"keyframe", "video"} {
			for _, pub := range outputs {
				if pub.Output.Kind != kind {
					continue
				}
				attempt, found, err := store.FindAttempt(ctx, f.wid, pub.Output.JobID, 1)
				if err != nil {
					return err
				}
				if !found {
					return kernel.ErrNotFound
				}
				legacy.Stages = append(legacy.Stages, ai.RepairExecutionStage{Selection: attempt.Selection, VerificationID: attempt.Metadata.ExecutionVerificationID, ConstraintsDigest: attempt.Metadata.ExecutionConstraintsDigest, MaxMicros: []int64{200000, 3600000}[n]})
			}
		}
		// Import a pre-existing exact authority through its owner. The public
		// issuer below still rechecks the original source on receipt replay.
		return ai.AuthorizeRepairExecutionTx(ctx, store, p, legacy, func(context.Context, ai.RepairExecutionAuthority) error { return nil })
	})
	if err != nil {
		t.Fatal(err)
	}
	again, err := startAuthorizedNativeRepairFixture(t, f, admin, version, event, business, plan)
	if err != nil || !reflect.DeepEqual(again, execution) {
		t.Fatal("original fractional authority no longer replays", err)
	}
	before := nativeAdmissionFacts(t, f)
	if _, err = startAuthorizedNativeRepairFixture(t, f, admin, version, event, "new-fractional-authority", plan); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("new repair acquired fractional native authority", err)
	}
	if after := nativeAdmissionFacts(t, f); !reflect.DeepEqual(before, after) {
		t.Fatal("rejected repair authorization changed original facts")
	}
	cfg.TaskID, cfg.RepairID, cfg.Budget = execution.Run.VideoTaskID, legacy.ID, plan.Budget
	providerCalls := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) {
		providerCalls++
		return nil, errors.New("new fractional repair graph attempted provider I/O")
	})}
	g, err := newM1Generator(f.transactions, f.creation, f.service.assets, cfg)
	if err != nil {
		t.Fatal(err)
	}
	backend, err := NewTaskScopedWorkflowExecutionBackend(f.transactions, f.creation, f.wid, cfg.TaskID, f.now)
	if err != nil {
		t.Fatal(err)
	}
	job, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, time.Minute)
	if err != nil || !found {
		t.Fatal("old repair root cannot be claimed", found, err)
	}
	input, err := backend.Load(ctx, job)
	if err != nil {
		t.Fatal(err)
	}
	before = nativeAdmissionFacts(t, f)
	if _, err = g.repairRoot(ctx, input); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("old authority created an unsupported new repair graph", err)
	}
	if providerCalls != 0 || !reflect.DeepEqual(before, nativeAdmissionFacts(t, f)) {
		t.Fatal("rejected repair root created calls, attempts, jobs or money facts", providerCalls)
	}
	var graphs, attempts, authorities, requests int
	err = f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_dags WHERE root_job_id=$1),(SELECT count(*) FROM ai_attempts WHERE run_id=$2),(SELECT count(*) FROM ai_repair_execution_authorities),(SELECT count(*) FROM ops_platform_repair_requests)`, job.JobID, job.RunID).Scan(&graphs, &attempts, &authorities, &requests)
	if err != nil || graphs != 0 || attempts != 0 || authorities != 1 || requests != 1 {
		t.Fatal("rejected new repair work left responsibility or native artifacts", graphs, attempts, authorities, requests, err)
	}
	// Import the old installed graph after proving new roots are rejected. A
	// fresh frame attempt must not borrow its compatibility path to make a POST.
	var frozen workflow.DAGPlan
	err = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		scope, err := g.readRepairScope(ctx, tx, input)
		if err != nil {
			return err
		}
		budget, _, err := billingstore.New(tx).ReadMarketingBudget(ctx, f.wid, scope.origin.SourceTaskID, false)
		if err != nil {
			return err
		}
		frozen, err = m1FrozenRepairPlan(scope, budget.Lines)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = backend.Complete(ctx, job, kernel.NewID(), WorkflowStageResult{Status: "succeeded", Publish: func(ctx context.Context, tx *sql.Tx, result workflow.JobResult) error {
		_, err := workflow.InstallDAGTx(ctx, workflowstore.New(tx), result, frozen)
		return err
	}}); err != nil {
		t.Fatal("cannot import original repair graph", err)
	}
	if err = g.reconcileGraphs(ctx); err != nil {
		t.Fatal(err)
	}
	frame, found, err := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "keyframe"}}, time.Minute)
	if err != nil || !found {
		t.Fatal("old graph has no frame to test", found, err)
	}
	frameInput, err := backend.Load(ctx, frame)
	if err != nil {
		t.Fatal(err)
	}
	before = nativeAdmissionFacts(t, f)
	financial := marketingRepairFinancialSnapshot(t, f)
	if _, err = g.keyframe(ctx, frameInput); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("installed old graph authorized a fresh frame before rejecting its video", err)
	}
	if providerCalls != 0 || !reflect.DeepEqual(before, nativeAdmissionFacts(t, f)) || !reflect.DeepEqual(financial, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("old graph created a new attempt, cost hold or POST", providerCalls)
	}
}

func TestStoryboardNativeAdmissionRejectsBeforeQuoteOrQueue(t *testing.T) {
	for _, unit := range []string{"second", "shot", "request"} {
		t.Run(unit, func(t *testing.T) {
			f, admitted, _ := m1GenerationFixtureWithMetering(t, nil, func(p *catalog.MarketingPlan) {
				p.MaxShots, p.MaxKeyframes = 2, 2
			}, m1MeteringFixture{VideoUnit: unit})
			completeSyntheticPreview(t, f, admitted.VideoTaskID, nil)
			ctx := context.Background()
			revision := "0"
			for _, first := range []string{"1000", "2500", "2000"} {
				doc, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: revision, ExpectedProjectRevision: "0", Content: nativeAdmissionContent(first)})
				if err != nil {
					t.Fatal("editing valid millisecond timeline failed", err)
				}
				doc, err = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0"})
				if err != nil {
					t.Fatal(err)
				}
				revision = doc.Revision
				input := StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0", Key: "native-" + first}
				before := nativeAdmissionFacts(t, f)
				quote, quoteErr := f.service.PrepareStoryboardBudgetQuote(ctx, f.session, f.wid, f.project, input)
				release, releaseErr := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, input)
				if first != "2000" {
					if !errors.Is(quoteErr, kernel.ErrInvalid) || !errors.Is(releaseErr, kernel.ErrInvalid) {
						t.Fatalf("unsupported %s ms reached quote/queue: quoteID=%s err=%v releaseID=%s err=%v", first, quote.QuoteID, quoteErr, release.ID, releaseErr)
					}
					if after := nativeAdmissionFacts(t, f); !reflect.DeepEqual(after, before) {
						t.Fatalf("rejected timeline changed money or execution: before=%+v after=%+v", before, after)
					}
				} else if quoteErr != nil || releaseErr != nil || quote.AdditionalCredits != "0" || release.ID == "" {
					t.Fatalf("supported unequal 2/4-second shots rejected: quote=%+v err=%v release=%+v err=%v", quote, quoteErr, release, releaseErr)
				}
			}
		})
	}
}

func nativeAdmissionFacts(t *testing.T, f admissionFixture) []string {
	t.Helper()
	var facts []string
	for _, query := range []string{
		`SELECT coalesce(jsonb_agg(to_jsonb(u) ORDER BY u.id),'[]')::text FROM billing_units u WHERE workspace_id=$1`,
		`SELECT coalesce(jsonb_agg(to_jsonb(w) ORDER BY w.id),'[]')::text FROM billing_wallets w WHERE workspace_id=$1`,
		`SELECT coalesce(jsonb_agg(to_jsonb(l) ORDER BY l.id),'[]')::text FROM billing_ledger l WHERE workspace_id=$1`,
		`SELECT coalesce(jsonb_agg(to_jsonb(b) ORDER BY b.id),'[]')::text FROM billing_marketing_budgets b WHERE workspace_id=$1`,
		`SELECT coalesce(jsonb_agg(to_jsonb(g) ORDER BY g.budget_id,g.unit_id),'[]')::text FROM billing_marketing_grants g WHERE workspace_id=$1`,
		`SELECT coalesce(jsonb_agg(to_jsonb(r) ORDER BY r.id),'[]')::text FROM workflow_runs r WHERE workspace_id=$1`,
		`SELECT coalesce(jsonb_agg(to_jsonb(g) ORDER BY g.id),'[]')::text FROM workflow_dags g WHERE workspace_id=$1`,
		`SELECT coalesce(jsonb_agg(to_jsonb(j) ORDER BY j.id),'[]')::text FROM workflow_jobs j WHERE workspace_id=$1`,
		`SELECT coalesce(jsonb_agg(to_jsonb(o) ORDER BY o.id),'[]')::text FROM workflow_outbox o WHERE workspace_id=$1`,
		`SELECT coalesce(jsonb_agg(to_jsonb(a) ORDER BY a.id),'[]')::text FROM ai_attempts a WHERE workspace_id=$1`,
	} {
		var value string
		if err := f.db.QueryRow(query, f.wid).Scan(&value); err != nil {
			t.Fatal(err)
		}
		facts = append(facts, value)
	}
	return facts
}

func TestStoryboardNativeAdmissionChecksActualShotsAgainstFrozenSet(t *testing.T) {
	var spec struct {
		Execution catalog.ExecutionConstraints `json:"execution"`
	}
	if err := json.Unmarshal(catalogtest.ExecutionSpec("video.image_to_video"), &spec); err != nil {
		t.Fatal(err)
	}
	spec.Execution.Seconds = catalog.NumberConstraint{State: "set", Values: []int{2, 4, 6}}
	raw, _ := json.Marshal(spec)
	f, admitted, _ := m1GenerationFixtureWithMetering(t, nil, nil, m1MeteringFixture{VideoUnit: "shot", VideoSpec: raw})
	completeSyntheticPreview(t, f, admitted.VideoTaskID, nil)
	ctx := context.Background()
	// The original one-shot six-second plan is supported. An edited three-second
	// shot is a valid document and fits coverage, but is outside the frozen set.
	doc, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: storyboardContent()})
	if err != nil {
		t.Fatal(err)
	}
	doc, err = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0"})
	if err != nil {
		t.Fatal(err)
	}
	in := StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0", Key: "outside-frozen-seconds"}
	before := nativeAdmissionFacts(t, f)
	if _, err = f.service.PrepareStoryboardBudgetQuote(ctx, f.session, f.wid, f.project, in); !errors.Is(err, catalog.ErrExecutionViolation) {
		t.Fatal("quote ignored actual shot's frozen native set", err)
	}
	if _, err = f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, in); !errors.Is(err, catalog.ErrExecutionViolation) {
		t.Fatal("release ignored actual shot's frozen native set", err)
	}
	if after := nativeAdmissionFacts(t, f); !reflect.DeepEqual(before, after) {
		t.Fatal("unsupported native set changed money or execution")
	}
}

// Seed through the original owner ports to represent a receipt issued before
// the new admission gate. Restoring it must not re-plan or rewrite its snapshot.
func TestStoryboardNativeAdmissionRestoresOriginalReleaseBeforeNewValidation(t *testing.T) {
	f, admitted, _ := m1GenerationFixtureWithMetering(t, nil, func(p *catalog.MarketingPlan) { p.MaxShots, p.MaxKeyframes = 2, 2 }, m1MeteringFixture{VideoUnit: "shot"})
	ctx := context.Background()
	doc, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: nativeAdmissionContent("2500")})
	if err != nil {
		t.Fatal(err)
	}
	doc, err = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0"})
	if err != nil {
		t.Fatal(err)
	}
	in := StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0", Key: "old-fractional-release"}
	keyHash := sha256.Sum256([]byte(in.Key))
	requestRaw, _ := json.Marshal([]string{f.project, in.VideoTaskID, in.ExpectedRevision, in.ExpectedProjectRevision, in.QuoteID})
	requestHash := sha256.Sum256(requestRaw)
	action := workflow.StoryboardAction{ActorID: f.session.UserID, KeyDigest: fmtDigest(keyHash[:]), RequestDigest: fmtDigest(requestHash[:])}
	var original workflow.StoryboardProduction
	err = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		budget, found, err := billingstore.New(tx).ReadMarketingBudget(ctx, f.wid, admitted.VideoTaskID, true)
		if err != nil {
			return err
		}
		if !found {
			return kernel.ErrNotFound
		}
		raw, _ := json.Marshal(doc)
		original, err = workflow.ReleaseStoryboardTx(ctx, workflowstore.New(tx), workflow.StoryboardProduction{WorkspaceID: f.wid, ProjectID: f.project, VideoTaskID: admitted.VideoTaskID, BudgetID: budget.ID, Revision: doc.Revision, Digest: doc.Digest, Snapshot: raw}, budget.BaseUnitID, f.now(), action)
		if err == nil {
			original, _, err = workflowstore.New(tx).FindStoryboardProduction(ctx, f.wid, admitted.VideoTaskID, doc.Revision)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	before := nativeAdmissionFacts(t, f)
	replay, err := f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, in)
	if err != nil || replay.ID != original.ID || string(replay.Snapshot) != string(original.Snapshot) || replay.Digest != original.Digest {
		t.Fatalf("original release was reinterpreted: %+v %v", replay, err)
	}
	if after := nativeAdmissionFacts(t, f); !reflect.DeepEqual(before, after) {
		t.Fatal("receipt replay changed frozen money or execution facts")
	}
	in.Key = "another-key-for-old-command"
	replay, err = f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, in)
	if err != nil || replay.ID != original.ID || string(replay.Snapshot) != string(original.Snapshot) || replay.Digest != original.Digest {
		t.Fatal("same immutable release did not recover under a fresh action", err)
	}
	if after := nativeAdmissionFacts(t, f); !reflect.DeepEqual(before, after) {
		t.Fatal("fresh action recreated the old release or money facts")
	}
	// Recovery under a fresh action still belongs to the workflow owner. The
	// task/revision lookup must not permit a different source or funding identity.
	for _, field := range []string{"digest", "project", "budget"} {
		err = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
			budget, _, err := billingstore.New(tx).ReadMarketingBudget(ctx, f.wid, admitted.VideoTaskID, true)
			if err != nil {
				return err
			}
			changed := original
			switch field {
			case "digest":
				changed.Digest = m1Digest("different frozen document")
			case "project":
				changed.ProjectID = kernel.NewID()
			case "budget":
				changed.BudgetID = kernel.NewID()
			}
			action := workflow.StoryboardAction{ActorID: f.session.UserID, KeyDigest: m1Digest("different-" + field), RequestDigest: m1Digest(changed)}
			_, err = workflow.ReleaseStoryboardTx(ctx, workflowstore.New(tx), changed, budget.BaseUnitID, f.now(), action)
			return err
		})
		if !errors.Is(err, kernel.ErrConflict) {
			t.Fatal("recovery accepted a different immutable "+field, err)
		}
	}
	if after := nativeAdmissionFacts(t, f); !reflect.DeepEqual(before, after) {
		t.Fatal("rejected recovery identity changed money or execution")
	}
}

func TestStoryboardNativeAdmissionRestoresOriginalIncrementQuote(t *testing.T) {
	f, request, admitted, _ := confirmationFixture(t)
	ctx := context.Background()
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "legacy-increment-grant", 1000); err != nil {
		t.Fatal(err)
	}
	request.ID, request.Quantity, request.Scope = "legacy-total", "3", json.RawMessage(`{"kind":"marketing_total"}`)
	if _, err := f.service.CreateQuote(ctx, f.session, request); err != nil {
		t.Fatal(err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, request.ID, "legacy-total-confirm"); err != nil {
		t.Fatal(err)
	}
	c := storyboardContent()
	c.DurationMs, c.Shots[0].EndMs = "4500", "4500"
	doc, err := f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: c})
	if err != nil {
		t.Fatal(err)
	}
	doc, err = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0"})
	if err != nil {
		t.Fatal(err)
	}
	in := StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: doc.Revision, ExpectedProjectRevision: "0", Key: "old-fractional-increment"}
	var quoteID string
	err = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		store := billingstore.New(tx)
		budget, found, err := store.ReadMarketingBudget(ctx, f.wid, admitted.VideoTaskID, true)
		if err != nil {
			return err
		}
		if !found {
			return kernel.ErrNotFound
		}
		coverage, err := storyboardCoverage(budget, doc.Content)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(map[string]string{"kind": "marketing_increment", "budgetId": budget.ID, "budgetRevision": budget.Revision, "documentRevision": doc.Revision, "digest": doc.Digest})
		hash := sha256.Sum256(append(append([]byte(nil), raw...), []byte(in.Key)...))
		quoteID = "increment-" + fmtDigest(hash[:])
		return f.service.billing.CreateQuoteTx(ctx, store, f.wid, billing.QuoteSpec{ID: quoteID, RequestHash: fmtDigest(hash[:]), ProjectRef: f.project, ProjectRevision: 0, Scope: raw, Lines: coverage.Additional, ParameterSnapshot: budget.ParameterSnapshot}, f.now().Add(15*time.Minute))
	})
	if err != nil {
		t.Fatal(err)
	}
	before := nativeAdmissionFacts(t, f)
	quote, err := f.service.PrepareStoryboardBudgetQuote(ctx, f.session, f.wid, f.project, in)
	if err != nil || quote.QuoteID != quoteID || quote.AdditionalCredits != "15" {
		t.Fatal("original increment quote did not replay", quote.QuoteID, quote.AdditionalCredits, err)
	}
	in.Key = "new-fractional-increment"
	if _, err = f.service.PrepareStoryboardBudgetQuote(ctx, f.session, f.wid, f.project, in); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("new key recreated unsupported increment", err)
	}
	if after := nativeAdmissionFacts(t, f); !reflect.DeepEqual(before, after) {
		t.Fatal("legacy quote replay or new rejection changed original facts")
	}
}
