package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/assets"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/catalogtest"
	catalogstore "dianying.local/backend/internal/catalog/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring"
	"dianying.local/backend/internal/workflow"
	workflowstore "dianying.local/backend/internal/workflow/store"
)

func TestAdminWorkspaceTasksReadAggregatedFailureWithCurrentPermission(t *testing.T) {
	h := newAdminHarness(t)
	ctx := context.Background()
	var databaseNow time.Time
	if err := h.db.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&databaseNow); err != nil {
		t.Fatal(err)
	}
	*h.now = databaseNow.UTC().Truncate(time.Second)
	token, w := h.merchant()
	session, e := h.svc.Authenticate(ctx, identity.Merchant, token)
	if e != nil {
		t.Fatal(e)
	}
	now := func() time.Time { return *h.now }
	cat, e := catalogstore.NewService(h.transactions, catalog.Config{Now: now})
	if e != nil {
		t.Fatal(e)
	}
	actor, e := catalogtest.Admin(ctx, h.db, "outcome-catalog@example.test")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = catalogtest.PublishSkill(ctx, h.db, actor, "marketing_video", "营销视频"); e != nil {
		t.Fatal(e)
	}
	chain, e := catalogtest.Publish(ctx, h.db, actor, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	if e != nil {
		t.Fatal(e)
	}
	refs := creationstore.ReferenceQueries{Skill: catalogstore.DraftSkillQuery(cat)}
	create, e := creationstore.NewService(h.transactions, now).WithInputConfig([]byte(strings.Repeat("T", 32)), creationstore.InputPorts(h.transactions, refs))
	if e != nil {
		t.Fatal(e)
	}
	var project string
	if e = h.transactions.WithWorkspaceTx(ctx, session, w.ID, func(tx *sql.Tx) error {
		var e error
		project, _, e = create.CreateProject(ctx, creationstore.New(tx, creationstore.References{}), w.ID, session.UserID, "outcome project", "outcome-project")
		return e
	}); e != nil {
		t.Fatal(e)
	}
	draft, e := create.SaveInput(ctx, session, w.ID, "outcome-draft", creation.InputWrite{ExpectedRevision: "0", Mode: "guided", Content: creation.InputContent{Prompt: "合成私有正文不进入查询", Preferences: map[string]json.RawMessage{}}})
	if e != nil {
		t.Fatal(e)
	}
	asset := assets.New(application.AssetsConfig(h.svc, h.transactions, create), nil, nil, now)
	bill := billingstore.NewService(h.transactions, now)
	app := application.New(h.transactions, bill, create, asset, nil, now).WithAdmissionReferences(refs)
	admitted, e := app.SubmitInput(ctx, session, w.ID, creation.AdmissionInput{ProjectRef: project, DraftID: draft.ID, Revision: draft.Revision, LicenseRegion: "CN", Key: "outcome-send"})
	if e != nil {
		t.Fatal(e)
	}
	var intent creation.StageIntent
	if e = h.transactions.WithWorkspaceTx(ctx, session, w.ID, func(tx *sql.Tx) error {
		var e error
		intent, e = create.PrepareConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), session, w.ID, creation.IntentInput{ProjectRef: project, VideoTaskID: admitted.VideoTaskID, Stage: "production"})
		return e
	}); e != nil {
		t.Fatal(e)
	}
	if e = bill.Grant(ctx, session, w.ID, "outcome-grant", 100); e != nil {
		t.Fatal(e)
	}
	if _, e = app.CreateQuote(ctx, session, application.QuoteRequest{ID: "outcome-quote", WorkspaceID: w.ID, ProjectRef: project, ConfirmationID: intent.ConfirmationID, TierID: chain.TierID, Quantity: "1"}); e != nil {
		t.Fatal(e)
	}
	if e = app.ConfirmQuoteAndSubmit(ctx, session, w.ID, project, "outcome-quote", "outcome-confirm"); e != nil {
		t.Fatal(e)
	}
	j, found, e := workflowstore.NewLeases(h.transactions).Claim(ctx, identity.NewID(), []workflow.JobRoute{{WorkflowType: "marketing_video", Kind: "stage_start"}}, 30*time.Second)
	if e != nil || !found {
		t.Fatal(found, e)
	}
	if _, e = application.NewJobResults(h.transactions, create).FailLocally(ctx, j.Proof(), application.LocalJobFailure{CompletionID: identity.NewID(), ReasonCode: "EXECUTION_PREPARATION_FAILED"}); e != nil {
		t.Fatal(e)
	}
	if e = h.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		_, e := app.ReconcileTaskOutcomeTx(ctx, tx, w.ID, admitted.VideoTaskID, application.TaskOutcomeTrigger{})
		return e
	}); e != nil {
		t.Fatal(e)
	}
	reader := h.admin("outcome-reader@example.test", "video_task.read")
	path := "/api/v1/admin/workspaces/" + w.ID + "/video-tasks"
	response := h.call(identity.Admin, "GET", path, reader.token, nil)
	var page monitoring.TaskPage
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &page) != nil || len(page.Items) != 1 || page.Items[0].ID != admitted.VideoTaskID || page.Items[0].Status != "failed" {
		t.Fatal("A16 did not read source aggregate", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "私有正文") || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("unsafe task response")
	}
	listed := h.call(identity.Admin, "GET", "/api/v1/admin/video-tasks?taskId="+admitted.VideoTaskID, reader.token, nil)
	var summaries struct {
		Items []struct {
			ActorID, ExecutionPhase, FailureCause string
			ConfirmedAt, EndedAt                  *time.Time
			Timing                                *struct {
				QueueMs, ExecutionMs, ElapsedMs *int64
			}
		}
	}
	if listed.Code != 200 || json.Unmarshal(listed.Body.Bytes(), &summaries) != nil || len(summaries.Items) != 1 {
		t.Fatalf("read task list summary: %d %s", listed.Code, listed.Body.String())
	}
	source := summaries.Items[0]
	if source.ActorID != session.UserID || source.ExecutionPhase != "production" || source.FailureCause != "internal_execution" ||
		source.ConfirmedAt == nil || source.EndedAt == nil || source.ConfirmedAt.After(*source.EndedAt) {
		t.Fatalf("task list omitted the authorized execution facts: %s", listed.Body.String())
	}
	if source.Timing == nil || source.Timing.QueueMs == nil || source.Timing.ExecutionMs == nil ||
		source.Timing.ElapsedMs == nil || *source.Timing.ElapsedMs != source.EndedAt.Sub(admitted.CreatedAt).Milliseconds() {
		t.Fatalf("terminal task did not report observed timing through its end: %s", listed.Body.String())
	}
	detailPath := "/api/v1/admin/video-tasks/" + admitted.VideoTaskID
	detail := h.call(identity.Admin, "GET", detailPath, reader.token, nil)
	var taskDetail struct {
		Task   monitoring.TaskSummary `json:"task"`
		Events []struct {
			Kind, Status, JobID, Phase, ReasonCode string
		} `json:"events"`
	}
	if detail.Code != 200 || json.Unmarshal(detail.Body.Bytes(), &taskDetail) != nil || taskDetail.Task.ID != admitted.VideoTaskID ||
		detail.Header().Get("Cache-Control") != "no-store" || strings.Contains(detail.Body.String(), "私有正文") {
		t.Fatal("detail did not return safe task facts", detail.Code, detail.Body.String())
	}
	localFailure, terminalFailure := false, false
	for _, event := range taskDetail.Events {
		localFailure = localFailure || (event.Kind == "local_execution_failed" && event.JobID == j.JobID && event.ReasonCode == "EXECUTION_PREPARATION_FAILED")
		terminalFailure = terminalFailure || (event.Kind == "outcome" && event.Status == "failed" && event.Phase == "production")
	}
	if !localFailure || !terminalFailure {
		t.Fatal("timeline lost source facts", taskDetail.Events)
	}
	if invalid := h.call(identity.Admin, "GET", "/api/v1/admin/video-tasks/"+identity.NewID(), reader.token, nil); invalid.Code != 404 {
		t.Fatal("unknown video task", invalid.Code)
	}
	for _, filter := range []struct {
		query string
		want  int
	}{
		{"failurePhase=production&failureReason=EXECUTION_PREPARATION_FAILED", 1},
		{"failurePhase=preview&failureReason=EXECUTION_PREPARATION_FAILED", 0},
		{"failurePhase=production&failureReason=EXECUTION_INPUT_INVALID", 0},
	} {
		res := h.call(identity.Admin, "GET", "/api/v1/admin/video-tasks?workspaceId="+w.ID+"&"+filter.query, reader.token, nil)
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &page) != nil || len(page.Items) != filter.want {
			t.Fatalf("failed execution filter %q: %d %s", filter.query, res.Code, res.Body.String())
		}
	}
	summaryQuery := url.Values{
		"taskId":        {admitted.VideoTaskID},
		"createdFrom":   {admitted.CreatedAt.Add(-time.Hour).Format(time.RFC3339Nano)},
		"createdBefore": {admitted.CreatedAt.Add(time.Hour).Format(time.RFC3339Nano)},
	}
	summary := h.call(identity.Admin, "GET", "/api/v1/admin/video-tasks/summary?"+summaryQuery.Encode(), reader.token, nil)
	var metrics struct {
		FirstRound, Recovery *struct {
			Total, Failed int64
			SuccessRate   *float64
		}
		FailureCauses []struct {
			Phase, Code string
			Tasks       int64
		}
	}
	if summary.Code != 200 || json.Unmarshal(summary.Body.Bytes(), &metrics) != nil || metrics.FirstRound == nil ||
		metrics.FirstRound.Total != 1 || metrics.FirstRound.Failed != 1 || metrics.FirstRound.SuccessRate == nil || *metrics.FirstRound.SuccessRate != 0 ||
		metrics.Recovery == nil || metrics.Recovery.Total != 0 || metrics.Recovery.SuccessRate != nil || len(metrics.FailureCauses) != 1 ||
		metrics.FailureCauses[0].Code != "internal_execution" || metrics.FailureCauses[0].Phase != "production" || metrics.FailureCauses[0].Tasks != 1 {
		t.Fatal("task metrics did not preserve the first failure and independent denominators", summary.Code, summary.Body.String())
	}
	var started, ready, claimed, closed, ended time.Time
	if e = h.db.QueryRow(`SELECT t.created_at,r.ready_at,a.recorded_at,c.recorded_at,x.recorded_at
		FROM creation_video_tasks t JOIN creation_task_outcome_events x ON x.workspace_id=t.workspace_id AND x.video_task_id=t.id AND x.revision=t.outcome_revision
		JOIN workflow_job_timing_events r ON r.workspace_id=t.workspace_id AND r.job_id=$2 AND r.kind='registered'
		JOIN workflow_job_timing_events a ON a.workspace_id=r.workspace_id AND a.job_id=r.job_id AND a.kind='claimed'
		JOIN workflow_job_timing_events c ON c.workspace_id=r.workspace_id AND c.job_id=r.job_id AND c.kind='closed'
		WHERE t.id=$1`, admitted.VideoTaskID, j.JobID).Scan(&started, &ready, &claimed, &closed, &ended); e != nil {
		t.Fatal(e)
	}
	request, e := json.Marshal(monitoring.TaskReportRequest{
		WorkspaceID: &w.ID, FromDate: started.UTC().Format(time.DateOnly), BeforeDate: started.UTC().AddDate(0, 0, 1).Format(time.DateOnly), TimeZone: "UTC",
	})
	if e != nil {
		t.Fatal(e)
	}
	const reports = "/api/v1/admin/video-task-reports"
	created := h.call(identity.Admin, "POST", reports, reader.token, request, "Idempotency-Key", "local-failure-timing")
	var report monitoring.TaskReport
	if created.Code != 201 || json.Unmarshal(created.Body.Bytes(), &report) != nil || report.ID == "" {
		t.Fatalf("timing report: %d %s", created.Code, created.Body.String())
	}
	frozen := h.call(identity.Admin, "GET", reports+"/"+report.ID, reader.token, nil)
	var reportPage monitoring.TaskReportPage
	if frozen.Code != 200 || json.Unmarshal(frozen.Body.Bytes(), &reportPage) != nil || len(reportPage.Items) != 1 || reportPage.Items[0].ID != admitted.VideoTaskID {
		t.Fatalf("timing page: %d %s", frozen.Code, frozen.Body.String())
	}
	for _, summary := range []monitoring.TaskOutcomeSummary{report.Summary, reportPage.Report.Summary} {
		if summary.FirstRound == nil || summary.FirstRound.Total != 1 || summary.FirstRound.Failed != 1 ||
			summary.Recovery == nil || summary.Recovery.Total != 0 || summary.Recovery.SuccessRate != nil ||
			summary.FailureCauses == nil || len(*summary.FailureCauses) != 1 ||
			(*summary.FailureCauses)[0] != (monitoring.TaskFailureCauseMetric{Phase: "production", Code: "internal_execution", Tasks: 1}) {
			t.Fatalf("report did not freeze the failure and round metrics: %+v", summary)
		}
	}
	if ended.Before(closed) {
		closed = ended
	}
	timing := reportPage.Items[0].Timing
	if timing == nil || timing.QueueMs == nil || *timing.QueueMs != claimed.Sub(ready).Milliseconds() ||
		timing.ExecutionMs == nil || *timing.ExecutionMs != closed.Sub(claimed).Milliseconds() ||
		timing.ElapsedMs == nil || *timing.ElapsedMs != ended.Sub(started).Milliseconds() {
		t.Fatalf("timing did not match the exact source boundaries: %+v", timing)
	}
	t.Run("authorized attribution is visible in new reports and preserves original facts", func(t *testing.T) {
		const tickets = "/api/v1/admin/tickets"
		writer := h.admin("outcome-ticket-operator@example.test", "ops_ticket.read", "ops_ticket.manage", "ops_ticket.attribute")
		var revision string
		if err := h.db.QueryRow(`SELECT outcome_revision::text FROM creation_video_tasks WHERE id=$1`, admitted.VideoTaskID).Scan(&revision); err != nil {
			t.Fatal(err)
		}
		createBody, err := json.Marshal(map[string]string{
			"workspaceId": w.ID, "taskId": admitted.VideoTaskID, "kind": "operations", "title": "复核合成失败", "nextStep": "核对存储证据",
			"dueAt": time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
		})
		if err != nil {
			t.Fatal(err)
		}
		created := h.call(identity.Admin, "POST", tickets, writer.token, createBody, "Idempotency-Key", "create-outcome-ticket")
		var ticket struct{ ID string }
		if created.Code != 201 || json.Unmarshal(created.Body.Bytes(), &ticket) != nil || ticket.ID == "" {
			t.Fatalf("create task ticket: %d %s", created.Code, created.Body.String())
		}
		if repeat := h.call(identity.Admin, "POST", tickets, writer.token, createBody, "Idempotency-Key", "create-outcome-ticket"); repeat.Code != 201 || repeat.Body.String() != created.Body.String() {
			t.Fatalf("replay ticket: %d %s", repeat.Code, repeat.Body.String())
		}
		attributePath := tickets + "/" + ticket.ID + "/attributions"
		if denied := h.call(identity.Admin, "POST", attributePath, reader.token, []byte(`{}`), "Idempotency-Key", "denied-attribution"); denied.Code != 403 {
			t.Fatalf("task read granted ticket attribution: %d %s", denied.Code, denied.Body.String())
		}
		attribute := func(key, rev, code string, status int) []byte {
			t.Helper()
			payload, err := json.Marshal(map[string]string{"failureRevision": rev, "cause": code, "evidenceRef": "incident:storage-check"})
			if err != nil {
				t.Fatal(err)
			}
			resp := h.call(identity.Admin, "POST", attributePath, writer.token, payload, "Idempotency-Key", key)
			if resp.Code != status {
				t.Fatalf("record attribution: %d %s", resp.Code, resp.Body.String())
			}
			return resp.Body.Bytes()
		}
		attribute("invalid-failure-revision", "999", "storage_persistence", 409)
		original := attribute("attribute-storage", revision, "storage_persistence", 200)
		replay := attribute("attribute-storage", revision, "storage_persistence", 200)
		if string(original) != string(replay) {
			t.Fatalf("attribution replay returned a different receipt: %s", replay)
		}
		attribute("attribute-storage", revision, "provider_service", 409)
		history := h.call(identity.Admin, "GET", attributePath+"?failureRevision="+revision, writer.token, nil)
		var records struct{ Items []json.RawMessage }
		if history.Code != 200 || json.Unmarshal(history.Body.Bytes(), &records) != nil || len(records.Items) != 1 ||
			string(records.Items[0]) != string(original) {
			t.Fatalf("stored attribution is unavailable in history: %d %s", history.Code, history.Body.String())
		}
		updated := h.call(identity.Admin, "POST", reports, reader.token, request, "Idempotency-Key", "after-storage-attribution")
		var snapshot monitoring.TaskReport
		if updated.Code != 201 || json.Unmarshal(updated.Body.Bytes(), &snapshot) != nil || snapshot.Summary.FailureCauses == nil ||
			len(*snapshot.Summary.FailureCauses) != 1 || (*snapshot.Summary.FailureCauses)[0].Code != "storage_persistence" {
			t.Fatalf("new report lost attributed failure: %d %s", updated.Code, updated.Body.String())
		}
		prior := h.call(identity.Admin, "GET", reports+"/"+report.ID, reader.token, nil)
		if prior.Code != 200 || prior.Body.String() != frozen.Body.String() {
			t.Fatalf("attribution changed a frozen report: %d %s", prior.Code, prior.Body.String())
		}
		list := h.call(identity.Admin, "GET", "/api/v1/admin/video-tasks?taskId="+admitted.VideoTaskID+"&failureCause=storage_persistence", reader.token, nil)
		var matched monitoring.TaskPage
		if list.Code != 200 || json.Unmarshal(list.Body.Bytes(), &matched) != nil || len(matched.Items) != 1 {
			t.Fatalf("new cause does not select the attributed task: %d %s", list.Code, list.Body.String())
		}
		cutoff := url.Values{}
		for key, value := range summaryQuery {
			cutoff[key] = value
		}
		cutoff.Set("failureCause", "internal_execution")
		cutoff.Set("asOf", report.Summary.AsOf.Format(time.RFC3339Nano))
		historical := h.call(identity.Admin, "GET", "/api/v1/admin/video-tasks/summary?"+cutoff.Encode(), reader.token, nil)
		var historicSummary monitoring.TaskOutcomeSummary
		if historical.Code != 200 || json.Unmarshal(historical.Body.Bytes(), &historicSummary) != nil || historicSummary.Total != 1 {
			t.Fatalf("prior cause does not select the task before attribution: %d %s", historical.Code, historical.Body.String())
		}
		raw := h.call(identity.Admin, "GET", detailPath, reader.token, nil)
		if raw.Code != 200 || !strings.Contains(raw.Body.String(), "EXECUTION_PREPARATION_FAILED") {
			t.Fatalf("attribution changed original timeline facts: %d %s", raw.Code, raw.Body.String())
		}
	})
	if _, e = h.db.Exec(`UPDATE admin_users SET permissions='[]' WHERE id=$1`, reader.session.UserID); e != nil {
		t.Fatal(e)
	}
	if response := h.call(identity.Admin, "GET", path, reader.token, nil); response.Code != 403 {
		t.Fatal("revocation retained current aggregate access", response.Code)
	}
	if response := h.call(identity.Admin, "GET", detailPath, reader.token, nil); response.Code != 403 {
		t.Fatal("revocation retained task timeline access", response.Code)
	}
}

