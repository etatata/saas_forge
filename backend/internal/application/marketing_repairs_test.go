package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/ai"
	aireadmodel "dianying.local/backend/internal/ai/readmodel"
	"dianying.local/backend/internal/assets"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	"dianying.local/backend/internal/ops"
	"dianying.local/backend/internal/testutil"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"github.com/pquerna/otp/totp"
)

// The source passes the registered pipeline and actual decoder/render. All
// provider responses are synthetic; preparing a repair performs no native I/O.
func marketingRepairFixture(t *testing.T, configure ...func(*M1GenerationConfig)) (admissionFixture, M1GenerationConfig, identity.Session, media.WorkVersion, media.AssessmentEvent) {
	return marketingRepairFixtureWithInput(t, nil, configure...)
}

func marketingRepairFixtureWithInput(t *testing.T, mutate func(admissionFixture, *creation.InputContent), configure ...func(*M1GenerationConfig)) (admissionFixture, M1GenerationConfig, identity.Session, media.WorkVersion, media.AssessmentEvent) {
	t.Helper()
	return marketingRepairFixtureWithMetering(t, mutate, m1MeteringFixture{VideoUnit: "second"}, configure...)
}
func marketingRepairFixtureWithMetering(t *testing.T, mutate func(admissionFixture, *creation.InputContent), metering m1MeteringFixture, configure ...func(*M1GenerationConfig)) (admissionFixture, M1GenerationConfig, identity.Session, media.WorkVersion, media.AssessmentEvent) {
	return marketingRepairFixtureWithHistory(t, mutate, metering, false, configure...)
}

