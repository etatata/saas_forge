package application

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"dianying.local/backend/internal/creation"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/testutil"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

// This test-only process runs the same application loop used by cmd/worker.
// Its registered local fixture never calls a provider or produces real media.
func TestWorkflowWorkerProcessHelper(t *testing.T) {
	mode := os.Getenv("TEST_WORKFLOW_PROCESS_MODE")
	if mode == "" {
		return
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	schema := os.Getenv("TEST_WORKFLOW_PROCESS_SCHEMA")
	if !regexp.MustCompile(`^test_[0-9a-f]{24}$`).MatchString(schema) {
		t.Fatal("invalid disposable schema")
	}
	u, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("invalid test database URL")
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal("test database unavailable")
	}
	defer db.Close()
	// Match cmd/worker bootstrap: establish the pool before the short claim
	// budget starts, while keeping startup bounded and signal-cancellable.
	startup, stopStartup := context.WithTimeout(ctx, 5*time.Second)
	err = db.PingContext(startup)
	stopStartup()
	if err != nil {
		t.Fatal("test database unavailable")
	}
	create, err := creation.New(nil, nil).WithInputConfig([]byte(strings.Repeat("D", 32)), creation.InputPorts{})
	if err != nil {
		t.Fatal(err)
	}
	transactions := identityinfra.Transactions{DB: db}
	h := WorkflowStageHandler{Route: workflow.JobRoute{WorkflowType: "marketing_video", Kind: "local_fixture"}, Execute: func(ctx context.Context, in WorkflowStageInput) (WorkflowStageResult, error) {
		if in.Request.Prompt != "合成报价输入" || in.Command.Node == nil || in.Command.Node.Key != "frame" || in.Command.GraphID == "" {
			return WorkflowStageResult{}, errors.New("wrong frozen execution scope")
		}
		ready, err := json.Marshal(struct {
			PID int
			Job workflow.LeasedJob
		}{os.Getpid(), in.Job})
		if err != nil {
			return WorkflowStageResult{}, err
		}
		if err := os.WriteFile(os.Getenv("TEST_WORKFLOW_PROCESS_READY"), ready, 0600); err != nil {
			return WorkflowStageResult{}, err
		}
		if mode == "hold" {
			<-ctx.Done()
			return WorkflowStageResult{}, ctx.Err()
		}
		if mode == "defer" {
			return WorkflowStageResult{Deferral: &WorkflowStageDeferral{Until: time.Now().Add(2 * time.Second), Reason: "external_wait"}}, nil
		}
		return WorkflowStageResult{Status: "succeeded", Publish: func(ctx context.Context, tx *sql.Tx, r workflow.JobResult) error {
			return workflow.SaveDAGCheckpointTx(ctx, workflowstore.New(tx), r, strings.Repeat("b", 64))
		}}, nil
	}}
	config := WorkflowWorkerConfig{PollInterval: 10 * time.Millisecond, LeaseTTL: 800 * time.Millisecond, HeartbeatInterval: 50 * time.Millisecond, DatabaseTimeout: 200 * time.Millisecond, JobTimeout: time.Minute, ShutdownTimeout: 200 * time.Millisecond}
	w := WorkflowWorker{Backend: NewWorkflowExecutionBackend(transactions, create), Handlers: []WorkflowStageHandler{h}, Config: config, Observe: func(event WorkflowWorkerEvent) { _ = json.NewEncoder(os.Stderr).Encode(event) }}
	if err := w.Run(ctx); err != nil {
		t.Fatal("local worker process failed", err)
	}
}

type workflowTestProcess struct {
	cmd    *exec.Cmd
	done   chan struct{}
	err    error
	output bytes.Buffer
	ready  string
}

