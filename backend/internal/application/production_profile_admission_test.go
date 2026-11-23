package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func publishAdmissionProfile(t *testing.T, f admissionFixture, name string) string {
	t.Helper()
	ctx := context.Background()
	actor, err := catalogtest.Admin(ctx, f.db, identity.NewID()+"@example.test")
	if err != nil {
		t.Fatal(err)
	}
	profile := catalog.StaticProductProfile()
	profile.Name = name
	raw, err := json.Marshal([]catalog.ProductionProfile{profile})
	if err != nil {
		t.Fatal(err)
	}
	version := identity.NewID()
	var number int
	err = f.db.QueryRow(`INSERT INTO platform_skill_versions(id,skill_id,version,workflow,display,inputs,confirmations,created_by,created_at,marketing_plan,production_profiles)
 SELECT $1,v.skill_id,s.latest_version+1,v.workflow,v.display,v.inputs,v.confirmations,$2,$3,v.marketing_plan,$4 FROM platform_skills s JOIN platform_skill_versions v ON v.id=s.published_version_id WHERE s.id=$5 RETURNING version`, version, actor, f.now(), raw, f.skillID).Scan(&number)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`INSERT INTO platform_skill_version_capabilities(skill_version_id,capability_id,position) SELECT $1,vc.capability_id,vc.position FROM platform_skill_version_capabilities vc JOIN platform_skills s ON s.published_version_id=vc.skill_version_id WHERE s.id=$2`, version, f.skillID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE platform_skill_versions SET state='published',published_by=$1,published_at=$2 WHERE id=$3`, actor, f.now(), version); err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE platform_skills SET latest_version=$1,published_version_id=$2,revision=revision+1 WHERE id=$3`, number, version, f.skillID); err != nil {
		t.Fatal(err)
	}
	return version
}

func profileView(t *testing.T, value any) *creation.ProductionProfileSource {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var view struct {
		Profile *creation.ProductionProfileSource `json:"productionProfile"`
	}
	if err = json.Unmarshal(raw, &view); err != nil {
		t.Fatal(err)
	}
	return view.Profile
}
func checkAdmissionProfile(t *testing.T, value any, version, name string) {
	t.Helper()
	source := profileView(t, value)
	profile := catalog.StaticProductProfile()
	profile.Name = name
	digest, err := catalog.ProductionProfileDigest(profile)
	if err != nil {
		t.Fatal(err)
	}
	if source == nil || source.SkillVersionID != version || source.Profile != profile || source.Digest != digest || source.CompilerRule != creation.ProductionProfileCompilerV1 {
		t.Errorf("exact accepted profile source missing/changed: %+v", source)
	}
}

func TestMarketingProfileAdmissionFreezesSourceAcrossPublicationAndDraftEdits(t *testing.T) {
	ctx := context.Background()
	var version string
	f, admitted, _ := m1GenerationFixtureWithInput(t, func(f admissionFixture, input *creation.InputContent) {
		version = publishAdmissionProfile(t, f, "原静物规范")
		key := "product-still"
		input.SkillVersionID = &version
		input.ProductionProfileKey = &key
	})
	request := func() creation.InputContent {
		var input creation.InputContent
		err := f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
			var e error
			input, e = f.creation.RequestInputTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, admitted.RequestID)
			return e
		})
		if err != nil {
			t.Fatal(err)
		}
		return input
	}
	checkAdmissionProfile(t, request(), version, "原静物规范")
	summary, err := f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if err != nil {
		t.Fatal(err)
	}
	checkAdmissionProfile(t, summary, version, "原静物规范")
	err = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		budget, found, e := billingstore.New(tx).ReadMarketingBudget(ctx, f.wid, admitted.VideoTaskID, false)
		if e != nil {
			return e
		}
		if !found {
			t.Fatal("missing marketing budget")
		}
		var frozen marketingQuoteScope
		if e = json.Unmarshal(budget.SourceScope, &frozen); e != nil {
			return e
		}
		checkAdmissionProfile(t, frozen.Summary, version, "原静物规范")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	original, err := f.creation.GetInput(ctx, f.session, f.wid, "m1-stage-input")
	if err != nil {
		t.Fatal(err)
	}
	revised := *original.Content
	unknown := "unknown"
	revised.ProductionProfileKey = &unknown
	if _, err = f.creation.SaveInput(ctx, f.session, f.wid, original.ID, creation.InputWrite{ExpectedRevision: original.Revision, Mode: original.Mode, Content: revised}); err != nil {
		t.Fatal(err)
	}
	current := publishAdmissionProfile(t, f, "后续静物规范")
	replay, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: original.ID, Revision: original.Revision, Key: "m1-send"})
	if err != nil || replay.RequestID != admitted.RequestID {
		t.Fatal("original send replay changed", replay, err)
	}
	checkAdmissionProfile(t, request(), version, "原静物规范")
	after, err := f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, admitted.VideoTaskID)
	if err != nil || after.Digest != summary.Digest {
		t.Fatal("publication changed frozen quote summary", after, err)
	}
	checkAdmissionProfile(t, after, version, "原静物规范")
	fresh := f.save(t, "new-profile-input", "新请求", "0")
	next, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: fresh.ID, Revision: fresh.Revision, Key: "new-profile-send"})
	if err != nil {
		t.Fatal(err)
	}
	newSummary, err := f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, next.VideoTaskID)
	if err != nil {
		t.Fatal(err)
	}
	checkAdmissionProfile(t, newSummary, current, "后续静物规范")
}