func marketingRepairFixtureWithHistory(t *testing.T, mutate func(admissionFixture, *creation.InputContent), metering m1MeteringFixture, historical bool, configure ...func(*M1GenerationConfig)) (admissionFixture, M1GenerationConfig, identity.Session, media.WorkVersion, media.AssessmentEvent) {
	t.Helper()
	finishTotal := testutil.FixturePhase(t, "repair.source.total")
	defer finishTotal()
	image := os.Getenv("TEST_MEDIA_IMAGE")
	if image == "" {
		t.Skip("isolated media decoder required")
	}
	f, admitted, cfg := m1GenerationFixtureWithMetering(t, mutate, func(p *catalog.MarketingPlan) {
		if metering.LegacyQuantity {
			p.MaxShots = 6
		}
	}, metering)
	if len(configure) > 1 {
		t.Fatal("one repair source configuration expected")
	}
	if len(configure) == 1 {
		configure[0](&cfg)
	}
	cfg.Validator = filevault.DockerValidator{Image: image}
	f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), cfg.Objects, cfg.Validator, f.now)
	cfg.Composition = &media.CompositionRenderConfig{Directory: filepath.Join(t.TempDir(), "compose"), Image: image, Timeout: 45 * time.Second, MaxInputBytes: 64 << 20, MaxOutputBytes: 32 << 20, TemporaryBytes: 40 << 20}
	cfg.Composition.ObserveTiming = testutil.FixtureObserver(t, "compose.")
	raw, e := syntheticBlueVideo(t, image)
	if e != nil {
		t.Fatal(e)
	}
	preview := m1PreviewClient(t)
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		body := ""
		switch {
		case strings.Contains(r.URL.Path, "video-synthesis"):
			body = `{"request_id":"repair-source-submit","output":{"task_id":"repair-source-native-video","task_status":"PENDING"}}`
		case strings.Contains(r.URL.Path, "/tasks/"):
			body = `{"output":{"task_id":"repair-source-native-video","task_status":"SUCCEEDED","video_url":"https://dashscope-test.oss-accelerate.aliyuncs.com/repair-source.mp4"},"usage":{"duration":6,"input_video_duration":0,"output_video_duration":6,"video_count":1,"SR":720}}`
		case strings.HasSuffix(r.URL.Path, "repair-source.mp4"):
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(raw))}, nil
		default:
			return preview.Transport.RoundTrip(r)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	runtime, e := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
	if e != nil {
		t.Fatal(e)
	}
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation, f.now)
	ctx := context.Background()
	for _, kind := range []string{"stage_start", "keyframe"} {
		runRepairSourceStage(t, backend, runtime, kind)
		if e = runtime.Reconcile(ctx); e != nil {
			t.Fatal(e)
		}
	}
	doc, e := f.creation.GetDocument(ctx, f.session, f.wid, f.project)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: *doc.Content.Shots[0].KeyframeVersionID, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic-repair-frame"})
	if e != nil {
		t.Fatal(e)
	}
	finishAudio := testutil.FixturePhase(t, "repair.source.audio")
	var wav bytes.Buffer
	samples := 6 * 16000
	wav.WriteString("RIFF")
	_ = binary.Write(&wav, binary.LittleEndian, uint32(36+samples*2))
	wav.WriteString("WAVEfmt ")
	_ = binary.Write(&wav, binary.LittleEndian, uint32(16))
	_ = binary.Write(&wav, binary.LittleEndian, uint16(1))
	_ = binary.Write(&wav, binary.LittleEndian, uint16(1))
	_ = binary.Write(&wav, binary.LittleEndian, uint32(16000))
	_ = binary.Write(&wav, binary.LittleEndian, uint32(32000))
	_ = binary.Write(&wav, binary.LittleEndian, uint16(2))
	_ = binary.Write(&wav, binary.LittleEndian, uint16(16))
	wav.WriteString("data")
	_ = binary.Write(&wav, binary.LittleEndian, uint32(samples*2))
	for n := 0; n < samples; n++ {
		_ = binary.Write(&wav, binary.LittleEndian, int16(1200*math.Sin(2*math.Pi*440*float64(n)/16000)))
	}
	audio := wav.Bytes()
	audioSHA := sha256.Sum256(audio)
	upload, e := f.service.assets.Create(ctx, f.session, f.wid, assets.Input{Name: "repair-original.wav", ContentType: "audio/wav", ByteSize: int64(len(audio)), SHA256: hex.EncodeToString(audioSHA[:]), RightsBasis: "synthetic"}, "repair-original-audio")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.service.assets.Put(ctx, f.session, f.wid, upload.ID, bytes.NewReader(audio)); e != nil {
		t.Fatal(e)
	}
	upload, e = f.service.assets.Complete(ctx, f.session, f.wid, upload.ID)
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: upload.VersionID, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic-repair-original-audio"})
	if e != nil {
		t.Fatal(e)
	}
	finishAudio()
	doc.Content.AudioTracks = []creation.StoryboardAudio{{ID: "original-audio", FileVersionID: upload.VersionID, StartMs: "0", EndMs: "6000", OffsetMs: "0"}}
	if historical {
		doc.Content.DurationMs = "5500"
		doc.Content.Shots[0].EndMs = "5500"
		doc.Content.AudioTracks[0].EndMs = "5500"
	}
	doc, e = f.creation.SaveDocument(ctx, f.session, f.wid, f.project, creation.DocumentWrite{ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, Content: doc.Content})
	if e != nil {
		t.Fatal(e)
	}
	check, e := f.service.assets.RunProjectLicenseCheck(ctx, f.session, f.wid, f.project, doc.ProjectRevision)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.service.assets.ConfirmProjectLicenseCheck(ctx, f.session, f.wid, f.project, check.ID, doc.ProjectRevision); e != nil {
		t.Fatal(e)
	}
	doc, e = f.creation.ConfirmDocument(ctx, f.session, f.wid, f.project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision})
	if e != nil {
		t.Fatal(e)
	}
	kinds := []string{"storyboard_production", "video", "compose"}
	if historical {
		nativeVideoHistoryProduction(t, f, cfg, doc, raw, backend, runtime)
		kinds = []string{"compose"}
	} else if metering.LegacyQuantity {
		if e = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
			budget, found, err := billingstore.New(tx).ReadMarketingBudget(ctx, f.wid, admitted.VideoTaskID, true)
			if err != nil {
				return err
			}
			if !found {
				return kernel.ErrNotFound
			}
			return releaseHistoricalStoryboardTx(ctx, tx, f, doc, budget)
		}); e != nil {
			t.Fatal("release on historical metering schema", e)
		}
	} else if _, e = f.service.ReleaseStoryboardProduction(ctx, f.session, f.wid, f.project, StoryboardProductionInput{VideoTaskID: admitted.VideoTaskID, ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, Key: "repair-source-production"}); e != nil {
		t.Fatal(e)
	}
	for _, kind := range kinds {
		runRepairSourceStage(t, backend, runtime, kind)
		if kind == "video" && metering.LegacyQuantity {
			recordHistoricalVideoQuantity(t, f, cfg)
		}
		finishReconcile := func() {}
		if kind == "compose" {
			finishReconcile = testutil.FixturePhase(t, "compose.reconcile")
		}
		e = runtime.Reconcile(ctx)
		finishReconcile()
		if e != nil {
			t.Fatal(e)
		}
	}
	var version media.WorkVersion
	var output media.WorkOutput
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var id string
		if e := tx.QueryRow(`SELECT id::text FROM work_versions WHERE video_task_id=$1`, admitted.VideoTaskID).Scan(&id); e != nil {
			return e
		}
		var e error
		var found bool
		version, found, e = mediastore.New(tx).FindWorkVersion(ctx, f.wid, id)
		if e != nil {
			return e
		}
		if !found {
			return kernel.ErrNotFound
		}
		output, found, e = mediastore.New(tx).FindWorkOutput(ctx, f.wid, id)
		if e == nil && !found {
			return kernel.ErrNotFound
		}
		return e
	}); e != nil {
		t.Fatal(e)
	}
	admin := repairFreshAdmin(t, f)
	assessment := NewWorkAssessments(f.transactions, f.service, axesConfig())
	defect, e := assessment.RecordAdminDecision(ctx, admin, f.wid, axesInput(version, output, media.QualityStream, "defect", "PRODUCT_MISMATCH", 0))
	if e != nil {
		t.Fatal(e)
	}
	return f, cfg, admin, version, defect
}

