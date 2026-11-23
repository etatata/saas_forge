package application

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/filevault"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/media"
	"dianying.local/backend/internal/testutil"
	"dianying.local/backend/internal/workflow"
)

// Only transport routing and deterministic crash barriers are test-specific.
// The child runs the real Worker, M1 handlers, captures and fenced publication.
type m1CrashProcessConfig struct {
	Generation                                                 json.RawMessage
	Schema, Directory, Provider, Objects, Image, Kind, Barrier string
	Certificate                                                []byte
	At, WallStart                                              time.Time
}

func m1CrashWrite(t *testing.T, path string, v any) {
	t.Helper()
	raw, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path+".tmp", raw, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename(path+".tmp", path); e != nil {
		t.Fatal(e)
	}
}

func TestM1CrashWorkerProcessHelper(t *testing.T) {
	path := os.Getenv("TEST_M1_CRASH_CONFIG")
	if path == "" {
		return
	}
	raw, e := os.ReadFile(path)
	var c m1CrashProcessConfig
	if e != nil || json.Unmarshal(raw, &c) != nil || !regexp.MustCompile(`^test_[0-9a-f]{24}$`).MatchString(c.Schema) {
		t.Fatal("invalid disposable M1 process scope")
	}
	u, e := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		t.Fatal("invalid disposable database")
	}
	q := u.Query()
	q.Set("search_path", c.Schema)
	u.RawQuery = q.Encode()
	db, e := sql.Open("pgx", u.String())
	if e != nil {
		t.Fatal("disposable database unavailable")
	}
	defer db.Close()
	// Match Worker bootstrap so opening the pool has its own bounded budget.
	startup, stopStartup := context.WithTimeout(context.Background(), 5*time.Second)
	e = db.PingContext(startup)
	stopStartup()
	if e != nil {
		t.Fatal("disposable database unavailable")
	}
	transactions := identityinfra.Transactions{DB: db}
	var cfg M1GenerationConfig
	if e = json.Unmarshal(c.Generation, &cfg); e != nil {
		t.Fatal(e)
	}
	cfg.Clock = func() time.Time { return c.At.Add(time.Since(c.WallStart)) }
	cfg.Objects, e = filevault.NewLocalStore(c.Objects)
	if e != nil {
		t.Fatal(e)
	}
	cfg.Validator = m1TestValidator{}
	if c.Image != "" {
		cfg.Validator = filevault.DockerValidator{Image: c.Image}
	}
	pool := x509.NewCertPool()
	cert, e := x509.ParseCertificate(c.Certificate)
	if e != nil {
		t.Fatal(e)
	}
	pool.AddCert(cert)
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}
	defer transport.CloseIdleConnections()
	cfg.Client = &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		if c.Barrier == "permit" && r.Method == http.MethodPost {
			m1CrashWrite(t, filepath.Join(c.Directory, "barrier.json"), "permit")
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
		copy := r.Clone(r.Context())
		target := *r.URL
		target.Host = c.Provider
		copy.URL = &target
		copy.Host = target.Host
		return transport.RoundTrip(copy)
	})}
	create, e := creation.New(nil, cfg.Clock).WithInputConfig([]byte(strings.Repeat("D", 32)), creation.InputPorts{})
	if e != nil {
		t.Fatal(e)
	}
	asset := assets.New(assets.Config{}, cfg.Objects, cfg.Validator, cfg.Clock)
	runtime, e := NewM1MarketingRuntime(transactions, create, asset, cfg)
	if e != nil {
		t.Fatal("construct real M1 runtime", e)
	}
	var handler WorkflowStageHandler
	for _, h := range runtime.Handlers {
		if h.Route.Kind == c.Kind {
			handler = h
		}
	}
	if handler.Execute == nil {
		t.Fatal("M1 handler missing")
	}
	execute := handler.Execute
	handler.Execute = func(ctx context.Context, in WorkflowStageInput) (WorkflowStageResult, error) {
		m1CrashWrite(t, filepath.Join(c.Directory, "ready.json"), in.Job)
		out, e := execute(ctx, in)
		if e == nil && out.Publish != nil && c.Barrier == "artifact" {
			m1CrashWrite(t, filepath.Join(c.Directory, "barrier.json"), "artifact")
			<-ctx.Done()
			return WorkflowStageResult{}, ctx.Err()
		}
		return out, e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	backend, e := NewTaskScopedWorkflowExecutionBackend(transactions, create, cfg.WorkspaceID, cfg.TaskID, cfg.Clock)
	if e != nil {
		t.Fatal(e)
	}
	worker := WorkflowWorker{Backend: WithM1Reconciliation(backend, runtime.Reconcile, runtime.SuspendedWait), Handlers: []WorkflowStageHandler{handler}, Config: WorkflowWorkerConfig{PollInterval: 10 * time.Millisecond, LeaseTTL: 8 * time.Second, HeartbeatInterval: 200 * time.Millisecond, DatabaseTimeout: 5 * time.Second, JobTimeout: 40 * time.Second, ShutdownTimeout: 2 * time.Second}, Observe: func(event WorkflowWorkerEvent) {
		if event.Event == "workflow.job.completed" || event.Event == "workflow.job.deferred" {
			m1CrashWrite(t, filepath.Join(c.Directory, "finished.json"), event.Event)
			cancel() // One actual dispatch per helper, including durable deferral.
		}
	}}
	if e = worker.Run(ctx); e != nil {
		t.Fatal("real M1 worker failed", e)
	}
}