func TestMarketingProfileStopRejectsNewConfirmationWithoutCancelingConfirmedScope(t *testing.T) {
	for _, status := range []string{"disabled", "emergency_stopped"} {
		t.Run(status, func(t *testing.T) {
			ctx := context.Background()
			f, _, cfg := m1GenerationFixtureWithInput(t, func(f admissionFixture, input *creation.InputContent) {
				version := publishAdmissionProfile(t, f, "静物规范")
				key := "product-still"
				input.SkillVersionID = &version
				input.ProductionProfileKey = &key
			})
			draft := f.save(t, "profile-pending", "新规范请求", "0")
			pending, err := f.service.SubmitMarketingInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "profile-pending"})
			if err != nil {
				t.Fatal(err)
			}
			summary, err := f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, pending.VideoTaskID)
			if err != nil {
				t.Fatal(err)
			}
			quote, err := f.service.CreateMarketingTotalQuote(ctx, f.session, f.wid, f.project, pending.VideoTaskID, summary.Digest, "profile-pending-quote")
			if err != nil {
				t.Fatal(err)
			}
			posts := 0
			cfg.Client = &http.Client{Transport: m1RoundTrip(func(*http.Request) (*http.Response, error) { posts++; return m1ScriptResponse(t), nil })}
			handler, _, input := m1ScriptHandler(t, f, cfg)
			if _, err = f.db.Exec(`UPDATE platform_skills SET status=$1 WHERE id=$2`, status, f.skillID); err != nil {
				t.Fatal(err)
			}
			before := marketingStateSnapshot(t, f.db)
			if err = f.service.ConfirmMarketingTotalQuote(ctx, f.session, f.wid, f.project, pending.VideoTaskID, quote.QuoteID, "profile-stopped-confirm"); err == nil {
				t.Error("stopped skill admitted a new confirmation")
			}
			if _, err = f.service.SubmitMarketingInput(ctx, f.session, f.wid, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "profile-stopped-send"}); err == nil {
				t.Error("stopped skill admitted a new intent")
			}
			if _, err = f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, pending.VideoTaskID); err == nil {
				t.Error("stopped skill offered a new quote")
			}

			result, err := handler.Execute(ctx, input)
			if status == "disabled" {
				if err != nil || result.Publish == nil {
					t.Error("ordinary disable canceled already confirmed scope", err)
				}
			} else if err != nil || result.Deferral == nil {
				t.Error("emergency stop did not suspend confirmed scope", err)
			}
			wantPosts := 0
			if status == "disabled" {
				wantPosts = 1
			}
			if posts != wantPosts {
				t.Error("stop policy changed POST count", posts, wantPosts)
			}
			if after := marketingStateSnapshot(t, f.db); after != before {
				t.Error("rejected confirmation changed task, wallet or execution scope")
			}
		})
	}
}

