package application

import (
	"context"
	"database/sql"
	"net/http"
	"os"
	"strings"
	"testing"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/catalog"
	catalogreadmodel "dianying.local/backend/internal/catalog/readmodel"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/filevault"
)

func selectCompilerProfile(t *testing.T) func(admissionFixture, *creation.InputContent) {
	return func(f admissionFixture, in *creation.InputContent) {
		v := publishAdmissionProfile(t, f, "冻结的商品静物规范")
		k := "product-still"
		in.SkillVersionID = &v
		in.ProductionProfileKey = &k
	}
}

func TestProfileCompilerScriptAndFrameReuseOriginalSourceAfterPublication(t *testing.T) {
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("real decoder required")
	}
	f, _, cfg := m1GenerationFixtureWithInput(t, selectCompilerProfile(t))
	cfg.Validator = filevault.DockerValidator{Image: image}
	client := m1PreviewClient(t)
	posts := 0
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost {
			posts++
		}
		return client.Transport.RoundTrip(r)
	})}
	h, backend, in := m1ScriptHandler(t, f, cfg)
	ctx := context.Background()
	result, err := h.Execute(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	var rule, digest string
	if err = f.db.QueryRow(`SELECT compilation_rule,compilation_digest FROM ai_attempts WHERE job_id=$1`, in.Job.JobID).Scan(&rule, &digest); err != nil || rule != creation.ProductionProfileCompilerV1 || len(digest) != 64 {
		t.Fatal("missing profile proof", rule, digest, err)
	}
	publishAdmissionProfile(t, f, "后续发布不得替换冻结来源")
	replay, err := h.Execute(ctx, in)
	if err != nil || replay.Publish == nil || posts != 1 {
		t.Fatal("cached profile script reissued", posts, err)
	}
	if err = backend.Complete(ctx, in.Job, "11111111-1111-4111-8111-111111111111", result); err != nil {
		t.Fatal(err)
	}
	runtime, err := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
	if err != nil {
		t.Fatal(err)
	}
	runM1Stage(t, backend, runtime.Handlers, "keyframe")
	var frameRule, frameDigest string
	if err = f.db.QueryRow(`SELECT compilation_rule,compilation_digest FROM ai_attempts WHERE capability_code='image.generate'`).Scan(&frameRule, &frameDigest); err != nil || frameRule != rule || len(frameDigest) != 64 || posts != 2 {
		t.Fatal("frame lost original profile compilation", frameRule, posts, err)
	}
	var original string
	if err = f.db.QueryRow(`SELECT compilation_digest FROM ai_attempts WHERE job_id=$1`, in.Job.JobID).Scan(&original); err != nil || original != digest {
		t.Fatal("publication changed original proof", err)
	}
}

func TestProfileCompilerRejectsPreparedRuleOrDigestDriftWithoutPost(t *testing.T) {
	for _, rule := range []string{"", "compiler-future", creation.ProductionProfileCompilerV1} {
		t.Run(rule, func(t *testing.T) {
			f, _, cfg := m1GenerationFixtureWithInput(t, selectCompilerProfile(t))
			posts := 0
			cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) { posts++; return m1ScriptResponse(t), nil })}
			h, _, in := m1ScriptHandler(t, f, cfg)
			g, err := newM1Generator(f.transactions, f.creation, f.service.assets, cfg)
			if err != nil {
				t.Fatal(err)
			}
			err = g.within(context.Background(), func(ctx context.Context, tx *sql.Tx) error {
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
				digest := strings.Repeat("b", 64)
				if rule == "" {
					digest = ""
				}
				_, e = ai.PrepareAttemptTx(ctx, aistore.New(tx), ai.AttemptInput{WorkspaceID: in.Job.WorkspaceID, RunID: in.Job.RunID, JobID: in.Job.JobID, UnitID: scope.budget.BaseUnitID, Number: 1, Selection: ai.AttemptSelection(selection), Metadata: ai.AttemptMetadata{InputDigest: strings.Repeat("a", 64), CompilationRule: rule, CompilationDigest: digest}}, f.now())
				return e
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = h.Execute(context.Background(), in); err == nil || posts != 0 {
				t.Fatal("drift submitted", posts, err)
			}
			var count int
			if err = f.db.QueryRow(`SELECT count(*) FROM ai_attempts`).Scan(&count); err != nil || count != 1 {
				t.Fatal("rejection created an attempt", count, err)
			}
		})
	}
}