type m1CrashProvider struct {
	mu         sync.Mutex
	mode, kind string
	posts      map[string]int
	queries    []string
	gets       int
	reached    chan struct{}
	release    chan struct{}
	server     *httptest.Server
	video      []byte
	preview    *http.Client
}

func newM1CrashProvider(t *testing.T, image string) *m1CrashProvider {
	t.Helper()
	p := &m1CrashProvider{posts: map[string]int{}, reached: make(chan struct{}, 1), release: make(chan struct{}), preview: m1PreviewClient(t)}
	if image != "" {
		var e error
		p.video, e = syntheticBlueVideo(t, image)
		if e != nil {
			t.Fatal("synthetic video generation", e)
		}
	}
	p.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			body, e := io.ReadAll(io.LimitReader(r.Body, 2<<20))
			if e != nil || !json.Valid(body) {
				http.Error(w, "invalid synthetic request", http.StatusBadRequest)
				return
			}
		}
		kind := "keyframe"
		if strings.Contains(r.URL.Path, "text-generation") {
			kind = "stage_start"
		}
		if strings.Contains(r.URL.Path, "video-synthesis") {
			kind = "video"
		}
		query := strings.Contains(r.URL.Path, "/tasks/")
		p.mu.Lock()
		if r.Method == http.MethodPost {
			p.posts[kind]++
		} else if query {
			p.queries = append(p.queries, r.URL.Path)
		} else {
			p.gets++
		}
		block := (p.mode == "accepted" && p.kind == kind && r.Method == http.MethodPost) || (p.mode == "known_id" && query)
		p.mu.Unlock()
		if block {
			select {
			case p.reached <- struct{}{}:
			default:
			}
			select {
			case <-p.release:
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "video-synthesis"):
			io.WriteString(w, `{"request_id":"crash-video-submit","output":{"task_id":"crash-original-video","task_status":"PENDING"}}`)
		case query:
			if r.URL.Path != "/api/v1/tasks/crash-original-video" {
				http.Error(w, "wrong original task", http.StatusBadRequest)
				return
			}
			io.WriteString(w, `{"output":{"task_id":"crash-original-video","task_status":"SUCCEEDED","video_url":"https://dashscope-test.oss-accelerate.aliyuncs.com/crash.mp4"},"usage":{"duration":6,"input_video_duration":0,"output_video_duration":6,"video_count":1,"SR":720}}`)
		case strings.HasSuffix(r.URL.Path, "crash.mp4"):
			w.Header().Set("Content-Type", "video/mp4")
			w.Write(p.video)
		default:
			response, e := p.preview.Transport.RoundTrip(r)
			if e != nil {
				http.Error(w, "synthetic provider failed", 500)
				return
			}
			defer response.Body.Close()
			w.WriteHeader(response.StatusCode)
			io.Copy(w, response.Body)
		}
	}))
	t.Cleanup(func() { close(p.release); p.server.Close() })
	return p
}