func TestMarketingProfileAdmissionSerializesCurrentSkillStop(t *testing.T) {
	f := admissionFixtureFor(t)
	publishAdmissionProfile(t, f, "静物规范")
	draft := f.save(t, "profile-concurrent", "合成并发受理", "0")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	resume := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(resume) }) }
	defer release()
	entered := make(chan int, 1)
	refs := f.service.admissionReferences
	base := refs.Skill
	refs.Skill = func(ctx context.Context, tx *sql.Tx, id string) (catalog.DraftSkill, error) {
		out, err := base(ctx, tx, id)
		if err != nil {
			return out, err
		}
		var pid int
		if err = tx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			return out, err
		}
		entered <- pid
		select {
		case <-resume:
			return out, nil
		case <-ctx.Done():
			return out, ctx.Err()
		}
	}
	service := f.service.WithAdmissionReferences(refs)
	type outcome struct {
		result creation.Admission
		err    error
	}
	admitted := make(chan outcome, 1)
	in := creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: f.project, DraftID: draft.ID, Revision: draft.Revision, Key: "profile-concurrent"}
	go func() {
		result, err := service.SubmitMarketingInput(ctx, f.session, f.wid, in)
		admitted <- outcome{result, err}
	}()
	var sourcePID int
	select {
	case sourcePID = <-entered:
	case out := <-admitted:
		t.Fatal("admission ended before source barrier", out.err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	conn, err := f.db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	var stopPID int
	if err = conn.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&stopPID); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	go func() {
		_, e := conn.ExecContext(ctx, `UPDATE platform_skills SET status='emergency_stopped' WHERE id=$1`, f.skillID)
		stopped <- e
	}()
	for {
		select {
		case err := <-stopped:
			if err != nil {
				t.Fatal(err)
			}
			release()
			out := <-admitted
			if out.err == nil {
				t.Fatal("skill stop committed before unprotected admission, but a new request/task was accepted")
			}
			return
		default:
		}
		var blocked bool
		if err = f.db.QueryRowContext(ctx, `SELECT $1=ANY(pg_blocking_pids($2))`, sourcePID, stopPID).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("neither admission serialization nor stop completion observed", ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	release()
	out := <-admitted
	if out.err != nil {
		t.Fatal("skill locked first, but authorized admission did not commit", out.err)
	}
	if err = <-stopped; err != nil {
		t.Fatal(err)
	}
	in.Key = "profile-after-stop"
	if _, err = f.service.SubmitMarketingInput(ctx, f.session, f.wid, in); err == nil {
		t.Fatal("fresh intent accepted after serialized stop")
	}
	var tasks int
	if err = f.db.QueryRow(`SELECT count(*) FROM creation_video_tasks`).Scan(&tasks); err != nil || tasks != 1 {
		t.Fatal("serialized boundary changed accepted task count", tasks, err)
	}
}

func TestMarketingProfileDAGRecoveryKeepsConfirmedScopeThroughOrdinaryDisable(t *testing.T) {
	for _, status := range []string{"disabled", "emergency_stopped"} {
		t.Run(status, func(t *testing.T) {
			ctx := context.Background()
			f, admitted, _ := m1GenerationFixtureWithInput(t, func(f admissionFixture, input *creation.InputContent) {
				version := publishAdmissionProfile(t, f, "静物规范")
				key := "product-still"
				input.SkillVersionID = &version
				input.ProductionProfileKey = &key
			})
			leases := workflowstore.NewLeases(f.transactions)
			root, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
			if err != nil || !found {
				t.Fatal(found, err)
			}
			var graph workflow.DAG
			digest := strings.Repeat("a", 64)
			err = workflowstore.WithinLeaseTx(ctx, f.transactions, func(tx *sql.Tx) error {
				store := workflowstore.New(tx)
				_, e := workflow.CompleteJobTx(ctx, store, root.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, result workflow.JobResult) error {
					var e error
					graph, e = workflow.InstallDAGTx(ctx, store, result, workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{{Key: "local", Kind: "local_fixture", InputDigest: digest, SpecDigest: digest}}})
					return e
				})
				return e
			})
			if err != nil {
				t.Fatal(err)
			}
			node := claimDAGNode(t, leases)
			finishDAGNode(t, f, node, "failed")
			if err = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
				_, e := workflow.ReconcileDAGTx(ctx, workflowstore.New(tx), f.wid, graph.ID)
				return e
			}); err != nil {
				t.Fatal(err)
			}
			if out := reconcileTask(t, f, admitted.VideoTaskID, TaskOutcomeTrigger{}); out.Status != "failed" {
				t.Fatal("local failed graph did not fail its real confirmed task", out)
			}
			if _, err = f.db.Exec(`UPDATE platform_skills SET status=$1 WHERE id=$2`, status, f.skillID); err != nil {
				t.Fatal(err)
			}
			before := marketingStateSnapshot(t, f.db)
			action := DAGRecoveryInput{GraphID: graph.ID, ActionID: identity.NewID(), SourceCycle: 1}
			result, err := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, action, reusableLocalCheckpoint)
			var cycle, receipts int
			if status == "disabled" {
				if err != nil || result.TargetCycle != 2 {
					t.Fatal("ordinary disable blocked already confirmed DAG recovery", result, err)
				}
				again, e := f.dagRecovery().RecoverMerchant(ctx, f.transactions, f.session, f.wid, action, reusableLocalCheckpoint)
				if e != nil || again != result {
					t.Fatal("original recovery replay changed", again, e)
				}
			} else if err == nil {
				t.Fatal("emergency stop allowed DAG recovery")
			}
			if err = f.db.QueryRow(`SELECT current_cycle,(SELECT count(*) FROM workflow_dag_recoveries) FROM workflow_dags WHERE id=$1`, graph.ID).Scan(&cycle, &receipts); err != nil {
				t.Fatal(err)
			}
			if status == "emergency_stopped" && (cycle != 1 || receipts != 0 || marketingStateSnapshot(t, f.db) != before) {
				t.Fatal("rejected recovery changed original graph/receipts/task or wallet", cycle, receipts)
			}
			if status == "disabled" && (cycle != 2 || receipts != 1) {
				t.Fatal("recovery was not exact once", cycle, receipts)
			}
		})
	}
}