func TestProfileCompilerScriptDigestBindsProfileWithoutPromptOrScopeChanges(t *testing.T) {
	region := "CN"
	plan := catalog.MarketingPlan{DurationMs: "6000", AspectRatio: "9:16", Resolution: "720p", MaxShots: 1, MaxKeyframes: 1}
	scope := m1GenerationScope{plan: plan, line: billing.QuoteLineSnapshot{QuoteLineSpec: billing.QuoteLineSpec{CapabilityCode: "script.generate"}}}
	scope.input.Request = creation.InputContent{Prompt: "合成杯子", LicenseRegion: &region}
	if err := m1CompileScope(&scope, creation.ShotCompilerV1); err != nil {
		t.Fatal(err)
	}
	legacyPrompt, legacyDigest := scope.scriptPrompt, scope.compilationDigest
	p := catalog.StaticProductProfile()
	digest, err := catalog.ProductionProfileDigest(p)
	if err != nil {
		t.Fatal(err)
	}
	scope.input.Request.ProductionProfile = &creation.ProductionProfileSource{SkillVersionID: "11111111-1111-4111-8111-111111111111", Digest: digest, CompilerRule: creation.ProductionProfileCompilerV1, Profile: p}
	if err = m1CompileScope(&scope, creation.ProductionProfileCompilerV1); err != nil {
		t.Fatal(err)
	}
	first := scope.compilationDigest
	if legacyPrompt != scope.scriptPrompt || legacyDigest == first {
		t.Fatal("profile proof missing or baseline prompt changed")
	}
	scope.input.Request.ProductionProfile.SkillVersionID = "22222222-2222-4222-8222-222222222222"
	if err = m1CompileScope(&scope, creation.ProductionProfileCompilerV1); err != nil || scope.compilationDigest == first {
		t.Fatal("script digest omitted exact version", err)
	}
	content := m1ScriptTemplate(plan, region)
	if !m1ValidScriptWithProfile(content, content, plan, creation.ProductionProfileCompilerV1, scope.input.Request.ProductionProfile) {
		t.Fatal("profile candidate validation omitted source")
	}
	content.Shots[0].EndMs = "7000"
	if m1ValidScriptWithProfile(content, m1ScriptTemplate(plan, region), plan, creation.ProductionProfileCompilerV1, scope.input.Request.ProductionProfile) {
		t.Fatal("profile bypassed frozen timeline")
	}
}

func TestProfileCompilerProductionAndRepairKeepOriginalRule(t *testing.T) {
	f, _, admin, version, event := marketingRepairFixtureWithInput(t, selectCompilerProfile(t))
	var bad int
	if err := f.db.QueryRow(`SELECT count(*) FROM ai_attempts WHERE compilation_rule<>$1 OR length(compilation_digest)<>64`, creation.ProductionProfileCompilerV1).Scan(&bad); err != nil || bad != 0 {
		t.Fatal("production lost profile proof", bad, err)
	}
	publishAdmissionProfile(t, f, "新发布不能替换修复来源")
	repair, err := startNativeRepairFixture(t, f, admin, version, event, "profile-repair-rule")
	if err != nil {
		t.Fatal(err)
	}
	var rule string
	if err = f.db.QueryRow(`SELECT compiler_rule FROM workflow_platform_repair_commands WHERE run_id=$1`, repair.Run.ID).Scan(&rule); err != nil || rule != creation.ProductionProfileCompilerV1 {
		t.Fatal("repair replaced original compiler rule", rule, err)
	}
	var attempts int
	if err = f.db.QueryRow(`SELECT count(*) FROM ai_attempts`).Scan(&attempts); err != nil || attempts != 3 {
		t.Fatal("repair preparation invented native attempts", attempts, err)
	}
}

func TestProfileCompilerRevalidationInheritsOriginalStageRule(t *testing.T) {
	f, cfg, _, _, _ := marketingRepairFixtureWithInput(t, selectCompilerProfile(t), func(c *M1GenerationConfig) { c.Budget.InitialCalls = 4 })
	v, err := NewM1Revalidation(f.transactions, f.creation, f.service.assets, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = v.AmendBudget(context.Background(), "22222222-2222-4222-8222-222222222222", strings.Repeat("a", 64), 7); err != nil {
		t.Fatal(err)
	}
	cfg.Budget.MaxCalls = 9
	v, err = NewM1Revalidation(f.transactions, f.creation, f.service.assets, cfg)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := v.prepare(context.Background(), "image.generate")
	if err != nil || scope.attempt.Metadata.CompilationRule != creation.ProductionProfileCompilerV1 || scope.attempt.Metadata.CompilationDigest == "" {
		t.Fatal("revalidation lost frozen profile rule", err)
	}
	publishAdmissionProfile(t, f, "复验不得读取新发布规范")
	again, err := v.prepare(context.Background(), "image.generate")
	if err != nil || again.attempt != scope.attempt {
		t.Fatal("revalidation replaced original identity", err)
	}
}