func TestMarketingRepairPreservesOriginalAndPreparesCoveredTaskExactlyOnce(t *testing.T) {
	f, _, admin, original, defect := marketingRepairFixture(t)
	ctx := context.Background()
	before := marketingRepairFinancialSnapshot(t, f)
	repairs := NewMarketingRepairs(f.transactions, f.service, "synthetic-quality-v1")
	in := ops.PlatformRepairInput{WorkspaceID: f.wid, SourceWorkVersionID: original.ID, QualityEventID: defect.ID, BusinessRef: "product-repair-original"}
	first, e := repairs.Prepare(ctx, admin, in)
	if e != nil {
		t.Fatal(e)
	}
	if first.Effect.TaskID == original.TaskID || first.Effect.TaskID == "" || first.Effect.RequestID == original.RequestID || len(first.Effect.Stages) != 2 {
		t.Fatal("missing separate covered repair task", first)
	}
	again, e := repairs.Prepare(ctx, admin, in)
	if e != nil || !reflect.DeepEqual(first, again) {
		t.Fatal("repair replay changed original receipt", e)
	}
	after := marketingRepairFinancialSnapshot(t, f)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("repair changed Credits or native budget", before, after)
	}
	var requests, tasks, works, authorizations int
	var oldStatus, newStatus string
	if e = f.db.QueryRow(`SELECT (SELECT count(*) FROM creation_requests),(SELECT count(*) FROM creation_video_tasks),(SELECT count(*) FROM work_versions),(SELECT count(*) FROM billing_settlement_actions WHERE kind='repair'),(SELECT status FROM creation_video_tasks WHERE id=$1),(SELECT status FROM creation_video_tasks WHERE id=$2)`, original.TaskID, first.Effect.TaskID).Scan(&requests, &tasks, &works, &authorizations, &oldStatus, &newStatus); e != nil || requests != 2 || tasks != 2 || works != 1 || authorizations != 2 || oldStatus != "succeeded" || newStatus != "awaiting_confirmation" {
		t.Fatal(requests, tasks, works, authorizations, oldStatus, newStatus, e)
	}
	if e = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		store := creationstore.New(tx, creationstore.References{})
		a, e := f.creation.RequestInputTx(ctx, store, f.session, f.wid, original.RequestID)
		if e != nil {
			return e
		}
		b, e := f.creation.RequestInputTx(ctx, store, f.session, f.wid, first.Effect.RequestID)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(a, b) {
			t.Fatal("repair changed original private input")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if _, e = f.service.MarketingQuoteSummary(ctx, f.session, f.wid, f.project, first.Effect.TaskID); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("covered repair entered paid quote summary", e)
	}
	if e = f.transactions.WithWorkspaceTx(ctx, f.session, f.wid, func(tx *sql.Tx) error {
		_, e := f.creation.PrepareConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), f.session, f.wid, creation.IntentInput{ProjectRef: f.project, VideoTaskID: first.Effect.TaskID, Stage: "script"})
		return e
	}); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("covered repair accepted ordinary paid confirmation", e)
	}
	in.QualityEventID = kernel.NewID()
	if _, e = repairs.Prepare(ctx, admin, in); e == nil {
		t.Fatal("changed repair source replayed original key")
	}
}

func marketingRepairFinancialSnapshot(t *testing.T, f admissionFixture) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, x := range []struct{ name, query string }{
		{"wallet", `SELECT COALESCE(jsonb_agg(to_jsonb(x)),'[]')::text FROM billing_wallets x`},
		{"ledger", `SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY id),'[]')::text FROM billing_ledger x`},
		{"allocations", `SELECT COALESCE(jsonb_agg(to_jsonb(x) ORDER BY id),'[]')::text FROM billing_credit_allocations x`},
		{"native", `SELECT jsonb_build_object('calls',(SELECT count(*) FROM ai_execution_reservations),'cost',(SELECT COALESCE(sum(micros),0) FROM ai_execution_reservations))::text`},
	} {
		var value string
		if e := f.db.QueryRow(x.query).Scan(&value); e != nil {
			t.Fatal(e)
		}
		out[x.name] = value
	}
	return out
}

func runRepairSourceStage(t *testing.T, backend WorkflowExecutionBackend, runtime *M1MarketingRuntime, kind string, configs ...WorkflowWorkerConfig) {
	t.Helper()
	finishStage := testutil.FixturePhase(t, "repair.source.stage."+kind)
	defer finishStage()
	ctx := context.Background()
	config := WorkflowWorkerConfig{PollInterval: time.Millisecond, LeaseTTL: time.Minute, HeartbeatInterval: 100 * time.Millisecond, DatabaseTimeout: 5 * time.Second, JobTimeout: 2 * time.Minute, ShutdownTimeout: 5 * time.Second}
	if len(configs) == 1 {
		config = configs[0]
	}
	if len(configs) > 1 || !config.valid() {
		t.Fatal("invalid repair source worker configuration")
	}
	for _, handler := range runtime.Handlers {
		if handler.Route.Kind != kind {
			continue
		}
		for n := 0; n < 8; n++ {
			job, found, e := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{handler.Route}, config.LeaseTTL)
			if e != nil || !found {
				t.Fatal(kind, "claim", found, e)
			}
			results := make(chan WorkflowStageResult, 1)
			wrapped := handler
			wrapped.Execute = func(ctx context.Context, in WorkflowStageInput) (WorkflowStageResult, error) {
				result, err := handler.Execute(ctx, in)
				if kind == "compose" && result.Publish != nil && os.Getenv("TEST_FIXTURE_TIMING") == "true" {
					publish := result.Publish
					result.Publish = func(ctx context.Context, tx *sql.Tx, out workflow.JobResult) error {
						defer testutil.FixturePhase(t, "compose.publish_callback")()
						return publish(ctx, tx, out)
					}
				}
				results <- result
				return result, err
			}
			worker := WorkflowWorker{Backend: backend, Handlers: []WorkflowStageHandler{wrapped}, Config: config}
			runner, e := worker.runner()
			if e != nil {
				t.Fatal(kind, "worker", e)
			}
			// Use production heartbeat, cancellation and fenced publication rather
			// than holding an unrenewed lease across decoder/container work.
			if e = runner.step(ctx, job); e != nil {
				logM1StageLeaseFailure(t, backend, job)
				t.Fatal(kind, "execute", e)
			}
			result := <-results
			if result.Deferral == nil {
				return
			}
			wait := time.Until(result.Deferral.Until)
			if wait > time.Second {
				t.Fatal("unbounded fixture wait")
			}
			if wait > 0 {
				time.Sleep(wait + time.Millisecond)
			}
		}
		t.Fatal("source fixture exceeded finite native checks")
	}
	t.Fatal("missing source handler", kind)
}