func startWorkflowTestProcess(t *testing.T, f admissionFixture, mode string) *workflowTestProcess {
	t.Helper()
	var schema string
	if err := f.db.QueryRow(`SELECT current_schema()`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := &workflowTestProcess{done: make(chan struct{}), ready: filepath.Join(t.TempDir(), "ready.json")}
	p.cmd = exec.Command(exe, "-test.run=^TestWorkflowWorkerProcessHelper$", "-test.count=1")
	p.cmd.Env = append(os.Environ(), "TEST_DATABASE_URL="+testutil.ReconnectURL(t, f.db), "TEST_WORKFLOW_PROCESS_MODE="+mode, "TEST_WORKFLOW_PROCESS_SCHEMA="+schema, "TEST_WORKFLOW_PROCESS_READY="+p.ready)
	p.cmd.Stdout = &p.output
	p.cmd.Stderr = &p.output
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { p.err = p.cmd.Wait(); close(p.done) }()
	t.Cleanup(func() {
		_ = p.cmd.Process.Kill()
		select {
		case <-p.done:
		case <-time.After(5 * time.Second):
			t.Error("fixture process did not exit")
		}
	})
	return p
}
func (p *workflowTestProcess) waitReady(t *testing.T) workflow.LeasedJob {
	t.Helper()
	deadline := time.NewTimer(8 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		var ready struct {
			PID int
			Job workflow.LeasedJob
		}
		if raw, err := os.ReadFile(p.ready); err == nil && json.Unmarshal(raw, &ready) == nil {
			if ready.PID == os.Getpid() || ready.PID != p.cmd.Process.Pid {
				t.Fatal("execution did not run in an independent process")
			}
			return ready.Job
		}
		select {
		case <-p.done:
			t.Fatalf("worker exited before dispatch: %v\n%s", p.err, p.output.String())
		case <-deadline.C:
			t.Fatal("independent worker did not dispatch")
		case <-tick.C:
		}
	}
}
func (p *workflowTestProcess) stop(t *testing.T, signal os.Signal, wantSuccess bool) {
	t.Helper()
	if err := p.cmd.Process.Signal(signal); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.done:
		if (p.err == nil) != wantSuccess {
			t.Fatalf("unexpected process exit: %v\n%s", p.err, p.output.String())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("independent worker stop exceeded limit")
	}
}

func TestWorkflowWorkerIndependentProcessHeartbeatsCrashAndTakeover(t *testing.T) {
	f, _, _ := dagFixture(t)
	first := startWorkflowTestProcess(t, f, "hold")
	old := first.waitReady(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var until time.Time
	for {
		if err := f.db.QueryRowContext(ctx, `SELECT lease_until FROM workflow_jobs WHERE id=$1`, old.JobID).Scan(&until); err != nil {
			t.Fatal(err)
		}
		if until.After(old.LeaseUntil.Add(100 * time.Millisecond)) {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("independent worker did not heartbeat")
		case <-time.After(10 * time.Millisecond):
		}
	}
	first.stop(t, os.Kill, false)
	// No operator reset: wait for the persisted lease to expire naturally.
	waitLeaseExpiry(t, ctx, f.db, until)
	second := startWorkflowTestProcess(t, f, "complete")
	current := second.waitReady(t)
	if current.JobID != old.JobID || current.OwnerID == old.OwnerID || current.Fence != old.Fence+1 {
		t.Fatal("crash recovery did not take over the original job")
	}
	for {
		var count int
		if err := f.db.QueryRowContext(ctx, `SELECT count(*) FROM workflow_dag_checkpoints WHERE job_id=$1 AND fence=$2`, current.JobID, current.Fence).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count == 1 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("new process did not publish checkpoint")
		case <-time.After(10 * time.Millisecond):
		}
	}
	second.stop(t, syscall.SIGTERM, true)
	b := NewWorkflowExecutionBackend(f.transactions, f.creation)
	err := b.Complete(context.Background(), old, "00000000-0000-4000-8000-000000000099", WorkflowStageResult{Status: "succeeded", Publish: func(context.Context, *sql.Tx, workflow.JobResult) error {
		t.Error("old process publication callback ran")
		return nil
	}})
	if !errors.Is(err, workflow.ErrLeaseLost) {
		t.Fatal("old process proof was accepted", err)
	}
	var tasks, results, checkpoints, attempts int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM creation_video_tasks),(SELECT count(*) FROM workflow_job_results),(SELECT count(*) FROM workflow_dag_checkpoints),(SELECT count(*) FROM ai_attempts)`).Scan(&tasks, &results, &checkpoints, &attempts); err != nil {
		t.Fatal(err)
	}
	if tasks != 1 || results != 2 || checkpoints != 1 || attempts != 0 {
		t.Fatal("process recovery duplicated task/result/checkpoint or invented provider evidence", tasks, results, checkpoints, attempts)
	}
}

func TestWorkflowWorkerIndependentProcessGracefulStopPreservesUnfinishedJob(t *testing.T) {
	f, _, _ := dagFixture(t)
	p := startWorkflowTestProcess(t, f, "hold")
	j := p.waitReady(t)
	p.stop(t, syscall.SIGTERM, true)
	var status string
	var fence, results int
	if err := f.db.QueryRow(`SELECT status,fence,(SELECT count(*) FROM workflow_job_results WHERE job_id=$1) FROM workflow_jobs WHERE id=$1`, j.JobID).Scan(&status, &fence, &results); err != nil {
		t.Fatal(err)
	}
	if status != "running" || fence != 1 || results != 0 {
		t.Fatal("process stop fabricated an execution terminal state", status, fence, results)
	}
}

func TestWorkflowWorkerIndependentProcessDeferralSurvivesRestart(t *testing.T) {
	f, _, _ := dagFixture(t)
	first := startWorkflowTestProcess(t, f, "defer")
	original := first.waitReady(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var until time.Time
	for {
		err := f.db.QueryRowContext(ctx, `SELECT next_run_at FROM workflow_job_deferrals WHERE job_id=$1 AND fence=$2`, original.JobID, original.Fence).Scan(&until)
		if err == nil {
			break
		}
		if !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
			t.Fatal("process did not commit wait")
		case <-time.After(5 * time.Millisecond):
		}
	}
	first.stop(t, os.Kill, false)
	var waiting bool
	if e := f.db.QueryRowContext(ctx, `SELECT status='queued' AND lease_owner IS NULL AND lease_until IS NULL AND next_run_at=$2 AND clock_timestamp()<$2 FROM workflow_jobs WHERE id=$1`, original.JobID, until).Scan(&waiting); e != nil || !waiting {
		t.Fatal("crash lost committed wait", waiting, e)
	}
	second := startWorkflowTestProcess(t, f, "complete")
	current := second.waitReady(t)
	if current.JobID != original.JobID || current.RunID != original.RunID || current.RequestID != original.RequestID || current.Fence != original.Fence+1 || current.OwnerID == original.OwnerID {
		t.Fatal("waiting process restart changed identity", current)
	}
	var due bool
	if e := f.db.QueryRowContext(ctx, `SELECT clock_timestamp()>=$1`, until).Scan(&due); e != nil || !due {
		t.Fatal("new process executed before due time", due, e)
	}
	for {
		var count int
		if e := f.db.QueryRowContext(ctx, `SELECT count(*) FROM workflow_dag_checkpoints WHERE job_id=$1`, current.JobID).Scan(&count); e != nil {
			t.Fatal(e)
		} else if count == 1 {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("replacement did not publish original checkpoint")
		case <-time.After(5 * time.Millisecond):
		}
	}
	second.stop(t, syscall.SIGTERM, true)
	backend := NewWorkflowExecutionBackend(f.transactions, f.creation)
	if e := backend.Complete(context.Background(), original, kernel.NewID(), WorkflowStageResult{Status: "succeeded", Publish: func(context.Context, *sql.Tx, workflow.JobResult) error { t.Error("old process published"); return nil }}); !errors.Is(e, workflow.ErrLeaseLost) {
		t.Fatal("old waiter remained authoritative", e)
	}
	var receipts, tasks, attempts int
	if e := f.db.QueryRow(`SELECT (SELECT count(*) FROM workflow_job_deferrals),(SELECT count(*) FROM creation_video_tasks),(SELECT count(*) FROM ai_attempts)`).Scan(&receipts, &tasks, &attempts); e != nil || receipts != 1 || tasks != 1 || attempts != 0 {
		t.Fatal("restart duplicated wait/task or invented native execution", receipts, tasks, attempts, e)
	}
}