func TestAdminWorkspaceTasksRequireSeparateCurrentTaskPermission(t *testing.T) {
	h := newAdminHarness(t)
	merchantToken, w := h.merchant()
	reader := h.admin("task-reader@example.test", "merchant.read", "video_task.read")
	path := "/api/v1/admin/workspaces/" + w.ID + "/video-tasks"
	out := h.call(identity.Admin, "GET", path, reader.token, nil)
	if out.Code != 200 || out.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("task metadata route unavailable: %d %s", out.Code, out.Body.String())
	}
	var page struct {
		Items    []json.RawMessage `json:"items"`
		ReadAt   string            `json:"readAt"`
		PageInfo struct {
			NextCursor *string `json:"nextCursor"`
		} `json:"pageInfo"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &page); err != nil || page.Items == nil || len(page.Items) != 0 || page.PageInfo.NextCursor != nil {
		t.Fatal("empty task page", out.Body.String(), err)
	}
	if at, err := time.Parse(time.RFC3339Nano, page.ReadAt); err != nil || at.IsZero() || !strings.HasSuffix(page.ReadAt, "Z") {
		t.Fatal("current task page has no UTC read time", page.ReadAt, err)
	}
	noTasks := h.admin("workspace-only@example.test", "merchant.read")
	paths := []string{path, "/api/v1/admin/video-tasks", "/api/v1/admin/video-tasks/" + identity.NewID()}
	for _, endpoint := range paths {
		if out := h.call(identity.Admin, "GET", endpoint, noTasks.token, nil); out.Code != 403 || strings.Contains(out.Body.String(), w.Name) {
			t.Fatal("merchant.read granted task permission", endpoint, out.Code, out.Body.String())
		}
		if out := h.call(identity.Admin, "GET", endpoint, merchantToken, nil); out.Code != 401 {
			t.Fatal("merchant token granted admin task access", endpoint, out.Code)
		}
	}
	if _, err := h.db.Exec(`UPDATE admin_users SET permissions='["merchant.read"]' WHERE id=$1`, reader.session.UserID); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range paths {
		if out := h.call(identity.Admin, "GET", endpoint, reader.token, nil); out.Code != 403 {
			t.Fatal("revoked permission kept task access", endpoint, out.Code)
		}
	}
}

type heldTaskRead struct {
	identityinfra.Transactions
	entered chan int
	release chan struct{}
}

func (h heldTaskRead) WithAdminSnapshotTx(ctx context.Context, session identity.Session, p string, fn func(*sql.Tx, string) error) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return h.Transactions.WithAdminSnapshotTx(ctx, session, p, func(tx *sql.Tx, actor string) error {
		var pid int
		if err := tx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			return err
		}
		h.entered <- pid
		select {
		case <-h.release:
		case <-ctx.Done():
			return ctx.Err()
		}
		return fn(tx, actor)
	})
}
func TestAdminWorkspaceTaskReadHoldsAuthorizationUntilPageCommit(t *testing.T) {
	h := newAdminHarness(t)
	_, w := h.merchant()
	reader := h.admin("locked-task-reader@example.test", "video_task.read")
	held := heldTaskRead{Transactions: h.transactions, entered: make(chan int, 1), release: make(chan struct{})}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(held.release) }) }
	defer release()
	h.router = assembledAdminRouter(t, BuildOptions{Transactions: held, Identity: h.svc})
	path := "/api/v1/admin/workspaces/" + w.ID + "/video-tasks"
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() { result <- h.call(identity.Admin, "GET", path, reader.token, nil) }()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var pid int
	select {
	case pid = <-held.entered:
	case <-ctx.Done():
		t.Fatal("page did not acquire authorization", ctx.Err())
	}
	var whileHeld time.Time
	if err := h.db.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&whileHeld); err != nil {
		t.Fatal(err)
	}
	revoked := make(chan error, 1)
	go func() {
		_, err := h.db.ExecContext(ctx, `UPDATE admin_users SET permissions='[]' WHERE id=$1`, reader.session.UserID)
		revoked <- err
	}()
	for {
		var blocked bool
		if err := h.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case err := <-revoked:
			t.Fatal("revocation bypassed task read authorization lock", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	release()
	response := <-result
	var page monitoring.TaskPage
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &page) != nil {
		t.Fatal("authorized in-flight page failed", response.Code)
	}
	if page.ReadAt.IsZero() || page.ReadAt.After(whileHeld) {
		t.Fatalf("list cutoff %s moved past the snapshot held at %s", page.ReadAt, whileHeld)
	}
	if err := <-revoked; err != nil {
		t.Fatal(err)
	}
	if out := h.call(identity.Admin, "GET", path, reader.token, nil); out.Code != 403 {
		t.Fatal("next page ignored committed revocation", out.Code)
	}
}

func TestAdminWorkspaceTasksPageRealAdmissionsWithoutPrivateBodies(t *testing.T) {
	h := newAdminHarness(t)
	token, w := h.merchant()
	ctx := context.Background()
	session, err := h.svc.Authenticate(ctx, identity.Merchant, token)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := catalogstore.NewService(h.transactions, catalog.Config{Now: func() time.Time { return *h.now }})
	if err != nil {
		t.Fatal(err)
	}
	actor, err := catalogtest.Admin(ctx, h.db, "task-catalog@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.PublishSkill(ctx, h.db, actor, "marketing_video", "营销视频"); err != nil {
		t.Fatal(err)
	}
	queries := creationstore.ReferenceQueries{Skill: catalogstore.DraftSkillQuery(cat)}
	creationTime := h.now.Add(time.Hour)
	create, err := creationstore.NewService(h.transactions, func() time.Time { return creationTime }).WithInputConfig([]byte(strings.Repeat("T", 32)), creationstore.InputPorts(h.transactions, queries))
	if err != nil {
		t.Fatal(err)
	}
	var project string
	if err := h.transactions.WithWorkspaceTx(ctx, session, w.ID, func(tx *sql.Tx) error {
		var err error
		project, _, err = create.CreateProject(ctx, creationstore.New(tx, creationstore.References{}), w.ID, session.UserID, "synthetic task project", "task-project")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	draft, err := create.SaveInput(ctx, session, w.ID, "task-draft", creation.InputWrite{ExpectedRevision: "0", Mode: "guided", Content: creation.InputContent{Prompt: "绝不可进入后台任务摘要的私有合成正文", Preferences: map[string]json.RawMessage{}}})
	if err != nil {
		t.Fatal(err)
	}
	app := application.New(h.transactions, nil, create, nil, nil, nil).WithAdmissionReferences(queries)
	for _, key := range []string{"first", "second", "batch"} {
		if _, err := app.SubmitInput(ctx, session, w.ID, creation.AdmissionInput{LicenseRegion: "CN", ProjectRef: project, DraftID: draft.ID, Revision: draft.Revision, Key: key, Batch: key == "batch"}); err != nil {
			t.Fatal(err)
		}
	}
	reader := h.admin("page-reader@example.test", "video_task.read")
	base := "/api/v1/admin/workspaces/" + w.ID + "/video-tasks"
	var got []monitoring.TaskSummary
	cursor := ""
	for i := 0; i < 3; i++ {
		out := h.call(identity.Admin, "GET", base+"?limit=1&cursor="+cursor, reader.token, nil)
		if out.Code != 200 {
			t.Fatal(out.Code, out.Body.String())
		}
		var p monitoring.TaskPage
		if err := json.Unmarshal(out.Body.Bytes(), &p); err != nil || len(p.Items) != 1 {
			t.Fatal("task page", err, out.Body.String())
		}
		for _, private := range []string{"私有合成正文", "owner@example.test", "ciphertext", "password", "prompt", "cost", "draftId"} {
			if strings.Contains(out.Body.String(), private) {
				t.Fatal("private metadata leaked", private)
			}
		}
		item := p.Items[0]
		if !item.CreatedAt.Equal(creationTime) || !item.CreatedAt.After(p.ReadAt) {
			t.Fatal("committed task was not returned with its original application timestamp", item.CreatedAt, p.ReadAt)
		}
		if item.WorkspaceID != w.ID || item.ProjectID != project || item.RequestID == "" || item.SkillVersionID == "" || item.WorkflowType != "marketing_video" || item.Status != "awaiting_confirmation" || item.CountsAsVideo != (item.Kind != "batch_parent") {
			t.Fatal("wrong association", item)
		}
		got = append(got, item)
		if i < 2 {
			if p.PageInfo.NextCursor == nil {
				t.Fatal("missing next page")
			}
			cursor = *p.PageInfo.NextCursor
		} else if p.PageInfo.NextCursor != nil {
			t.Fatal("extra page")
		}
	}
	if got[0].ID <= got[1].ID || got[1].ID <= got[2].ID {
		t.Fatal("equal timestamps not ordered by stable UUID")
	}

	const reportsPath = "/api/v1/admin/video-task-reports"
	historicalCutoff := creationTime.Add(-2 * time.Hour)
	for _, scenario := range []struct {
		key  string
		asOf *time.Time
		want int64
	}{
		{"current-with-clock-skew", nil, 2},
		{"historical-before-admission", &historicalCutoff, 0},
	} {
		payload, err := json.Marshal(monitoring.TaskReportRequest{
			WorkspaceID: &w.ID, FromDate: creationTime.UTC().Format(time.DateOnly),
			BeforeDate: creationTime.UTC().AddDate(0, 0, 1).Format(time.DateOnly),
			TimeZone:   "UTC", AsOf: scenario.asOf,
		})
		if err != nil {
			t.Fatal(err)
		}
		resp := h.call(identity.Admin, "POST", reportsPath, reader.token, payload, "Idempotency-Key", scenario.key)
		var report monitoring.TaskReport
		if resp.Code != 201 || json.Unmarshal(resp.Body.Bytes(), &report) != nil ||
			report.Summary.Total != scenario.want || report.Summary.Unfinished != scenario.want {
			t.Fatalf("report %s: expected %d unfinished videos, got %d %s", scenario.key, scenario.want, resp.Code, resp.Body.String())
		}
	}
	if out := h.call(identity.Admin, "GET", base+"?limit=101", reader.token, nil); out.Code != 400 {
		t.Fatal("unbounded page", out.Code)
	}
	if out := h.call(identity.Admin, "GET", base+"?cursor=malformed", reader.token, nil); out.Code != 400 {
		t.Fatal("bad cursor", out.Code)
	}
	other, err := h.svc.WorkspaceService(session).CreateWorkspace(ctx, kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID}, "other scope", "task-other-space")
	if err != nil {
		t.Fatal(err)
	}
	otherPath := "/api/v1/admin/workspaces/" + other.WorkspaceID + "/video-tasks"
	if out := h.call(identity.Admin, "GET", otherPath+"?cursor="+cursor, reader.token, nil); out.Code != 400 {
		t.Fatal("cross-workspace cursor", out.Code)
	}
	if out := h.call(identity.Admin, "GET", otherPath, reader.token, nil); out.Code != 200 || !strings.Contains(out.Body.String(), `"items":[]`) {
		t.Fatal("foreign task leaked", out.Code, out.Body.String())
	}
	otherReader := h.admin("other-task-reader@example.test", "video_task.read")
	if out := h.call(identity.Admin, "GET", base+"?cursor="+cursor, otherReader.token, nil); out.Code != 400 {
		t.Fatal("cross-account cursor", out.Code)
	}
	if out := h.call(identity.Admin, "GET", "/api/v1/admin/workspaces/"+identity.NewID()+"/video-tasks", reader.token, nil); out.Code != 404 {
		t.Fatal("unknown workspace", out.Code)
	}
}
