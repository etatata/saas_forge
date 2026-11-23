package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/ai"
	aistore "dianying.local/backend/internal/ai/store"
	"dianying.local/backend/internal/apiserver"
	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/catalog"
	catalogstore "dianying.local/backend/internal/catalog/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/media"
	mediastore "dianying.local/backend/internal/media/store"
	opsperms "dianying.local/backend/internal/ops/permissions"
	"dianying.local/backend/internal/testutil/stagefixture"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
	"github.com/pquerna/otp/totp"
)

// Included only by the browser runner's Go overlay, never by a service build.
func TestBrowserMainlineFixture(t *testing.T) {
	dir := os.Getenv("BROWSER_MAINLINE_DIR")
	origin := os.Getenv("BROWSER_MAINLINE_ORIGIN")
	if dir == "" || origin == "" {
		t.Fatal("explicit isolated browser fixture configuration required")
	}
	profile := catalog.StaticProductProfile()
	f := marketingConfirmationFixture(t, profile)
	call := recordAdminAICallForFixture(t, f)
	expenseID, unitID := recordUnknownCallExpense(t, call)
	ctx := context.Background()
	recovery := seedBrowserDAGRecovery(t, f)
	seedBrowserCaptureStatuses(t, f, call)
	auth, err := identity.New(identityinfra.Configure(f.h.db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("K", 32)), OperatorRef: "synthetic-browser-mainline", MerchantOrigin: origin, AdminOrigin: strings.Replace(origin, "localhost", "admin.localhost", 1), Now: func() time.Time { return *f.h.now }}))
	if err != nil {
		t.Fatal(err)
	}
	f.h.svc = auth
	f.h.transactions.Identity = auth
	f.options.Identity = auth
	create, err := creationstore.NewService(f.h.transactions, nil).WithInputConfig([]byte(strings.Repeat("P", 32)), creationstore.InputPorts(f.h.transactions, creationstore.ReferenceQueries{Skill: catalogstore.DraftSkillQuery(f.options.Catalog), Skills: catalogstore.DraftSkillsQuery(f.options.Catalog)}))
	if err != nil {
		t.Fatal(err)
	}
	f.options.Creation = nil
	f.options.DraftKey = []byte(strings.Repeat("P", 32))
	f.options.Transactions = f.h.transactions
	objects, err := filevault.NewLocalStore(filepath.Join(t.TempDir(), "stage-media"))
	if err != nil {
		t.Fatal(err)
	}
	f.options.Assets = assets.New(application.AssetsConfig(auth, f.h.transactions, create), objects, filevault.DockerValidator{Image: os.Getenv("TEST_MEDIA_IMAGE")}, nil)
	var target string
	if err = f.h.transactions.WithWorkspaceTx(ctx, f.session, f.workspace.ID, func(tx *sql.Tx) error {
		var e error
		target, _, e = create.CreateProject(ctx, creationstore.New(tx, creationstore.References{}), f.workspace.ID, f.session.UserID, "浏览器主链目标项目", "browser-target")
		return e
	}); err != nil {
		t.Fatal(err)
	}
	key := identity.NewID()
	mux := http.NewServeMux()
	options, err := apiserver.BuildMerchantDependencies(f.options)
	if err != nil {
		t.Fatal(err)
	}
	timeline := seedBrowserNarration(t, f, options, profile)
	mux.Handle("/", apiserver.NewMerchantRouter(options))
	mux.HandleFunc("/__browser/publish-preview", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Fixture-Key")), []byte(key)) != 1 {
			http.Error(w, "denied", 403)
			return
		}
		var input struct {
			TaskID       string `json:"taskId"`
			Regeneration bool   `json:"regeneration"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&input); err != nil || !browserTaskID.MatchString(input.TaskID) {
			http.Error(w, "invalid task", 400)
			return
		}
		ctx := r.Context()
		publish := stagefixture.PublishMarketingPreview
		if input.Regeneration {
			publish = stagefixture.PublishMarketingJointRegeneration
		}
		err := publish(ctx, f.h.transactions, objects, f.workspace.ID, target, input.TaskID, f.session.UserID)
		if err == nil {
			err = deliverBrowserTaskNotification(ctx, f, options.Production, input.TaskID, "awaiting_confirmation")
		}
		if err != nil {
			t.Error(err)
			http.Error(w, "fixture unable to publish preview", 500)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__browser/publish-work", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Fixture-Key")), []byte(key)) != 1 {
			http.Error(w, "denied", 403)
			return
		}
		var input struct {
			TaskID string `json:"taskId"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256)).Decode(&input); err != nil || !browserTaskID.MatchString(input.TaskID) {
			http.Error(w, "invalid task", 400)
			return
		}
		result, err := publishBrowserWork(r.Context(), f, options.Production, target, input.TaskID)
		if err == nil {
			err = deliverBrowserTaskNotification(r.Context(), f, options.Production, input.TaskID, "succeeded")
		}
		if err != nil {
			t.Error(err)
			http.Error(w, "fixture unable to publish work", 500)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(result)
	})
	mux.HandleFunc("/__browser/facts", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Fixture-Key")), []byte(key)) != 1 {
			http.Error(w, "denied", 403)
			return
		}
		var requests, tasks, targetTasks, units, confirmed, reservations, credits, ledger, runs, jobs, attempts int
		err := f.h.db.QueryRowContext(r.Context(), `SELECT (SELECT count(*) FROM creation_requests), (SELECT count(*) FROM creation_video_tasks), (SELECT count(*) FROM creation_video_tasks WHERE project_id=$1), (SELECT count(*) FROM billing_units), (SELECT count(*) FROM billing_units WHERE quote_status='confirmed'), (SELECT count(*) FROM billing_reservations WHERE kind='generation'), (SELECT COALESCE(sum(amount),0) FROM billing_reservations WHERE kind='generation'), (SELECT count(*) FROM billing_ledger WHERE kind='generation_reserve'), (SELECT count(*) FROM workflow_runs), (SELECT count(*) FROM workflow_jobs), (SELECT count(*) FROM ai_attempts)`, target).Scan(&requests, &tasks, &targetTasks, &units, &confirmed, &reservations, &credits, &ledger, &runs, &jobs, &attempts)
		if err != nil {
			t.Error(err)
			http.Error(w, "facts unavailable", 500)
			return
		}
		var linked int
		err = f.h.db.QueryRowContext(r.Context(), `SELECT count(*) FROM creation_video_tasks t
 JOIN creation_requests rq ON rq.workspace_id=t.workspace_id AND rq.id=t.request_id AND rq.project_id=t.project_id
 JOIN creation_confirmations c ON c.workspace_id=t.workspace_id AND c.video_task_id=t.id AND c.project_id=t.project_id
 JOIN billing_units u ON u.workspace_id=c.workspace_id AND u.confirmation_id=c.id AND u.quote_status='confirmed'
 JOIN billing_reservations res ON res.workspace_id=u.workspace_id AND res.billing_unit_id=u.id AND res.kind='generation' AND res.amount=110
 JOIN billing_ledger l ON l.workspace_id=u.workspace_id AND l.billing_unit_id=u.id AND l.reservation_id=res.id AND l.kind='generation_reserve' AND l.amount=110
 JOIN workflow_runs r ON r.workspace_id=t.workspace_id AND r.video_task_id=t.id AND r.request_id=rq.id AND r.project_id=t.project_id AND r.billing_unit_id=u.id AND r.confirmation_id=c.id
 JOIN workflow_jobs j ON j.workspace_id=r.workspace_id AND j.run_id=r.id AND j.kind='stage_start'
 WHERE t.project_id=$1`, target).Scan(&linked)
		if err != nil {
			t.Error(err)
			http.Error(w, "associations unavailable", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]int{"requests": requests, "tasks": tasks, "targetTasks": targetTasks, "units": units, "confirmed": confirmed, "reservations": reservations, "reservedCredits": credits, "reserveLedger": ledger, "runs": runs, "jobs": jobs, "aiAttempts": attempts, "linkedConfirmedTasks": linked})
	})
	merchant, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	admin, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ms := &http.Server{Handler: mux}
	as := &http.Server{Handler: assembledAdminRouter(t, f.options)}
	go ms.Serve(merchant)
	go as.Serve(admin)
	defer ms.Close()
	defer as.Close()
	// Never log the disposable account's credentials or TOTP material.
	metadata := map[string]string{"merchantBackend": "http://" + merchant.Addr().String(), "adminBackend": "http://" + admin.Addr().String(), "origin": origin, "email": "owner@example.test", "password": adminTestPassword, "workspaceId": f.workspace.ID, "targetProjectId": target, "controlKey": key, "timelineProjectId": timeline.ProjectID, "timelineAudioVersionId": timeline.Content.AudioTracks[0].FileVersionID}
	feeMember := identity.NewID()
	const feeEmail = "browser-fee-member@example.test"
	if _, err := f.h.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at)
	 SELECT $1,$2,password_hash,$3 FROM merchant_users WHERE id=$4`, feeMember, feeEmail, *f.h.now, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'member')`, f.workspace.ID, feeMember); err != nil {
		t.Fatal(err)
	}
	metadata["feeMemberId"], metadata["feeMemberEmail"] = feeMember, feeEmail
	metadata["callTaskId"] = call.taskID
	metadata["callJobId"] = call.jobID
	metadata["callAttemptId"] = call.attemptID
	metadata["callExpenseId"] = expenseID
	metadata["callBillingUnitId"] = unitID
	metadata["callFromDate"] = call.submittedAt.UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	metadata["callBeforeDate"] = call.submittedAt.UTC().AddDate(0, 0, 2).Format(time.DateOnly)
	metadata["recoveryTaskId"] = recovery.admitted.VideoTaskID
	metadata["recoveryProjectId"] = recovery.project
	for _, account := range []struct {
		key, email  string
		permissions []string
	}{
		{"recoveryAdmin", "recovery-operator@example.test", []string{"merchant.read", "merchant.manage", "video_task.read"}},
		{"recoveryReader", "recovery-reader@example.test", []string{"merchant.read", "video_task.read"}},
		{"supplementAdmin", "input-operator@example.test", []string{"merchant.read", "video_task.read", opsperms.TaskInputManage}},
		{"timelineAdmin", "timeline-reader@example.test", []string{"video_task.read"}},
		{"exportDeniedAdmin", "export-denied-reader@example.test", []string{"video_task.read"}},
		{"ticketAdmin", "ticket-operator@example.test", []string{"video_task.read", opsperms.TicketRead, opsperms.TicketManage, opsperms.TicketAttribute}},
		{"costAdmin", "cost-operator@example.test", accesspolicy.All()},
		{"callAdmin", "call-operator@example.test", []string{"video_task.read", "ai_call.read"}},
		{"taskExportAdmin", "task-export-operator@example.test", []string{"video_task.read", "task_monitor.export"}},
	} {
		enrollment, err := auth.ProvisionAdmin(ctx, account.email, adminTestPassword, account.permissions)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.h.db.Exec(`UPDATE admin_users SET email_verified_at=$1 WHERE id=$2`, *f.h.now, enrollment.UserID); err != nil {
			t.Fatal(err)
		}
		enrollmentURL, err := url.Parse(enrollment.URI)
		if err != nil {
			t.Fatal("invalid synthetic enrollment")
		}
		code, err := totp.GenerateCode(enrollmentURL.Query().Get("secret"), *f.h.now)
		if err != nil {
			t.Fatal("invalid synthetic TOTP")
		}
		metadata[account.key+"Email"] = account.email
		metadata[account.key+"Code"] = code
	}
	data, err := json.Marshal(metadata)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "fixture.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	deadline := time.NewTimer(10 * time.Minute)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-deadline.C:
			t.Fatal("browser fixture deadline")
		case <-tick.C:
			if _, err := os.Stat(filepath.Join(dir, "stop")); err == nil {
				return
			}
		}
	}
}