func repairFreshAdmin(t *testing.T, f admissionFixture) identity.Session {
	t.Helper()
	ctx := context.Background()
	at := f.now().Add(-30 * time.Second)
	now := func() time.Time { return at }
	auth, e := identity.New(identityinfra.Configure(f.db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("I", 32)), OperatorRef: "test:repair-operator", MerchantOrigin: "http://localhost:4300", AdminOrigin: "http://localhost:4301", Now: now}))
	if e != nil {
		t.Fatal(e)
	}
	const password = "synthetic-repair-admin-password"
	enrollment, e := auth.ProvisionAdmin(ctx, "repair-admin@example.test", password, []string{"content_review"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.db.Exec(`UPDATE admin_users SET email_verified_at=$1 WHERE id=$2`, now(), enrollment.UserID); e != nil {
		t.Fatal(e)
	}
	uri, e := url.Parse(enrollment.URI)
	if e != nil {
		t.Fatal(e)
	}
	code, e := totp.GenerateCode(uri.Query().Get("secret"), now())
	if e != nil {
		t.Fatal(e)
	}
	session, _, e := auth.Login(ctx, identity.Admin, "repair-admin@example.test", password, code, "repair-test")
	if e != nil {
		t.Fatal(e)
	}
	at = f.now()
	code, e = totp.GenerateCode(uri.Query().Get("secret"), now())
	if e != nil {
		t.Fatal(e)
	}
	if e = auth.Reauthenticate(ctx, session, password, code); e != nil {
		t.Fatal(e)
	}
	return session
}

func TestMarketingRepairRejectsUnauthorizedOrRevokedSourceWithoutEffects(t *testing.T) {
	for _, mode := range []string{"merchant", "stale-mfa", "disabled-creator", "removed-member", "license-revoked", "subjective", "wrong-file"} {
		t.Run(mode, func(t *testing.T) {
			f, _, admin, version, defect := marketingRepairFixture(t)
			ctx := context.Background()
			session := admin
			input := ops.PlatformRepairInput{WorkspaceID: f.wid, SourceWorkVersionID: version.ID, QualityEventID: defect.ID, BusinessRef: "reject-" + mode}
			switch mode {
			case "merchant":
				session = f.session
			case "stale-mfa":
				session = axesAdmin(t, f)
			case "disabled-creator":
				if _, e := f.db.Exec(`UPDATE merchant_users SET status='disabled' WHERE id=$1`, f.session.UserID); e != nil {
					t.Fatal(e)
				}
			case "removed-member":
				if _, e := f.db.Exec(`UPDATE merchant_users SET default_workspace_id=NULL WHERE id=$1`, f.session.UserID); e != nil {
					t.Fatal(e)
				}
				if _, e := f.db.Exec(`DELETE FROM workspace_memberships WHERE workspace_id=$1 AND user_id=$2`, f.wid, f.session.UserID); e != nil {
					t.Fatal(e)
				}
			case "license-revoked":
				if _, e := f.db.Exec(`UPDATE asset_licenses SET status='revoked' WHERE workspace_id=$1`, f.wid); e != nil {
					t.Fatal(e)
				}
			case "subjective":
				var output media.WorkOutput
				if e := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
					var e error
					var found bool
					output, found, e = mediastore.New(tx).FindWorkOutput(ctx, f.wid, version.ID)
					if e == nil && !found {
						return kernel.ErrNotFound
					}
					return e
				}); e != nil {
					t.Fatal(e)
				}
				acceptance, e := NewWorkAssessments(f.transactions, f.service, axesConfig()).RecordAcceptance(ctx, f.session, f.wid, f.project, axesInput(version, output, media.AcceptanceStream, "needs_repair", "CREATIVE_CHANGE_REQUESTED", 0))
				if e != nil {
					t.Fatal(e)
				}
				input.QualityEventID = acceptance.ID
			case "wrong-file":
				input.SourceWorkVersionID = kernel.NewID()
			}
			before := marketingRepairFinancialSnapshot(t, f)
			if _, e := NewMarketingRepairs(f.transactions, f.service, "synthetic-quality-v1").Prepare(ctx, session, input); e == nil {
				t.Fatal("unauthorized repair accepted", mode)
			}
			var count, tasks int
			if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM ops_platform_repair_requests),(SELECT count(*) FROM creation_video_tasks)`).Scan(&count, &tasks); e != nil || count != 0 || tasks != 1 {
				t.Fatal(count, tasks, e)
			}
			if !reflect.DeepEqual(before, marketingRepairFinancialSnapshot(t, f)) {
				t.Fatal("rejected repair changed financial/native facts")
			}
		})
	}
}

func TestMarketingRepairFaultRollsBackAllOwnersAndReplayRecovers(t *testing.T) {
	f, _, admin, version, defect := marketingRepairFixture(t)
	ctx := context.Background()
	service := NewMarketingRepairs(f.transactions, f.service, "synthetic-quality-v1")
	in := ops.PlatformRepairInput{WorkspaceID: f.wid, SourceWorkVersionID: version.ID, QualityEventID: defect.ID, BusinessRef: "receipt-rollback"}
	if _, e := f.db.Exec(`CREATE FUNCTION repair_receipt_fault() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'SYNTHETIC_REPAIR_RECEIPT_FAILURE'; END $$; CREATE TRIGGER repair_receipt_fault BEFORE INSERT ON ops_platform_repair_receipts FOR EACH ROW EXECUTE FUNCTION repair_receipt_fault()`); e != nil {
		t.Fatal(e)
	}
	before := marketingRepairFinancialSnapshot(t, f)
	if _, e := service.Prepare(ctx, admin, in); e == nil || !strings.Contains(e.Error(), "SYNTHETIC_REPAIR_RECEIPT_FAILURE") {
		t.Fatal(e)
	}
	var requests, origins, authorizations, tasks int
	if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM ops_platform_repair_requests),(SELECT count(*) FROM creation_task_repair_origins),(SELECT count(*) FROM billing_platform_repair_stages),(SELECT count(*) FROM creation_video_tasks)`).Scan(&requests, &origins, &authorizations, &tasks); e != nil || requests != 0 || origins != 0 || authorizations != 0 || tasks != 1 {
		t.Fatal(requests, origins, authorizations, tasks, e)
	}
	if !reflect.DeepEqual(before, marketingRepairFinancialSnapshot(t, f)) {
		t.Fatal("fault changed financial/native facts")
	}
	if _, e := f.db.Exec(`DROP TRIGGER repair_receipt_fault ON ops_platform_repair_receipts`); e != nil {
		t.Fatal(e)
	}
	if _, e := service.Prepare(ctx, admin, in); e != nil {
		t.Fatal(e)
	}
}

