package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"os/exec"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

// This invokes the registered repair handlers and real decoder/compositor.
// Only the provider boundary is synthetic; no native success is seeded here.
func TestM1RepairHandlersProduceNewWorkFromExactNewFrameWithoutExtraCredits(t *testing.T) {
	testRepairHandlersFromFrozenInput(t, nil)
}

func TestProfileCompilerRepairHandlersKeepFrozenSourceWithoutExtraCredits(t *testing.T) {
	testRepairHandlersFromFrozenInput(t, selectCompilerProfile(t))
}

func testRepairHandlersFromFrozenInput(t *testing.T, mutate func(admissionFixture, *creation.InputContent)) {
	t.Helper()
	testRepairHandlersWithMetering(t, mutate, m1MeteringFixture{VideoUnit: "second"})
}
func testRepairHandlersWithMetering(t *testing.T, mutate func(admissionFixture, *creation.InputContent), metering m1MeteringFixture) {
	t.Helper()
	f, cfg, admin, original, event := marketingRepairFixtureWithMetering(t, mutate, metering)
	ctx := context.Background()
	doc, e := f.creation.GetDocument(ctx, f.session, f.wid, f.project)
	if e != nil {
		t.Fatal(e)
	}
	originalReceipt := assertM1VideoMetering(t, f, original.TaskID, metering)
	if metering.LegacyQuantity {
		t.Log("verified immutable legacy shot completion before schema upgrade: quantity=6, native seconds=6")
		upgradeMeteringSchema(t, f)
		if after := assertM1VideoMetering(t, f, original.TaskID, metering); after != originalReceipt {
			t.Fatal("migration changed historical receipt")
		}
	}
	before := marketingRepairFinancialSnapshot(t, f)
	delete(before, "native")
	var p ai.ExecutionBudgetPolicy
	var used ai.ExecutionBudgetUsage
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var e error
		p, e = aistore.New(tx).ReadExecutionBudgetPolicy(ctx, cfg.Budget.Reference)
		if e != nil {
			return e
		}
		_, used, e = aistore.New(tx).LockExecutionBudget(ctx, p)
		return e
	}); e != nil {
		t.Fatal(e)
	}
	execution, e := startAuthorizedNativeRepairFixture(t, f, admin, original, event, "actual-local-repair-handlers", M1RepairNativePlan{Budget: p, Models: cfg.Models, ExpectedCalls: used.Calls, ExpectedMicros: used.Micros})
	if e != nil {
		t.Fatal("native repair authorization", e)
	}
	cfg.TaskID = execution.Run.VideoTaskID
	cfg.RepairID = execution.Receipt.Request.ID
	cfg.Budget = p
	pic := image.NewRGBA(image.Rect(0, 0, 928, 1664))
	for n := 0; n < len(pic.Pix); n += 4 {
		copy(pic.Pix[n:n+4], []byte{220, 25, 45, 255})
	}
	var encoded bytes.Buffer
	if e = png.Encode(&encoded, pic); e != nil {
		t.Fatal(e)
	}
	pngBytes := encoded.Bytes()
	sum := sha256.Sum256(pngBytes)
	wantFrameSHA := hex.EncodeToString(sum[:])
	videoBytes, e := exec.Command("docker", "run", "--rm", "--pull=never", "--network=none", "--read-only", cfg.Composition.Image, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "color=c=red:s=64x64:r=30", "-t", "6", "-an", "-c:v", "libx264", "-bf", "0", "-threads", "1", "-pix_fmt", "yuv420p", "-movflags", "frag_keyframe+empty_moov", "-f", "mp4", "pipe:1").Output()
	if e != nil {
		t.Fatal(e)
	}
	previous := cfg.Client.Transport
	var images, videos, scripts atomic.Int64
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost {
			cap := "image.generate"
			switch {
			case strings.Contains(r.URL.Path, "text-generation"):
				scripts.Add(1)
				return nil, errors.New("repair repeated script generation")
			case strings.Contains(r.URL.Path, "multimodal-generation"):
				images.Add(1)
			case strings.Contains(r.URL.Path, "video-synthesis"):
				videos.Add(1)
				cap = "video.image_to_video"
				body, e := io.ReadAll(r.Body)
				if e != nil {
					return nil, e
				}
				r.Body = io.NopCloser(bytes.NewReader(body))
				var request struct {
					Input struct {
						Media []struct {
							Type string `json:"type"`
							URL  string `json:"url"`
						} `json:"media"`
					} `json:"input"`
				}
				if e = json.Unmarshal(body, &request); e != nil {
					return nil, e
				}
				if len(request.Input.Media) != 1 || request.Input.Media[0].Type != "first_frame" {
					return nil, errors.New("video did not send exactly one first-frame input")
				}
				parts := strings.SplitN(request.Input.Media[0].URL, ",", 2)
				if len(parts) != 2 {
					return nil, errors.New("video did not send inline new frame")
				}
				raw, e := base64.StdEncoding.DecodeString(parts[1])
				if e != nil {
					return nil, e
				}
				if !bytes.Equal(raw, pngBytes) {
					return nil, errors.New("video borrowed the original frame")
				}
				var actual string
				if e = f.db.QueryRow(`SELECT frame_sha256 FROM creation_repair_frame_materializations WHERE workspace_id=$1 AND repair_id=$2`, f.wid, cfg.RepairID).Scan(&actual); e != nil || actual != wantFrameSHA {
					return nil, errors.New("video started before exact frame materialization")
				}
			default:
				return nil, errors.New("unexpected repair POST")
			}
			var admitted int
			if e := f.db.QueryRow(`SELECT count(*) FROM ai_repair_execution_consumptions u JOIN ai_execution_control_status c ON c.workspace_id=u.workspace_id AND c.attempt_id=u.attempt_id WHERE u.workspace_id=$1 AND u.repair_id=$2 AND u.capability_code=$3 AND c.item_key=$2::text AND c.admitted_at IS NOT NULL`, f.wid, cfg.RepairID, cap).Scan(&admitted); e != nil || admitted != 1 {
				return nil, errors.New("repair POST lacked committed scoped admission")
			}
		}
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "frame.png") {
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(pngBytes))}, nil
		}
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "repair-source.mp4") {
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(videoBytes))}, nil
		}
		response, e := previous.RoundTrip(r)
		if e != nil {
			return nil, e
		}
		raw, e := io.ReadAll(response.Body)
		response.Body.Close()
		if e != nil {
			return nil, e
		}
		text := strings.ReplaceAll(string(raw), "synthetic-preview-image", "synthetic-repair-handler-image")
		text = strings.ReplaceAll(text, "repair-source-submit", "synthetic-repair-handler-submit")
		text = strings.ReplaceAll(text, "repair-source-native-video", "synthetic-repair-handler-video")
		response.Body = io.NopCloser(strings.NewReader(text))
		return response, nil
	})}
	runtime, e := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	backend, e := NewTaskScopedWorkflowExecutionBackend(f.transactions, f.creation, f.wid, cfg.TaskID, f.now)
	if e != nil {
		t.Fatal(e)
	}
	runRepairSourceStage(t, backend, runtime, "stage_start")
	if e = runtime.Reconcile(ctx); e != nil {
		t.Fatal(e)
	}
	var frame WorkflowStageHandler
	for _, h := range runtime.Handlers {
		if h.Route.Kind == "keyframe" {
			frame = h
		}
	}
	job, found, e := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{frame.Route}, time.Minute)
	if e != nil || !found {
		t.Fatal(found, e)
	}
	in, e := backend.Load(ctx, job)
	if e != nil {
		t.Fatal(e)
	}
	result, e := frame.Execute(ctx, in)
	if e != nil {
		t.Fatal("repair image handler", e)
	}
	originalPublish := result.Publish
	fault := errors.New("synthetic repair frame publication fault")
	result.Publish = func(ctx context.Context, tx *sql.Tx, r workflow.JobResult) error {
		if e := originalPublish(ctx, tx, r); e != nil {
			return e
		}
		return fault
	}
	action := kernel.NewID()
	if e = backend.Complete(ctx, job, action, result); !errors.Is(e, fault) {
		t.Fatal("repair image fault", e)
	}
	var partial int
	if e = f.db.QueryRow(`SELECT (SELECT count(*) FROM creation_repair_frame_materializations WHERE repair_id=$1)+(SELECT count(*) FROM workflow_job_results WHERE job_id=$2)+(SELECT count(*) FROM creation_stage_publications WHERE job_id=$2)`, cfg.RepairID, job.JobID).Scan(&partial); e != nil || partial != 0 {
		t.Fatal("repair result partly committed", partial, e)
	}
	result, e = frame.Execute(ctx, in)
	if e != nil {
		t.Fatal("repair cached frame recovery", e)
	}
	if e = backend.Complete(ctx, job, action, result); e != nil {
		t.Fatal(e)
	}
	if e = backend.Complete(ctx, job, action, result); e != nil {
		t.Fatal("repair frame duplicate result", e)
	}
	if e = runtime.Reconcile(ctx); e != nil {
		t.Fatal("repair frame consumption", e)
	}
	runRepairSourceStage(t, backend, runtime, "video")
	if e = runtime.Reconcile(ctx); e != nil {
		t.Fatal("video reconcile", e)
	}
	var compose WorkflowStageHandler
	for _, h := range runtime.Handlers {
		if h.Route.Kind == "compose" {
			compose = h
		}
	}
	composeJob, found, e := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{compose.Route}, time.Minute)
	if e != nil || !found {
		t.Fatal("compose claim", found, e)
	}
	composeInput, e := backend.Load(ctx, composeJob)
	if e != nil {
		t.Fatal(e)
	}
	composed, e := compose.Execute(ctx, composeInput)
	if e != nil {
		t.Fatal("repair compose execute", e)
	}
	if _, e = f.db.Exec(`UPDATE merchant_users SET status='disabled' WHERE id=$1`, f.session.UserID); e != nil {
		t.Fatal(e)
	}
	composeAction := kernel.NewID()
	if e = backend.Complete(ctx, composeJob, composeAction, composed); !errors.Is(e, errM1GenerationSuspended) {
		t.Fatal("revoked repair composed output", e)
	}
	if _, e = f.db.Exec(`UPDATE merchant_users SET status='active' WHERE id=$1`, f.session.UserID); e != nil {
		t.Fatal(e)
	}
	if e = backend.Complete(ctx, composeJob, composeAction, composed); e != nil {
		t.Fatal("repair compose recovery", e)
	}
	if e = backend.Complete(ctx, composeJob, composeAction, composed); e != nil {
		t.Fatal("repair compose replay", e)
	}
	if e = runtime.Reconcile(ctx); e != nil {
		t.Fatal("compose reconcile", e)
	}
	if e = runtime.Reconcile(ctx); e != nil {
		t.Fatal("repair duplicate reconciliation", e)
	}
	after := marketingRepairFinancialSnapshot(t, f)
	delete(after, "native")
	if !reflect.DeepEqual(before, after) {
		t.Fatal("covered handlers changed original Credits")
	}
	session, _, e := f.auth.Login(ctx, identity.Merchant, "admission@example.test", "input-admission-fixture-only", "", "repair-restore")
	if e != nil {
		t.Fatal("restored merchant login", e)
	}
	f.session = session
	afterDoc, e := f.creation.GetDocument(ctx, f.session, f.wid, f.project)
	if e != nil || !reflect.DeepEqual(doc, afterDoc) {
		t.Fatal("repair changed original confirmation", e)
	}
	if scripts.Load() != 0 || images.Load() != 1 || videos.Load() != 1 {
		t.Fatal("repair repeated or added generation", scripts.Load(), images.Load(), videos.Load())
	}
	var works, originalWorks, completed, charged, axes int
	var state string
	if e = f.db.QueryRow(`SELECT (SELECT count(*) FROM work_versions WHERE video_task_id=$1),(SELECT count(*) FROM work_versions WHERE video_task_id=$2),(SELECT count(*) FROM billing_settlement_actions b JOIN billing_platform_repair_stages s ON s.workspace_id=b.workspace_id AND s.id::text=b.document->'Fact'->>'AuthorizationID' WHERE s.request_id=$3 AND b.kind='complete'),(SELECT count(*) FROM billing_settlement_actions b JOIN billing_platform_repair_stages s ON s.workspace_id=b.workspace_id AND s.id::text=b.document->'Fact'->>'AuthorizationID' WHERE s.request_id=$3 AND (b.charged<>0 OR b.released<>0 OR b.returned<>0 OR b.waived_credits<>0 OR b.document->>'MeteredQuantity'<>'0')),(SELECT count(*) FROM work_version_assessment_events e JOIN work_versions v ON v.workspace_id=e.workspace_id AND v.id=e.work_version_id WHERE v.video_task_id=$1 AND e.stream IN ('quality','acceptance')),(SELECT status FROM creation_video_tasks WHERE id=$1)`, cfg.TaskID, original.TaskID, cfg.RepairID).Scan(&works, &originalWorks, &completed, &charged, &axes, &state); e != nil || works != 1 || originalWorks != 1 || completed != 2 || charged != 0 || axes != 0 || state != "succeeded" {
		t.Fatal("repair final facts", works, originalWorks, completed, charged, axes, state, e)
	}
	assertM1RepairMetering(t, f, original.TaskID, cfg.RepairID, metering, originalReceipt)
	// A second authorized repair keeps an unknown original request occupied and
	// never retries it under a fresh POST, even after its actor is disabled.
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var e error
		_, used, e = aistore.New(tx).LockExecutionBudget(ctx, p)
		return e
	}); e != nil {
		t.Fatal(e)
	}
	unknown, e := startAuthorizedNativeRepairFixture(t, f, admin, original, event, "actual-local-repair-unknown", M1RepairNativePlan{Budget: p, Models: cfg.Models, ExpectedCalls: used.Calls, ExpectedMicros: used.Micros})
	if e != nil {
		t.Fatal(e)
	}
	unknownCfg := cfg
	unknownCfg.TaskID = unknown.Run.VideoTaskID
	unknownCfg.RepairID = unknown.Receipt.Request.ID
	var uncertainPosts atomic.Int64
	unknownCfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodPost || !strings.Contains(r.URL.Path, "multimodal-generation") {
			return nil, errors.New("unknown repair changed request channel")
		}
		uncertainPosts.Add(1)
		return nil, io.ErrUnexpectedEOF
	})}
	unknownRuntime, e := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, unknownCfg)
	if e != nil {
		t.Fatal(e)
	}
	unknownBackend, e := NewTaskScopedWorkflowExecutionBackend(f.transactions, f.creation, f.wid, unknownCfg.TaskID, f.now)
	if e != nil {
		t.Fatal(e)
	}
	runRepairSourceStage(t, unknownBackend, unknownRuntime, "stage_start")
	if e = unknownRuntime.Reconcile(ctx); e != nil {
		t.Fatal(e)
	}
	var unknownFrame WorkflowStageHandler
	for _, h := range unknownRuntime.Handlers {
		if h.Route.Kind == "keyframe" {
			unknownFrame = h
		}
	}
	uncertain, found, e := unknownBackend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{unknownFrame.Route}, time.Minute)
	if e != nil || !found {
		t.Fatal(e)
	}
	uncertainInput, e := unknownBackend.Load(ctx, uncertain)
	if e != nil {
		t.Fatal(e)
	}
	uncertainResult, e := unknownFrame.Execute(ctx, uncertainInput)
	if e != nil || uncertainResult.Deferral == nil {
		t.Fatal("unknown repair did not defer", e)
	}
	if e = unknownBackend.(WorkflowDeferralBackend).Defer(ctx, uncertain, kernel.NewID(), *uncertainResult.Deferral); e != nil {
		t.Fatal(e)
	}
	for n := 0; n < 3; n++ {
		if e = unknownRuntime.Reconcile(ctx); e != nil {
			t.Fatal("unknown reconciliation", e)
		}
	}
	if _, e = unknownFrame.Execute(ctx, uncertainInput); e == nil {
		t.Error("released repair owner ran again")
	}
	var attempts, holds, outputs int
	if e = f.db.QueryRow(`SELECT (SELECT count(*) FROM ai_attempts WHERE run_id=$1),(SELECT count(*) FROM ai_execution_control_status c JOIN ai_attempts a ON a.workspace_id=c.workspace_id AND a.id=c.attempt_id JOIN ai_execution_reservations r ON r.workspace_id=a.workspace_id AND r.attempt_id=a.id WHERE a.run_id=$1 AND c.native_state='unknown' AND c.close_reason='' AND c.item_key=$2::text),(SELECT count(*) FROM creation_stage_outputs WHERE task_id=$3)`, unknown.Run.ID, unknownCfg.RepairID, unknownCfg.TaskID).Scan(&attempts, &holds, &outputs); e != nil || attempts != 1 || holds != 1 || outputs != 0 || uncertainPosts.Load() != 1 {
		t.Fatal("unknown repair lost identity/hold or repeated", attempts, holds, outputs, uncertainPosts.Load(), e)
	}
	if _, e = f.db.Exec(`UPDATE merchant_users SET status='disabled' WHERE id=$1`, f.session.UserID); e != nil {
		t.Fatal(e)
	}
	if e = unknownRuntime.Reconcile(ctx); !errors.Is(e, errM1GenerationSuspended) {
		t.Fatal("revoked unknown repair maintenance", e)
	}
	if uncertainPosts.Load() != 1 {
		t.Fatal("revocation repeated an unknown POST")
	}

}