func (p *m1CrashProvider) client() *http.Client {
	transport := p.server.Client().Transport
	return &http.Client{Transport: m1RoundTrip(func(r *http.Request) (*http.Response, error) {
		copy := r.Clone(r.Context())
		target := *r.URL
		target.Host = p.server.Listener.Addr().String()
		copy.URL = &target
		copy.Host = target.Host
		return transport.RoundTrip(copy)
	})}
}

func startM1CrashProcess(t *testing.T, databaseURL string, c m1CrashProcessConfig) *workflowTestProcess {
	t.Helper()
	c.Directory = t.TempDir()
	path := filepath.Join(c.Directory, "config.json")
	m1CrashWrite(t, path, c)
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	p := &workflowTestProcess{done: make(chan struct{}), ready: filepath.Join(c.Directory, "ready.json")}
	p.cmd = exec.Command(exe, "-test.run=^TestM1CrashWorkerProcessHelper$", "-test.count=1")
	p.cmd.Env = append(os.Environ(), "TEST_DATABASE_URL="+databaseURL, "TEST_M1_CRASH_CONFIG="+path)
	p.cmd.Stdout = &p.output
	p.cmd.Stderr = &p.output
	if e = p.cmd.Start(); e != nil {
		t.Fatal(e)
	}
	go func() { p.err = p.cmd.Wait(); close(p.done) }()
	t.Cleanup(func() {
		_ = p.cmd.Process.Kill()
		select {
		case <-p.done:
		case <-time.After(5 * time.Second):
			t.Error("M1 helper did not exit")
		}
	})
	return p
}

func waitM1Crash(t *testing.T, p *workflowTestProcess, condition func() bool) {
	t.Helper()
	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		if condition() {
			return
		}
		select {
		case <-p.done:
			t.Fatalf("M1 helper exited before boundary: %v\n%s", p.err, p.output.String())
		case <-deadline.C:
			t.Fatal("M1 crash boundary not reached")
		case <-tick.C:
		}
	}
}

func m1CrashReady(t *testing.T, p *workflowTestProcess) workflow.LeasedJob {
	t.Helper()
	var job workflow.LeasedJob
	waitM1Crash(t, p, func() bool { raw, e := os.ReadFile(p.ready); return e == nil && json.Unmarshal(raw, &job) == nil })
	if job.JobID == "" || p.cmd.Process.Pid == os.Getpid() {
		t.Fatal("M1 execution not isolated")
	}
	return job
}

type m1CrashFacts struct {
	Attempt, RequestKey, State, External, Output, Digest, FileVersion, Cost, CostState string
	Attempts, Permits, Reservations, Outputs, Publications, Results, Charges           int
	Held                                                                               int64
	Active                                                                             int
	ActualUnknown                                                                      bool
	ByteSize                                                                           int64
	Admitted                                                                           time.Time
}