func TestMarketingRepairConcurrentReplaysAndStageCapsStayFinite(t *testing.T) {
	f, _, admin, version, defect := marketingRepairFixture(t)
	ctx := context.Background()
	service := NewMarketingRepairs(f.transactions, f.service, "synthetic-quality-v1")
	in := ops.PlatformRepairInput{WorkspaceID: f.wid, SourceWorkVersionID: version.ID, QualityEventID: defect.ID, BusinessRef: "concurrent-original"}
	receipts := make(chan ops.PlatformRepairReceipt, 4)
	errs := make(chan error, 4)
	var group sync.WaitGroup
	for n := 0; n < 4; n++ {
		group.Add(1)
		go func() {
			defer group.Done()
			r, e := service.Prepare(ctx, admin, in)
			if e != nil {
				errs <- e
			} else {
				receipts <- r
			}
		}()
	}
	group.Wait()
	close(receipts)
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
	first := ""
	for r := range receipts {
		if first == "" {
			first = r.ID
		}
		if first != r.ID {
			t.Fatal("concurrent business key produced different receipts")
		}
	}
	in.BusinessRef = "second-repair"
	if _, e := service.Prepare(ctx, admin, in); e != nil {
		t.Fatal("second repair must remain available to both stages", e)
	}
	in.BusinessRef = "third-repair"
	if _, e := service.Prepare(ctx, admin, in); !errors.Is(e, kernel.ErrConflict) {
		t.Fatal("third stage repair passed original cap", e)
	}
	var actions, tasks int
	if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_settlement_actions WHERE kind='repair'),(SELECT count(*) FROM creation_video_tasks)`).Scan(&actions, &tasks); e != nil || actions != 4 || tasks != 3 {
		t.Fatal(actions, tasks, e)
	}
}

func TestMarketingRepairSourceVerifierRechecksRequestLicenseAfterWalletWait(t *testing.T) {
	f, _, _, version, defect := marketingRepairFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	file, fileVersion := workMetadataFileFixture(t, f)
	if _, e := f.service.assets.CreateLicense(ctx, f.session, f.wid, assets.LicenseInput{SubjectType: "file", SubjectID: fileVersion, RightsBasis: "synthetic", Purpose: "marketing", Scope: "workspace", Region: "CN", StartsAt: f.now().Add(-time.Hour).Format(time.RFC3339), ExpiresAt: f.now().Add(time.Minute).Format(time.RFC3339), EvidenceRef: "synthetic-repair-request-reference"}); e != nil {
		t.Fatal(e)
	}
	// A source verifier also handles historical completed requests containing
	// references that the current new-generation profile would not submit.
	region := "CN"
	request := creation.InputContent{LicenseRegion: &region, Attachments: []creation.InputAttachment{{ID: file, Name: "historical product reference", FileVersionID: &fileVersion}}}
	clock := &atomic.Int64{}
	clock.Store(f.now().Unix())
	f.service.now = func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	repairs := NewMarketingRepairs(f.transactions, f.service, "synthetic-quality-v1")
	blocker, e := f.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer blocker.Rollback()
	var pid int
	if e = blocker.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); e != nil {
		t.Fatal(e)
	}
	if e = billingstore.New(blocker).LockWallet(ctx, f.wid); e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	go func() {
		done <- f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
			if e := requireRequestReferenceLicenses(ctx, tx, f.creation, f.wid, request, f.service.now()); e != nil {
				return e
			}
			if e := billingstore.New(tx).LockWallet(ctx, f.wid); e != nil {
				return e
			}
			task, e := creationstore.New(tx, creationstore.References{}).ReadTaskOutcome(ctx, f.wid, version.TaskID)
			if e != nil {
				return e
			}
			budget, found, e := billingstore.New(tx).ReadMarketingBudget(ctx, f.wid, version.TaskID, false)
			if e != nil {
				return e
			}
			if !found {
				return kernel.ErrNotFound
			}
			_, e = repairs.source(ctx, tx, ops.PlatformRepairInput{WorkspaceID: f.wid, SourceWorkVersionID: version.ID, QualityEventID: defect.ID, BusinessRef: "wait-expiry"}, version, task, budget, request)
			return e
		})
	}()
	waitNotificationBlock(t, ctx, f.db, pid)
	clock.Add(120)
	if e = blocker.Rollback(); e != nil {
		t.Fatal(e)
	}
	var blocked *assets.LicenseBlockedError
	if e = <-done; !errors.As(e, &blocked) {
		t.Fatal("expired original request reference passed source verifier", e)
	}
}

func TestMarketingRepairDatabaseRejectsForgedStageAndPaidConfirmation(t *testing.T) {
	f, _, admin, v, defect := marketingRepairFixture(t)
	ctx := context.Background()
	service := NewMarketingRepairs(f.transactions, f.service, "synthetic-quality-v1")
	in := ops.PlatformRepairInput{WorkspaceID: f.wid, SourceWorkVersionID: v.ID, QualityEventID: defect.ID, BusinessRef: "source-proof-backstop"}
	if _, e := f.db.Exec(`CREATE FUNCTION repair_forge_stage() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN NEW.logical_unit_id='11111111-1111-4111-8111-111111111111';RETURN NEW;END $$; CREATE TRIGGER repair_forge_stage BEFORE INSERT ON billing_platform_repair_stages FOR EACH ROW EXECUTE FUNCTION repair_forge_stage()`); e != nil {
		t.Fatal(e)
	}
	if _, e := service.Prepare(ctx, admin, in); e == nil || !strings.Contains(e.Error(), "BILLING_PLATFORM_REPAIR_AUTHORITY_INVALID") {
		t.Fatal("forged logical source committed", e)
	}
	var count int
	if e := f.db.QueryRow(`SELECT count(*) FROM ops_platform_repair_requests`).Scan(&count); e != nil || count != 0 {
		t.Fatal(count, e)
	}
	if _, e := f.db.Exec(`DROP TRIGGER repair_forge_stage ON billing_platform_repair_stages`); e != nil {
		t.Fatal(e)
	}
	receipt, e := service.Prepare(ctx, admin, in)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.db.Exec(`INSERT INTO creation_confirmations(id,workspace_id,project_id,video_task_id,stage,ordinal,project_revision,created_by,created_at) SELECT $1,workspace_id,project_id,$2,stage,1,project_revision,created_by,created_at FROM creation_confirmations LIMIT 1`, kernel.NewID(), receipt.Effect.TaskID); e == nil || !strings.Contains(e.Error(), "REPAIR_REQUIRES_COVERED_EXECUTION") {
		t.Fatal("raw paid confirmation accepted", e)
	}
	for _, table := range []string{"ops_platform_repair_requests", "ops_platform_repair_receipts", "creation_task_repair_origins", "billing_platform_repair_stages"} {
		if _, e = f.db.Exec(`DELETE FROM ` + table); e == nil {
			t.Fatal("repair provenance was mutable", table)
		}
	}
}

func TestMarketingRepairStartsDistinctCoveredRunWithoutSecondQuote(t *testing.T) {
	f, _, admin, version, event := marketingRepairFixture(t)
	service := NewMarketingRepairs(f.transactions, f.service, "synthetic-quality-v1")
	in := ops.PlatformRepairInput{WorkspaceID: f.wid, SourceWorkVersionID: version.ID, QualityEventID: event.ID, BusinessRef: "repair-new-run"}
	ctx := context.Background()
	before := marketingRepairFinancialSnapshot(t, f)
	first, e := service.Start(ctx, admin, in)
	if e != nil {
		t.Fatal(e)
	}
	again, e := service.Start(ctx, admin, in)
	if e != nil || !reflect.DeepEqual(first, again) {
		t.Fatal("run replay drift", e)
	}
	if first.Run.ID == version.RunID || first.Run.VideoTaskID != first.Receipt.Effect.TaskID || first.Run.RequestID != first.Receipt.Effect.RequestID {
		t.Fatal("repair reused original run or task")
	}
	if after := marketingRepairFinancialSnapshot(t, f); !reflect.DeepEqual(before, after) {
		t.Fatal("repair run changed original funding")
	}
	var scopes, quotes int
	if e = f.db.QueryRow(`SELECT count(*) FROM creation_task_execution_scopes WHERE video_task_id=$1 AND phase='production'`, first.Run.VideoTaskID).Scan(&scopes); e != nil || scopes != 1 {
		t.Fatal("missing production repair scope", scopes, e)
	}
	if e = f.db.QueryRow(`SELECT count(*) FROM creation_confirmations WHERE video_task_id=$1`, first.Run.VideoTaskID).Scan(&quotes); e != nil || quotes != 0 {
		t.Fatal("repair fabricated normal confirmation", quotes, e)
	}
	if err := f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		specs, err := workflowstore.New(tx).ReadTaskProductionSpecifications(ctx, []workflow.TaskProductionScope{{
			WorkspaceID: f.wid, ProjectID: first.Run.ProjectID, TaskID: first.Run.VideoTaskID,
			RunID: first.Run.ID, RootJobID: first.Run.JobID, Kind: "stage_start",
		}})
		if err != nil {
			return err
		}
		spec := specs[first.Run.VideoTaskID]
		if spec.StoryboardRevision == "" || spec.DurationMS != "6000" || spec.AspectRatio != "9:16" || spec.Resolution != "720p" {
			t.Fatalf("repair lost its frozen production specification: %+v", spec)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	backend, e := NewTaskScopedWorkflowExecutionBackend(f.transactions, f.creation, f.wid, first.Run.VideoTaskID, f.now)
	if e != nil {
		t.Fatal(e)
	}
	job, found, e := backend.Claim(ctx, kernel.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if e != nil || !found {
		t.Fatal("repair root not queued", e)
	}
	loaded, e := backend.Load(ctx, job)
	if e != nil {
		t.Fatal(e)
	}
	if loaded.Command.RepairID != first.Receipt.Request.ID || len(loaded.Command.Storyboard) == 0 {
		t.Fatal("repair command borrowed original confirmation")
	}
	var command workflow.PlatformRepairCommand
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var found bool
		var e error
		command, found, e = workflowstore.New(tx).FindPlatformRepairRun(ctx, f.wid, first.Receipt.Request.ID)
		if e == nil && !found {
			return kernel.ErrConflict
		}
		return e
	}); e != nil {
		t.Fatal(e)
	}
	if command.Digest == command.SourceDocumentDigest {
		t.Fatal("new command reused source document identity")
	}
	plan := workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{
		{Key: "frame_0", Kind: "keyframe", InputDigest: m1Digest([]string{command.Digest, "frame"}), SpecDigest: strings.Repeat("a", 64)},
		{Key: "video_0", Kind: "video", InputDigest: m1Digest([]string{command.Digest, "video"}), SpecDigest: strings.Repeat("b", 64), Parents: []string{"frame_0"}},
		{Key: "compose", Kind: "compose", InputDigest: m1Digest([]string{command.Digest, "compose"}), SpecDigest: strings.Repeat("c", 64), Parents: []string{"video_0"}},
	}}
	var graph workflow.DAG
	if e = backend.Complete(ctx, job, kernel.NewID(), WorkflowStageResult{Status: "succeeded", Publish: func(ctx context.Context, tx *sql.Tx, result workflow.JobResult) error {
		var e error
		graph, e = workflow.InstallDAGTx(ctx, workflowstore.New(tx), result, plan)
		return e
	}}); e != nil {
		t.Fatal(e)
	}
	if graph.Scope.CommandID != command.ID || graph.Scope.CommandDigest != command.Digest || graph.Scope.CommandRevision != "1" || graph.RootJobID != first.Run.JobID {
		t.Fatal("graph borrowed original command scope")
	}
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		read, e := workflowstore.New(tx).ReadDAG(ctx, f.wid, graph.ID)
		if e == nil && !reflect.DeepEqual(read.Scope, graph.Scope) {
			return kernel.ErrConflict
		}
		return e
	}); e != nil {
		t.Fatal("repair graph read identity drift", e)
	}
	if after := marketingRepairFinancialSnapshot(t, f); !reflect.DeepEqual(before, after) {
		t.Fatal("local repair graph changed original funding")
	}
	for _, sql := range []string{`UPDATE workflow_platform_repair_commands SET compiler_rule=compiler_rule`, `DELETE FROM workflow_platform_repair_commands`, `TRUNCATE workflow_platform_repair_commands`} {
		if _, e = f.db.Exec(sql); e == nil {
			t.Fatal("repair command mutable")
		}
	}

	var original workflow.Run
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var found bool
		var e error
		original, found, e = workflowstore.New(tx).FindRun(ctx, f.wid, first.Run.ConfirmationID)
		if e == nil && !found {
			return kernel.ErrConflict
		}
		return e
	}); e != nil || original.ID != version.RunID {
		t.Fatal("ordinary confirmation lookup entered repair", e)
	}
	if e = f.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		var at time.Time
		if err := tx.QueryRowContext(ctx, `SELECT statement_timestamp()`).Scan(&at); err != nil {
			return err
		}
		selected := []workflow.CostReportTask{{WorkspaceID: f.wid, TaskID: original.VideoTaskID}, {WorkspaceID: f.wid, TaskID: first.Run.VideoTaskID}}
		runs, err := workflowstore.NewCostQueries(tx).ReadCostReportRuns(ctx, selected, at, 10)
		if err != nil {
			return err
		}
		byID := make(map[string]workflow.CostReportRun, len(runs))
		for _, run := range runs {
			byID[run.RunID] = run
		}
		paid, covered := byID[original.ID], byID[first.Run.ID]
		if paid.UnitID != original.UnitID || !paid.OwnsCredits || covered.UnitID != original.UnitID || covered.OwnsCredits {
			t.Fatal("report moved original Credits ownership to the covered repair", paid, covered)
		}
		for _, run := range []workflow.Run{original, first.Run} {
			attempts, err := aireadmodel.NewCostQueries(tx).ReadCostReportAttempts(ctx, []ai.CostReportRun{{WorkspaceID: f.wid, RunID: run.ID}}, at, 10)
			if err != nil {
				return err
			}
			if (len(attempts) > 0) != (run.ID == original.ID) {
				t.Fatal("covered repair borrowed attempts on the original funding unit", run.ID, attempts)
			}
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	statusTx, e := f.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = statusTx.ExecContext(ctx, `UPDATE workflow_runs SET status='running' WHERE id=$1`, version.RunID); e != nil {
		_ = statusTx.Rollback()
		t.Fatal("generated quote identity blocked ordinary status update", e)
	}
	if e = statusTx.Rollback(); e != nil {
		t.Fatal(e)
	}
	if _, e = f.db.Exec(`UPDATE workflow_runs SET funding_kind='quote',repair_id=NULL WHERE id=$1`, first.Run.ID); e == nil {
		t.Fatal("covered funding identity was mutable")
	}

}

func TestMarketingRepairRunCommandFailureRollsBackPreparationAndQueue(t *testing.T) {
	f, _, admin, version, event := marketingRepairFixture(t)
	service := NewMarketingRepairs(f.transactions, f.service, "synthetic-quality-v1")
	in := ops.PlatformRepairInput{WorkspaceID: f.wid, SourceWorkVersionID: version.ID, QualityEventID: event.ID, BusinessRef: "repair-command-fault"}
	before := marketingRepairFinancialSnapshot(t, f)
	if _, e := f.db.Exec(`CREATE FUNCTION fail_repair_command() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'REPAIR_COMMAND_TEST_FAULT';END $$;CREATE TRIGGER repair_command_fault BEFORE INSERT ON workflow_platform_repair_commands FOR EACH ROW EXECUTE FUNCTION fail_repair_command()`); e != nil {
		t.Fatal(e)
	}
	if _, e := service.Start(context.Background(), admin, in); e == nil || !strings.Contains(e.Error(), "REPAIR_COMMAND_TEST_FAULT") {
		t.Fatal("command failure did not propagate", e)
	}
	for _, query := range []string{`SELECT count(*) FROM ops_platform_repair_requests`, `SELECT count(*) FROM creation_task_repair_origins`, `SELECT count(*) FROM workflow_runs WHERE funding_kind='platform_repair'`, `SELECT count(*) FROM workflow_platform_repair_commands`, `SELECT count(*) FROM billing_platform_repair_stages`} {
		var count int
		if e := f.db.QueryRow(query).Scan(&count); e != nil || count != 0 {
			t.Fatal("partial repair survived failed command", count, e)
		}
	}
	if after := marketingRepairFinancialSnapshot(t, f); !reflect.DeepEqual(before, after) {
		t.Fatal("failed repair run changed funding")
	}
	if _, e := f.db.Exec(`DROP TRIGGER repair_command_fault ON workflow_platform_repair_commands`); e != nil {
		t.Fatal(e)
	}
	if _, e := service.Start(context.Background(), admin, in); e != nil {
		t.Fatal("exact retry did not recover", e)
	}
}

func TestMarketingRepairStartRechecksLicenseAfterRunLockWait(t *testing.T) {
	f, _, admin, version, event := marketingRepairFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var unit string
	if e := f.db.QueryRow(`SELECT billing_unit_id::text FROM workflow_runs WHERE id=$1`, version.RunID).Scan(&unit); e != nil {
		t.Fatal(e)
	}
	clock := &atomic.Int64{}
	clock.Store(f.now().Unix())
	f.service.now = func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	service := NewMarketingRepairs(f.transactions, f.service, "synthetic-quality-v1")
	blocker, e := f.db.BeginTx(ctx, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer blocker.Rollback()
	var pid int
	if e = blocker.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); e != nil {
		t.Fatal(e)
	}
	if e = workflowstore.New(blocker).LockUnit(ctx, unit); e != nil {
		t.Fatal(e)
	}
	before := marketingRepairFinancialSnapshot(t, f)
	done := make(chan error, 1)
	go func() {
		_, e := service.Start(ctx, admin, ops.PlatformRepairInput{WorkspaceID: f.wid, SourceWorkVersionID: version.ID, QualityEventID: event.ID, BusinessRef: "repair-run-license-wait"})
		done <- e
	}()
	waitNotificationBlock(t, ctx, f.db, pid)
	clock.Add(2 * 60 * 60)
	if e = blocker.Rollback(); e != nil {
		t.Fatal(e)
	}
	var blocked *assets.LicenseBlockedError
	if e = <-done; !errors.As(e, &blocked) {
		t.Fatal("run queued with expired source after lock wait", e)
	}
	var count int
	if e = f.db.QueryRow(`SELECT count(*) FROM workflow_runs WHERE funding_kind='platform_repair'`).Scan(&count); e != nil || count != 0 {
		t.Fatal("expired repair queued", count, e)
	}
	if after := marketingRepairFinancialSnapshot(t, f); !reflect.DeepEqual(before, after) {
		t.Fatal("expired repair changed funding")
	}
}

func TestMarketingRepairConcurrentStartsShareOneCoveredRun(t *testing.T) {
	f, _, admin, version, event := marketingRepairFixture(t)
	service := NewMarketingRepairs(f.transactions, f.service, "synthetic-quality-v1")
	input := ops.PlatformRepairInput{WorkspaceID: f.wid, SourceWorkVersionID: version.ID, QualityEventID: event.ID, BusinessRef: "repair-concurrent-run"}
	before := marketingRepairFinancialSnapshot(t, f)
	type result struct {
		value MarketingRepairExecution
		err   error
	}
	done := make(chan result, 4)
	for i := 0; i < 4; i++ {
		go func() { v, e := service.Start(context.Background(), admin, input); done <- result{v, e} }()
	}
	var first MarketingRepairExecution
	for i := 0; i < 4; i++ {
		r := <-done
		if r.err != nil {
			t.Fatal(r.err)
		}
		if i == 0 {
			first = r.value
		} else if !reflect.DeepEqual(first, r.value) {
			t.Fatal("concurrent start duplicated command or receipt")
		}
	}
	var count int
	if e := f.db.QueryRow(`SELECT count(*) FROM workflow_runs WHERE funding_kind='platform_repair'`).Scan(&count); e != nil || count != 1 {
		t.Fatal("duplicate covered runs", count, e)
	}
	if after := marketingRepairFinancialSnapshot(t, f); !reflect.DeepEqual(before, after) {
		t.Fatal("concurrent start changed funding")
	}
}

// Keep the ops request construction with the existing authorized repair
// assembly; native-budget tests consume its public application result.
func startNativeRepairFixture(t *testing.T, f admissionFixture, admin identity.Session, version media.WorkVersion, event media.AssessmentEvent, business string) (MarketingRepairExecution, error) {
	t.Helper()
	return NewMarketingRepairs(f.transactions, f.service, "synthetic-quality-v1").Start(context.Background(), admin, ops.PlatformRepairInput{WorkspaceID: f.wid, SourceWorkVersionID: version.ID, QualityEventID: event.ID, BusinessRef: business})
}

func startAuthorizedNativeRepairFixture(t *testing.T, f admissionFixture, admin identity.Session, version media.WorkVersion, event media.AssessmentEvent, business string, plan M1RepairNativePlan) (MarketingRepairExecution, error) {
	t.Helper()
	return NewMarketingRepairs(f.transactions, f.service, "synthetic-quality-v1").StartWithNative(context.Background(), admin, ops.PlatformRepairInput{WorkspaceID: f.wid, SourceWorkVersionID: version.ID, QualityEventID: event.ID, BusinessRef: business}, plan)
}