func TestM1RepairCancellationKeepsLateSupplierSuccessPrivate(t *testing.T) {
	for _, duringRetrieval := range []bool{false, true} {
		t.Run(fmt.Sprintf("during_retrieval_%t", duringRetrieval), func(t *testing.T) {
			m1RepairCanceledImage(t, duringRetrieval)
		})
	}
}

func m1RepairCanceledImage(t *testing.T, duringRetrieval bool) {
	t.Helper()
	f, cfg, admin, original, event := marketingRepairFixture(t)
	ctx := context.Background()
	before := marketingRepairFinancialSnapshot(t, f)
	delete(before, "native")
	var p ai.ExecutionBudgetPolicy
	var used ai.ExecutionBudgetUsage
	if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var e error
		p, e = aistore.New(tx).ReadExecutionBudgetPolicy(ctx, cfg.Budget.Reference)
		if e != nil {
			return e
		}
		_, used, e = aistore.New(tx).LockExecutionBudget(ctx, p)
		return e
	}); e != nil {
		t.Fatal(e)
	}
	execution, e := startAuthorizedNativeRepairFixture(t, f, admin, original, event, "actual-repair-canceled-response", M1RepairNativePlan{Budget: p, Models: cfg.Models, ExpectedCalls: used.Calls, ExpectedMicros: used.Micros})
	if e != nil {
		t.Fatal(e)
	}
	cfg.TaskID = execution.Run.VideoTaskID
	cfg.RepairID = execution.Receipt.Request.ID
	cfg.Budget = p
	previous := cfg.Client.Transport
	var posts atomic.Int64
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost {
			if !strings.Contains(r.URL.Path, "multimodal-generation") {
				return nil, errors.New("canceled repair used another channel")
			}
			posts.Add(1)
		}
		if (r.Method == http.MethodPost && !duringRetrieval) || (r.Method == http.MethodGet && duringRetrieval) {
			// Simulate an already accepted remote operation whose response races with
			// the local business cancellation. No remote cancel endpoint is invented.
			if e := f.transactions.WithinTx(r.Context(), func(tx *sql.Tx) error {
				var attempt string
				if e := tx.QueryRowContext(r.Context(), `SELECT id::text FROM ai_attempts WHERE workspace_id=$1 AND run_id=$2 AND capability_code='image.generate'`, f.wid, execution.Run.ID).Scan(&attempt); e != nil {
					return e
				}
				_, e := ai.StepRepairExecutionTx(r.Context(), aistore.New(tx), *cfg.Controls, p, cfg.RepairID, m1ExecutionProfile(cfg.WorkspaceID, cfg.TaskID, cfg.Models), ai.ExecutionControlOperation{ID: kernel.NewID(), WorkspaceID: f.wid, AttemptID: attempt, Kind: "cancel"})
				return e
			}); e != nil {
				return nil, e
			}
			if duringRetrieval {
				return nil, io.ErrUnexpectedEOF
			}
		}
		response, e := previous.RoundTrip(r)
		if e != nil {
			return nil, e
		}
		if r.Method == http.MethodPost {
			raw, e := io.ReadAll(response.Body)
			response.Body.Close()
			if e != nil {
				return nil, e
			}
			response.Body = io.NopCloser(strings.NewReader(strings.ReplaceAll(string(raw), "synthetic-preview-image", "synthetic-canceled-repair-image")))
		}
		return response, nil
	})}
	runtime, e := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	backend, e := NewTaskScopedWorkflowExecutionBackend(f.transactions, f.creation, f.wid, cfg.TaskID, f.now)
	if e != nil {
		t.Fatal(e)
	}
	runRepairSourceStage(t, backend, runtime, "stage_start")
	if e = runtime.Reconcile(ctx); e != nil {
		t.Fatal(e)
	}
	var handler WorkflowStageHandler
	for _, h := range runtime.Handlers {
		if h.Route.Kind == "keyframe" {
			handler = h
		}
	}
	job, found, e := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{handler.Route}, time.Minute)
	if e != nil || !found {
		t.Fatal(e)
	}
	input, e := backend.Load(ctx, job)
	if e != nil {
		t.Fatal(e)
	}
	result, e := handler.Execute(ctx, input)
	if duringRetrieval {
		// The native terminal result precedes this cancel request. The existing
		// control API leaves completed calls unchanged; retrieval failure must
		// remain a real error, without publishing or charging the repair.
		if !errors.Is(e, ai.ErrUnavailable) || result.Deferral != nil || result.Publish != nil {
			t.Fatal("completed native call hid its retrieval failure", e)
		}
		var native string
		var canceled, published int
		if err := f.db.QueryRow(`SELECT c.native_state,(SELECT count(*) FROM ai_execution_control_events e WHERE e.attempt_id=c.attempt_id AND e.kind IN ('cancel_requested','canceled')),(SELECT count(*) FROM creation_stage_publications p JOIN creation_stage_outputs o ON o.id=p.output_id WHERE o.task_id=$1) FROM ai_execution_control_status c JOIN ai_attempts a ON a.id=c.attempt_id WHERE a.run_id=$2`, cfg.TaskID, execution.Run.ID).Scan(&native, &canceled, &published); err != nil || native != "succeeded" || canceled != 0 || published != 0 || posts.Load() != 1 {
			t.Fatal("completed native cancel changed original facts", native, canceled, published, posts.Load(), err)
		}
		after := marketingRepairFinancialSnapshot(t, f)
		delete(after, "native")
		if !reflect.DeepEqual(before, after) {
			t.Fatal("failed retrieval changed original paid facts")
		}
		return
	}
	if e != nil || result.Deferral == nil || result.Publish != nil {
		t.Fatal("canceled repair published its late success", e)
	}
	if e = backend.(WorkflowDeferralBackend).Defer(ctx, job, kernel.NewID(), *result.Deferral); e != nil {
		t.Fatal(e)
	}
	if e = runtime.Reconcile(ctx); !errors.Is(e, errM1GenerationSuspended) {
		t.Fatal("repair cancellation did not end own task", e)
	}
	var native, closed, state string
	var published, bindings, works, reservations int
	if e = f.db.QueryRow(`SELECT c.native_state,c.close_reason,t.status,(SELECT count(*) FROM creation_stage_publications p JOIN creation_stage_outputs o ON o.workspace_id=p.workspace_id AND o.id=p.output_id WHERE o.task_id=$1),(SELECT count(*) FROM creation_repair_frame_materializations WHERE repair_id=$2),(SELECT count(*) FROM work_versions WHERE video_task_id=$1),(SELECT count(*) FROM ai_execution_reservations r JOIN ai_attempts a ON a.workspace_id=r.workspace_id AND a.id=r.attempt_id WHERE a.run_id=$3) FROM ai_execution_control_status c JOIN ai_attempts a ON a.workspace_id=c.workspace_id AND a.id=c.attempt_id JOIN creation_video_tasks t ON t.workspace_id=a.workspace_id AND t.id=$1 WHERE a.run_id=$3`, cfg.TaskID, cfg.RepairID, execution.Run.ID).Scan(&native, &closed, &state, &published, &bindings, &works, &reservations); e != nil || native != "succeeded" || closed != "canceled" || state != "canceled" || published != 0 || bindings != 0 || works != 0 || reservations != 1 || posts.Load() != 1 {
		t.Fatal("canceled repair source facts", native, closed, state, published, bindings, works, reservations, posts.Load(), e)
	}
	after := marketingRepairFinancialSnapshot(t, f)
	delete(after, "native")
	if !reflect.DeepEqual(before, after) {
		t.Fatal("repair cancellation changed original paid facts")
	}
}