func readM1CrashFacts(t *testing.T, db *sql.DB, job workflow.LeasedJob) m1CrashFacts {
	t.Helper()
	var f m1CrashFacts
	e := db.QueryRow(`SELECT a.id::text,a.provider_request_key::text,
	 (SELECT state FROM ai_submission_observations WHERE attempt_id=a.id ORDER BY sequence DESC LIMIT 1),
	 COALESCE((SELECT external_id FROM ai_attempt_external_ids WHERE attempt_id=a.id),''),
	 (SELECT count(*) FROM ai_attempts WHERE job_id=a.job_id),
	 (SELECT count(*) FROM ai_submission_observations WHERE attempt_id=a.id AND state='submitting'),
	 (SELECT count(*) FROM ai_execution_reservations WHERE attempt_id=a.id),
	 (SELECT COALESCE(sum(micros),0) FROM ai_execution_reservations WHERE attempt_id=a.id),
	 (SELECT admitted_at FROM ai_execution_control_status WHERE attempt_id=a.id),
	 (SELECT id::text FROM billing_cost_events WHERE source_id=a.id),
	 (SELECT state FROM billing_cost_revisions r JOIN billing_cost_events c ON c.id=r.event_id WHERE c.source_id=a.id ORDER BY revision DESC LIMIT 1),
	 (SELECT count(*) FROM creation_stage_outputs WHERE job_id=a.job_id),
	 (SELECT count(*) FROM creation_stage_publications WHERE job_id=a.job_id),
	 (SELECT count(*) FROM workflow_job_results WHERE job_id=a.job_id),
	 (SELECT count(*) FROM billing_settlement_actions WHERE document->'Fact'->>'OutputID' IN (SELECT id::text FROM creation_stage_outputs WHERE job_id=a.job_id)),
	 COALESCE((SELECT id::text FROM creation_stage_outputs WHERE job_id=a.job_id),''),
	 COALESCE((SELECT digest FROM creation_stage_outputs WHERE job_id=a.job_id),''),
	 COALESCE((SELECT file_version_id::text FROM creation_stage_outputs WHERE job_id=a.job_id),''),
     COALESCE((SELECT byte_size FROM creation_stage_outputs WHERE job_id=a.job_id),0),
     (SELECT count(*) FROM ai_execution_active_attempts(a.provider,a.account_ref,a.region) WHERE attempt_id=a.id),
     (SELECT actual_amount IS NULL AND NOT free_confirmed FROM billing_cost_revisions r JOIN billing_cost_events c ON c.id=r.event_id WHERE c.source_id=a.id ORDER BY revision DESC LIMIT 1)
	 FROM ai_attempts a WHERE a.job_id=$1`, job.JobID).Scan(&f.Attempt, &f.RequestKey, &f.State, &f.External, &f.Attempts, &f.Permits, &f.Reservations, &f.Held, &f.Admitted, &f.Cost, &f.CostState, &f.Outputs, &f.Publications, &f.Results, &f.Charges, &f.Output, &f.Digest, &f.FileVersion, &f.ByteSize, &f.Active, &f.ActualUnknown)
	if e != nil {
		t.Fatal("read durable M1 crash facts", e)
	}
	return f
}