var browserTaskID = regexp.MustCompile(`^[[:xdigit:]]{8}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{4}-[[:xdigit:]]{12}$`)

func seedBrowserDAGRecovery(t *testing.T, f marketingConfirmationHTTPFixture) marketingConfirmationHTTPFixture {
	t.Helper()
	ctx := context.Background()
	wid := f.workspace.ID
	if err := f.h.transactions.WithWorkspaceTx(ctx, f.session, wid, func(tx *sql.Tx) error {
		var err error
		f.project, _, err = f.create.CreateProject(ctx, creationstore.New(tx, creationstore.References{}), wid, f.session.UserID, "后台恢复项目", "browser-dag-recovery")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	draft, err := f.create.SaveInput(ctx, f.session, wid, "dag-recovery-draft", creation.InputWrite{
		ExpectedRevision: "0", Mode: "guided", Content: creation.InputContent{Prompt: "合成恢复任务", Preferences: map[string]json.RawMessage{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]string{"draftId": draft.ID, "revision": draft.Revision, "licenseRegion": "CN"})
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/workspaces/" + wid + "/projects/" + f.project + "/marketing-requests"
	sent := f.h.call(identity.Merchant, "POST", path, f.token, body, "Idempotency-Key", "browser-dag-recovery")
	if sent.Code != 202 || json.Unmarshal(sent.Body.Bytes(), &f.admitted) != nil {
		t.Fatalf("admit recovery fixture: %d %s", sent.Code, sent.Body.String())
	}
	f.path = path + "/" + f.admitted.VideoTaskID
	objects, err := filevault.NewLocalStore(filepath.Join(t.TempDir(), "recovery-preview"))
	if err != nil {
		t.Fatal(err)
	}
	seedPartialDAGRecovery(t, f, objects)
	return f
}

func seedBrowserCaptureStatuses(t *testing.T, f marketingConfirmationHTTPFixture, call adminAICallFixture) {
	t.Helper()
	ctx := context.Background()
	input := ai.EvidenceInput{
		WorkspaceID: call.workspaceID, AttemptID: call.attemptID, EventID: identity.NewID(),
		Direction: ai.EvidenceResult, ObservedAt: time.Now(),
	}
	for _, maxBytes := range []int{8, 1024} {
		collector, err := ai.NewEvidenceCollector(ai.CaptureConfig{
			Key: bytes.Repeat([]byte{7}, 32), KeyID: "synthetic-browser-capture",
			MaxBytes: maxBytes, RetainBytes: maxBytes, SegmentBytes: 32, FailureTimeout: time.Second,
			Persist: func(ctx context.Context, in ai.EvidenceInput, record ai.CaptureRecord) error {
				return f.h.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
					return ai.RecordCaptureTx(ctx, aistore.New(tx), in, record)
				})
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		err = collector.Capture(ctx, input)
		if maxBytes == 8 && err != ai.ErrEvidenceUnavailable || maxBytes == 1024 && err != nil {
			t.Fatalf("capture fixture with %d bytes: %v", maxBytes, err)
		}
	}
}

func seedBrowserNarration(t *testing.T, f marketingConfirmationHTTPFixture, options apiserver.Options, profile catalog.ProductionProfile) creation.StoryboardDocument {
	t.Helper()
	ctx := context.Background()
	wid := f.workspace.ID
	var project string
	if err := f.h.transactions.WithWorkspaceTx(ctx, f.session, wid, func(tx *sql.Tx) error {
		var err error
		project, _, err = options.Creation.CreateProject(ctx, creationstore.New(tx, creationstore.References{}), wid, f.session.UserID, "浏览器旁白分镜", "browser-narration")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var skillVersion string
	if err := f.h.db.QueryRowContext(ctx, `SELECT published_version_id::text FROM platform_skills WHERE code='marketing_video'`).Scan(&skillVersion); err != nil {
		t.Fatal(err)
	}
	profileDigest, err := catalog.ProductionProfileDigest(profile)
	if err != nil {
		t.Fatal(err)
	}
	raw := browserNarrationWAV()
	sha := sha256.Sum256(raw)
	audioDigest := hex.EncodeToString(sha[:])
	asset, err := options.Assets.Create(ctx, f.session, wid, assets.Input{
		Name: "source-narration.wav", ContentType: "audio/wav", ByteSize: int64(len(raw)), SHA256: audioDigest, RightsBasis: "synthetic",
	}, "browser-narration-audio")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = options.Assets.Put(ctx, f.session, wid, asset.ID, bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
	asset, err = options.Assets.Complete(ctx, f.session, wid, asset.ID)
	if err != nil || asset.State != "ready" {
		t.Fatal("fixture WAV did not validate", asset.State, err)
	}
	at := time.Now().UTC()
	_, err = options.Assets.CreateLicense(ctx, f.session, wid, assets.LicenseInput{
		SubjectType: "file", SubjectID: asset.VersionID, Purpose: "marketing", RightsBasis: "synthetic",
		Scope: "workspace", Region: "CN", StartsAt: at.Add(-time.Hour).Format(time.RFC3339),
		ExpiresAt: at.Add(time.Hour).Format(time.RFC3339), EvidenceRef: "synthetic-browser-narration",
	})
	if err != nil {
		t.Fatal(err)
	}
	gain := 650
	cues := []creation.StoryboardCaptionCue{}
	content := creation.StoryboardContent{SchemaVersion: 2, LicenseRegion: "CN", Script: "独立旁白", DurationMs: "6000",
		AspectRatio: "9:16", Resolution: "720p", CaptionCues: &cues, Characters: []creation.StoryboardCharacter{},
		Shots: []creation.StoryboardShot{{ID: "shot-narration", Title: "合成旁白镜头", Dialogue: "独立旁白", StartMs: "0", EndMs: "6000", CharacterIDs: []string{}}},
		AudioTracks: []creation.StoryboardAudio{{ID: "source-narration", FileVersionID: asset.VersionID, FileSHA256: audioDigest,
			Role: "narration", GainMilli: &gain, StartMs: "0", EndMs: "6000", OffsetMs: "500"}},
		ProductionProfile: &creation.StoryboardProfileReference{SkillVersionID: skillVersion, ProfileKey: profile.Key, Digest: profileDigest},
	}
	doc, err := options.Creation.SaveDocument(ctx, f.session, wid, project, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: content})
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := options.Creation.PreviewNarrationAlignment(ctx, f.session, wid, project, creation.NarrationAlignmentInput{
		ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision, TrackID: "source-narration",
		Transcript: "独立旁白", Method: "imported_timestamps", Sentences: []creation.NarrationSentence{{StartMs: "700", EndMs: "2900", Text: "独立旁白"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	doc, err = options.Creation.AdoptNarrationAlignment(ctx, f.session, wid, project, candidate)
	if err != nil {
		t.Fatal(err)
	}
	check, err := options.Assets.RunProjectLicenseCheck(ctx, f.session, wid, project, doc.ProjectRevision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = options.Assets.ConfirmProjectLicenseCheck(ctx, f.session, wid, project, check.ID, doc.ProjectRevision); err != nil {
		t.Fatal(err)
	}
	doc, err = options.Creation.ConfirmDocument(ctx, f.session, wid, project, creation.DocumentConfirmation{ExpectedRevision: doc.Revision, ExpectedProjectRevision: doc.ProjectRevision})
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func browserNarrationWAV() []byte {
	const sampleRate, seconds = 16000, 7
	pcm := make([]byte, 2*sampleRate*seconds)
	for sample := range sampleRate * seconds {
		if sample >= 700*sampleRate/1000 && sample < 2900*sampleRate/1000 {
			value := int16(1000 * math.Sin(2*math.Pi*440*float64(sample)/sampleRate))
			binary.LittleEndian.PutUint16(pcm[2*sample:], uint16(value))
		}
	}
	wav := make([]byte, 44+len(pcm))
	copy(wav, "RIFF")
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[16:], 16)
	binary.LittleEndian.PutUint16(wav[20:], 1)
	binary.LittleEndian.PutUint16(wav[22:], 1)
	binary.LittleEndian.PutUint32(wav[24:], sampleRate)
	binary.LittleEndian.PutUint32(wav[28:], 2*sampleRate)
	binary.LittleEndian.PutUint16(wav[32:], 2)
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], uint32(len(pcm)))
	copy(wav[44:], pcm)
	return wav
}

type browserWorkPublication struct {
	VersionID string                     `json:"workVersionId"`
	File      application.WorkReviewFile `json:"file"`
}

// The fixture publishes synthetic output and technical evidence through fenced
// composition. It has no byte replica or machine review producer.
func deliverBrowserTaskNotification(ctx context.Context, f marketingConfirmationHTTPFixture, projects *application.Service, task, expected string) error {
	var outcome creation.TaskOutcome
	err := f.h.transactions.WithWorkspaceTx(ctx, f.session, f.workspace.ID, func(tx *sql.Tx) error {
		var err error
		outcome, err = projects.ReconcileTaskOutcomeTx(ctx, tx, f.workspace.ID, task, application.TaskOutcomeTrigger{})
		return err
	})
	if err != nil {
		return err
	}
	if outcome.Status != expected {
		return identity.ErrConflict
	}
	var event string
	err = f.h.db.QueryRowContext(ctx, `SELECT id::text FROM creation_task_outcome_events WHERE workspace_id=$1 AND video_task_id=$2 AND revision=$3`, f.workspace.ID, task, outcome.Revision).Scan(&event)
	if err != nil {
		return err
	}
	source := application.NewTaskNotifications(f.h.transactions)
	for range 2 {
		if _, err := source.Deliver(ctx, f.workspace.ID, event); err != nil {
			return err
		}
	}
	return nil
}

func publishBrowserWork(ctx context.Context, f marketingConfirmationHTTPFixture, projects *application.Service, project, task string) (browserWorkPublication, error) {
	wid := f.workspace.ID
	var inProject bool
	err := f.h.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM creation_video_tasks WHERE workspace_id=$1 AND project_id=$2 AND id=$3)`, wid, project, task).Scan(&inProject)
	if err != nil {
		return browserWorkPublication{}, err
	}
	if !inProject {
		return browserWorkPublication{}, identity.ErrNotFound
	}
	leases := workflowstore.NewTaskLeases(f.h.transactions, wid, task)
	claim := func(kind string) (workflow.LeasedJob, error) {
		job, found, err := leases.Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: kind}}, 30*time.Second)
		if err == nil && !found {
			err = identity.ErrNotFound
		}
		return job, err
	}
	root, err := claim("storyboard_production")
	if err != nil {
		return browserWorkPublication{}, err
	}
	var graph workflow.DAG
	err = workflowstore.WithinLeaseTx(ctx, f.h.transactions, func(tx *sql.Tx) error {
		store := workflowstore.New(tx)
		_, err := workflow.CompleteJobTx(ctx, store, root.Proof(), workflow.JobCompletion{ID: identity.NewID(), Status: "succeeded"}, func(ctx context.Context, result workflow.JobResult) error {
			var err error
			graph, err = workflow.InstallDAGTx(ctx, store, result, workflow.DAGPlan{Nodes: []workflow.DAGNodeSpec{
				{Key: "compose", Kind: "compose", InputDigest: strings.Repeat("a", 64), SpecDigest: strings.Repeat("b", 64)},
			}})
			return err
		})
		return err
	})
	if err != nil {
		return browserWorkPublication{}, err
	}
	version, err := projects.PrepareWorkVersion(ctx, f.session, wid, project, application.WorkVersionInput{GraphID: graph.ID, NodeKey: "compose"})
	if err != nil {
		return browserWorkPublication{}, err
	}
	job, err := claim("compose")
	if err != nil {
		return browserWorkPublication{}, err
	}
	file := application.WorkReviewFile{FileID: identity.NewID(), FileVersionID: identity.NewID(), SHA256: strings.Repeat("c", 64)}
	resultID := identity.NewID()
	assessments := application.NewWorkAssessments(f.h.transactions, projects, application.WorkAssessmentConfig{
		ProducerRef: "synthetic-browser-mainline",
		VerifyTechnical: func(ctx context.Context, tx *sql.Tx, v media.WorkVersionView, in media.AssessmentInput) (media.AssessmentEvidence, error) {
			at, err := mediastore.New(tx).DBNow(ctx)
			return media.AssessmentEvidence{
				WorkVersionID: v.Version.ID, FileID: in.FileID, FileVersionID: in.FileVersionID, FileSHA256: in.FileSHA256,
				SpecDigest: v.Version.SpecDigest, Stream: in.Stream, State: in.State, EvidenceID: in.EvidenceID,
				EvidenceDigest: strings.Repeat("d", 64), PolicyRef: "synthetic-browser-v1", TechnicalResultID: resultID, OccurredAt: at,
			}, err
		},
	})
	err = workflowstore.WithinLeaseTx(ctx, f.h.transactions, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO files(id,workspace_id,created_by,name,created_at) VALUES($1,$2,$3,'synthetic review fixture',clock_timestamp())`, file.FileID, wid, f.session.UserID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO file_versions(id,workspace_id,file_id,state,sha256,byte_size,media,policy_version,created_at) VALUES($1,$2,$3,'ready',$4,64,'{"kind":"video","contentType":"video/mp4","width":64,"height":64,"durationSeconds":1,"streams":1}','dev-media-v1',clock_timestamp())`, file.FileVersionID, wid, file.FileID, file.SHA256); err != nil {
			return err
		}
		store := workflowstore.New(tx)
		_, err := workflow.CompleteJobTx(ctx, store, job.Proof(), workflow.JobCompletion{ID: resultID, Status: "succeeded"}, func(ctx context.Context, result workflow.JobResult) error {
			if err := workflow.SaveDAGCheckpointTx(ctx, store, result, file.SHA256); err != nil {
				return err
			}
			if _, err := application.BindComposedOutputTx(ctx, tx, result, version.ID, media.FileReference{FileID: file.FileID, VersionID: file.FileVersionID}); err != nil {
				return err
			}
			if _, err := assessments.RecordTechnicalTx(ctx, tx, result, media.AssessmentInput{
				ActionID: identity.NewID(), WorkVersionID: version.ID, FileID: file.FileID, FileVersionID: file.FileVersionID, FileSHA256: file.SHA256,
				Stream: media.TechnicalStream, State: "succeeded", ReasonCode: "SPEC_CONFIRMED", EvidenceID: result.ID,
			}); err != nil {
				return err
			}
			return application.DeclareFinalTaskOutputTx(ctx, tx, result, version.ID)
		})
		return err
	})
	return browserWorkPublication{VersionID: version.ID, File: file}, err
}