func TestM1WorkerCrashRecoveryAcrossExternalEffects(t *testing.T) {
	for _, tc := range []struct{ kind, barrier string }{
		{"stage_start", "permit"}, {"stage_start", "accepted"}, {"stage_start", "artifact"},
		{"keyframe", "accepted"}, {"keyframe", "artifact"},
		{"video", "accepted"}, {"video", "known_id"}, {"video", "artifact"},
	} {
		t.Run(tc.kind+"/"+tc.barrier, func(t *testing.T) {
			image := os.Getenv("TEST_MEDIA_IMAGE")
			if tc.kind != "stage_start" && image == "" {
				t.Skip("isolated media decoder required")
			}
			finish := testutil.FixturePhase(t, "crash.setup")
			f, admitted, cfg := m1GenerationFixture(t)
			var videoImage string
			if tc.kind == "video" {
				videoImage = image
			}
			provider := newM1CrashProvider(t, videoImage)
			cfg.Client = provider.client()
			objectDirectory := filepath.Join(t.TempDir(), "objects")
			var e error
			cfg.Objects, e = filevault.NewLocalStore(objectDirectory)
			if e != nil {
				t.Fatal(e)
			}
			if image != "" {
				cfg.Validator = filevault.DockerValidator{Image: image}
			}
			if tc.kind == "video" {
				cfg.Composition = &media.CompositionRenderConfig{Directory: filepath.Join(t.TempDir(), "compose"), Image: image, Timeout: 45 * time.Second, MaxInputBytes: 64 << 20, MaxOutputBytes: 32 << 20, TemporaryBytes: 40 << 20}
			}
			runtime, e := NewM1MarketingRuntime(f.transactions, f.creation, f.service.assets, cfg)
			if e != nil {
				t.Fatal(e)
			}
			backend := NewWorkflowExecutionBackend(f.transactions, f.creation, f.now)
			if tc.kind != "stage_start" {
				runM1Stage(t, backend, runtime.Handlers, "stage_start")
				if e = runtime.Reconcile(context.Background()); e != nil {
					t.Fatal(e)
				}
			}
			if tc.kind == "video" {
				f.service.assets = assets.New(AssetsConfig(f.auth, f.transactions, f.creation), cfg.Objects, cfg.Validator, f.now)
				runM1Stage(t, backend, runtime.Handlers, "keyframe")
				if e = runtime.Reconcile(context.Background()); e != nil {
					t.Fatal(e)
				}
				prepareM1ConfirmedVideo(t, f, admitted, cfg, backend, runtime)
			}
			var schema string
			if e = f.db.QueryRow(`SELECT current_schema()`).Scan(&schema); e != nil {
				t.Fatal(e)
			}
			var composition any
			if cfg.Composition != nil {
				composition = map[string]any{"Directory": cfg.Composition.Directory, "Image": cfg.Composition.Image, "Timeout": cfg.Composition.Timeout, "MaxInputBytes": cfg.Composition.MaxInputBytes, "MaxOutputBytes": cfg.Composition.MaxOutputBytes, "TemporaryBytes": cfg.Composition.TemporaryBytes}
			}
			serial, e := json.Marshal(map[string]any{
				"Controls": cfg.Controls, "Models": cfg.Models, "WorkspaceID": cfg.WorkspaceID, "TaskID": cfg.TaskID,
				"BaseURL": cfg.BaseURL, "APIKey": cfg.APIKey, "DatabaseTimeout": cfg.DatabaseTimeout,
				"ScriptTimeout": cfg.ScriptTimeout, "ImageTimeout": cfg.ImageTimeout, "VideoWait": cfg.VideoWait, "VideoPollInterval": cfg.VideoPollInterval,
				"Budget":      cfg.Budget,
				"Capture":     map[string]any{"Key": cfg.Capture.Key, "KeyID": cfg.Capture.KeyID, "MaxBytes": cfg.Capture.MaxBytes, "RetainBytes": cfg.Capture.RetainBytes, "SegmentBytes": cfg.Capture.SegmentBytes, "FailureTimeout": cfg.Capture.FailureTimeout},
				"Composition": composition,
			})
			if e != nil {
				t.Fatal(e)
			}
			c := m1CrashProcessConfig{Generation: serial, Schema: schema, Provider: provider.server.Listener.Addr().String(), Objects: objectDirectory, Image: image, Kind: tc.kind, Barrier: tc.barrier, Certificate: provider.server.Certificate().Raw, At: f.now(), WallStart: time.Now()}
			provider.mu.Lock()
			provider.mode = tc.barrier
			provider.kind = tc.kind
			provider.mu.Unlock()
			databaseURL := testutil.ReconnectURL(t, f.db)
			finish()
			finish = testutil.FixturePhase(t, "crash.first_ready")
			first := startM1CrashProcess(t, databaseURL, c)
			old := m1CrashReady(t, first)
			finish()
			finish = testutil.FixturePhase(t, "crash.barrier")
			if tc.barrier == "accepted" || tc.barrier == "known_id" {
				waitM1Crash(t, first, func() bool {
					select {
					case <-provider.reached:
						return true
					default:
						return false
					}
				})
			} else {
				waitM1Crash(t, first, func() bool {
					_, e := os.Stat(filepath.Join(filepath.Dir(first.ready), "barrier.json"))
					return e == nil
				})
			}
			finish()
			finish = testutil.FixturePhase(t, "crash.pre_kill_verify")
			before := readM1CrashFacts(t, f.db, old)
			creditsBefore := marketingRepairFinancialSnapshot(t, f)
			if before.Attempts != 1 || before.Permits != 1 || before.Reservations != 1 || before.Held <= 0 || before.Admitted.IsZero() || before.Cost == "" || before.CostState != "unknown" || !before.ActualUnknown || before.Publications != 0 || before.Results != 0 || before.Charges != 0 {
				t.Fatal("boundary lacked durable permit, costs or unpublished scope", before)
			}
			if tc.barrier == "artifact" && (before.Output == "" || before.Digest == "") {
				t.Fatal("artifact boundary had no immutable output", before)
			}
			// Retain the actual callback from the original leased scope, not a
			// synthetic Publish function, to verify its fence after expiry.
			var staleResult WorkflowStageResult
			if tc.barrier == "artifact" {
				input, e := backend.Load(context.Background(), old)
				if e != nil {
					t.Fatal(e)
				}
				for _, h := range runtime.Handlers {
					if h.Route.Kind == tc.kind {
						staleResult, e = h.Execute(context.Background(), input)
					}
				}
				if e != nil || staleResult.Publish == nil {
					t.Fatal("restore original unpublished callback", e)
				}
				if before.FileVersion != "" {
					if _, e = filevault.ReadVerified(cfg.Objects, before.FileVersion, before.Digest, before.ByteSize); e != nil {
						t.Fatal("cached file bytes unavailable before crash", e)
					}
				}
			}
			provider.mu.Lock()
			beforeQueries, beforeGets := len(provider.queries), provider.gets
			provider.mu.Unlock()
			finish()
			finish = testutil.FixturePhase(t, "crash.kill")
			first.stop(t, os.Kill, false)
			finish()
			finish = testutil.FixturePhase(t, "crash.lease_expiry")
			var until time.Time
			if e = f.db.QueryRow(`SELECT lease_until FROM workflow_jobs WHERE id=$1`, old.JobID).Scan(&until); e != nil {
				t.Fatal(e)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			waitLeaseExpiry(t, ctx, f.db, until)
			finish()
			if staleResult.Publish != nil {
				if e = backend.Complete(context.Background(), old, kernel.NewID(), staleResult); !errors.Is(e, workflow.ErrLeaseLost) {
					t.Fatal("expired original callback was not fenced", e)
				}
				if actual := readM1CrashFacts(t, f.db, old); actual != before {
					t.Fatal("stale callback changed durable facts", before, actual)
				}
			}
			provider.mu.Lock()
			provider.mode = ""
			provider.mu.Unlock()
			c.Barrier = ""
			finish = testutil.FixturePhase(t, "crash.replacement_ready")
			second := startM1CrashProcess(t, databaseURL, c)
			current := m1CrashReady(t, second)
			finish()
			if current.JobID != old.JobID || current.RunID != old.RunID || current.OwnerID == old.OwnerID || current.Fence != old.Fence+1 {
				t.Fatal("did not naturally take over original job", old, current)
			}
			finish = testutil.FixturePhase(t, "crash.replacement_complete")
			select {
			case <-second.done:
				if second.err != nil {
					t.Fatalf("recovery failed: %v\n%s", second.err, second.output.String())
				}
			case <-time.After(20 * time.Second):
				t.Fatal("M1 recovery did not finish")
			}
			finish()
			defer testutil.FixturePhase(t, "crash.verify_replay")()
			after := readM1CrashFacts(t, f.db, current)
			if actual := marketingRepairFinancialSnapshot(t, f); (tc.barrier == "permit" || tc.barrier == "accepted") && !reflect.DeepEqual(actual, creditsBefore) {
				t.Fatal("crash recovery changed credits or native budget", creditsBefore, actual)
			}
			if after.Attempt != before.Attempt || after.RequestKey != before.RequestKey || after.Cost != before.Cost || after.Attempts != 1 || after.Permits != 1 || after.Reservations != 1 || after.Held != before.Held || !after.Admitted.Equal(before.Admitted) {
				t.Fatal("restart changed original attempt, cost or hold", before, after)
			}
			provider.mu.Lock()
			posts := provider.posts[tc.kind]
			queries := append([]string(nil), provider.queries...)
			gets := provider.gets
			provider.mu.Unlock()
			wantPosts := 1
			if tc.barrier == "permit" {
				wantPosts = 0
			}
			if posts != wantPosts {
				t.Fatal("restart repeated paid POST", posts, wantPosts)
			}
			if tc.barrier == "permit" || tc.barrier == "accepted" {
				if after.External != "" || after.Outputs != 0 || after.Results != 0 || after.Publications != 0 || after.Charges != 0 || len(queries) != 0 || after.CostState != "unknown" || !after.ActualUnknown || after.Active != 1 || (after.State != "submitting" && after.State != "unknown") {
					t.Fatal("unknown was resubmitted, published or charged", after, queries)
				}
				var reason string
				if e = f.db.QueryRow(`SELECT reason FROM workflow_job_deferrals WHERE job_id=$1 ORDER BY created_at DESC LIMIT 1`, old.JobID).Scan(&reason); e != nil || reason != "reconciling" {
					t.Fatal("unknown did not persist reconciliation wait", reason, e)
				}
			} else {
				if after.Outputs != 1 || after.Publications != 1 || after.Results != 1 {
					t.Fatal("recovery lost or duplicated publication", after)
				}
				if tc.barrier == "artifact" && (len(queries) != beforeQueries || gets != beforeGets) {
					t.Fatal("cached recovery repeated provider I/O", queries, gets, beforeQueries, beforeGets)
				}
				if after.Active != 0 {
					t.Fatal("terminal success retained native account slot", after)
				}
				if after.FileVersion != "" {
					if _, e = filevault.ReadVerified(cfg.Objects, after.FileVersion, after.Digest, after.ByteSize); e != nil {
						t.Fatal("published bytes changed during recovery", e)
					}
				}
				if tc.barrier == "artifact" && (after.Output != before.Output || after.Digest != before.Digest || after.FileVersion != before.FileVersion) {
					t.Fatal("cached artifact identity changed", before, after)
				}
				if tc.barrier == "known_id" && (after.External != "crash-original-video" || !reflect.DeepEqual(queries, []string{"/api/v1/tasks/crash-original-video", "/api/v1/tasks/crash-original-video"})) {
					t.Fatal("did not only query original video task", after, queries)
				}
				if after.Charges != 1 {
					t.Fatal("real Worker completion did not settle recovered output once", after)
				}
				if staleResult.Publish != nil {
					if e = backend.Complete(context.Background(), old, kernel.NewID(), staleResult); !errors.Is(e, workflow.ErrLeaseLost) {
						t.Fatal("old fence published after takeover", e)
					}
					if actual := readM1CrashFacts(t, f.db, current); actual != after {
						t.Fatal("old fence changed current owner facts", after, actual)
					}
				}
				if e = runtime.Reconcile(context.Background()); e != nil {
					t.Fatal(e)
				}
				settled := readM1CrashFacts(t, f.db, current)
				settledCredits := marketingRepairFinancialSnapshot(t, f)
				if settled.Charges != 1 {
					t.Fatal("recovered output not settled once", settled)
				}
				if e = runtime.Reconcile(context.Background()); e != nil {
					t.Fatal(e)
				}
				if actual := marketingRepairFinancialSnapshot(t, f); !reflect.DeepEqual(actual, settledCredits) {
					t.Fatal("duplicate consumer changed wallet or budget", settledCredits, actual)
				}
				if replay := readM1CrashFacts(t, f.db, current); replay != settled {
					t.Fatal("duplicate consumer changed durable facts", settled, replay)
				}
			}
		})
	}
}
