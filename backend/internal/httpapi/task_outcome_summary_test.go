package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/catalog/catalogtest"
	catalogstore "dianying.local/backend/internal/catalog/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/monitoring"
)

type taskSummaryClock struct {
	*creationstore.Store
	at time.Time
}

func (s taskSummaryClock) DBNow(context.Context) (time.Time, error) { return s.at, nil }

func TestReportCreationObservesAdminLogoutWhileWaitingForAccountLock(t *testing.T) {
	h := newAdminHarness(t)
	admin := h.admin("report-lock@example.test", "video_task.read")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ownerLock, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ownerLock.Rollback()
	var pid int
	if err = ownerLock.QueryRowContext(ctx, `SELECT pg_backend_pid() FROM admin_users WHERE id=$1 FOR UPDATE`, admin.session.UserID).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	outcome := make(chan int, 1)
	go func() {
		outcome <- h.call(identity.Admin, "POST", "/api/v1/admin/video-task-reports", admin.token,
			[]byte(`{"fromDate":"2026-11-01","beforeDate":"2026-11-02","timeZone":"UTC"}`),
			"Idempotency-Key", "account-lock-report").Code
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
		case status := <-outcome:
			t.Fatalf("report bypassed the held account lock: %d", status)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	if err := h.svc.Logout(ctx, identity.Admin, admin.token); err != nil {
		t.Fatal(err)
	}
	if err := ownerLock.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case status := <-outcome:
		if status != 401 {
			t.Fatalf("report used a stale admin session after logout: %d", status)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	var count int
	if err := h.db.QueryRowContext(ctx, `SELECT count(*) FROM monitoring_task_reports`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("revoked session wrote a report: count=%d err=%v", count, err)
	}
}

func TestReportReadTimePrecedesAuthorizationLockRelease(t *testing.T) {
	h := newAdminHarness(t)
	admin := h.admin("report-cutoff-clock@example.test", "video_task.read")
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	lock, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	var pid int
	if err := lock.QueryRowContext(ctx, `SELECT pg_backend_pid() FROM admin_users WHERE id=$1 FOR UPDATE`, admin.session.UserID).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	response := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		response <- h.call(identity.Admin, "POST", "/api/v1/admin/video-task-reports", admin.token,
			[]byte(`{"fromDate":"2026-11-01","beforeDate":"2026-11-02","timeZone":"UTC"}`),
			"Idempotency-Key", "snapshot-before-lock-release")
	}()
	var blockedAt time.Time
	for blockedAt.IsZero() {
		if err := h.db.QueryRowContext(ctx, `SELECT clock_timestamp() WHERE EXISTS(
 SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&blockedAt); err != nil && err != sql.ErrNoRows {
			t.Fatal(err)
		}
		if blockedAt.IsZero() {
			select {
			case res := <-response:
				t.Fatalf("report bypassed held account lock: %d", res.Code)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	if err := lock.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case res := <-response:
		var report monitoring.TaskReport
		if res.Code != 201 || json.Unmarshal(res.Body.Bytes(), &report) != nil || report.Summary.ReadAt.IsZero() ||
			!report.Summary.AsOf.Equal(report.Summary.ReadAt) || report.Summary.ReadAt.After(blockedAt) {
			t.Fatalf("report cutoff moved past its fixed snapshot: %d %s", res.Code, res.Body.String())
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func TestConcurrentReportCreationSharesTheCommittedAction(t *testing.T) {
	h := newAdminHarness(t)
	admin := h.admin("concurrent-report@example.test", "video_task.read", "cost.read")
	const reportsPath = "/api/v1/admin/video-task-reports"
	payload := []byte(`{"fromDate":"2026-11-01","beforeDate":"2026-11-02","timeZone":"UTC","costPurpose":"operations_review"}`)
	reader := h.admin("concurrent-report-task-only@example.test", "video_task.read")
	if denied := h.call(identity.Admin, "POST", reportsPath, reader.token, payload, "Idempotency-Key", "concurrent-report"); denied.Code != 403 {
		t.Fatalf("task permission granted cost report access: %d %s", denied.Code, denied.Body.String())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	locker, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer locker.Rollback()
	var pid int
	if err := locker.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := locker.ExecContext(ctx, `LOCK TABLE monitoring_task_reports IN SHARE MODE`); err != nil {
		t.Fatal(err)
	}
	type response struct {
		status int
		body   string
	}
	results := make(chan response, 2)
	for range 2 {
		go func() {
			out := h.call(identity.Admin, "POST", reportsPath, admin.token, payload, "Idempotency-Key", "concurrent-report")
			results <- response{out.Code, out.Body.String()}
		}()
	}
	for {
		var blocked int
		if err := h.db.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid))`, pid).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked == 2 {
			break
		}
		select {
		case early := <-results:
			t.Fatalf("request ended before both snapshot writes contended: %d %s", early.status, early.body)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	if err := locker.Commit(); err != nil {
		t.Fatal(err)
	}
	replies := make([]response, 0, 2)
	for range 2 {
		select {
		case result := <-results:
			replies = append(replies, result)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if replies[0].status != 201 || replies[0] != replies[1] {
		t.Fatalf("concurrent callers did not receive the same committed report: %+v", replies)
	}
	var count int
	if err := h.db.QueryRowContext(ctx, `SELECT count(*) FROM monitoring_task_reports WHERE owner_id=$1`, admin.session.UserID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("concurrent action wrote %d snapshots, err=%v", count, err)
	}
	var receipt struct {
		ID    string
		Costs json.RawMessage
	}
	if err := json.Unmarshal([]byte(replies[0].body), &receipt); err != nil || receipt.ID == "" || len(receipt.Costs) == 0 {
		t.Fatal("missing cost receipt", receipt, err)
	}
	var creates, replays int
	if err := h.db.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE details->>'operation'='create'),count(*) FILTER (WHERE details->>'operation'='replay')
		FROM identity_audit WHERE action='task_report.cost_read' AND target_id=$1`, receipt.ID).Scan(&creates, &replays); err != nil || creates != 1 || replays != 1 {
		t.Fatal("concurrent disclosures did not each commit one audit", creates, replays, err)
	}
	if _, err := h.db.ExecContext(ctx, `UPDATE admin_users SET permissions='["video_task.read"]' WHERE id=$1`, admin.session.UserID); err != nil {
		t.Fatal(err)
	}
	page := h.call(identity.Admin, "GET", reportsPath+"/"+receipt.ID, admin.token, nil)
	if page.Code != 200 || page.Header().Get("Cache-Control") != "no-store" || strings.Contains(page.Body.String(), `"costs"`) ||
		!strings.Contains(page.Body.String(), `"costVisibility":"forbidden"`) {
		t.Fatalf("revoked cost permission leaked through the HTTP response: %d %s", page.Code, page.Body.String())
	}
}

func TestAdminTaskOutcomeSummaryKeepsAnExpiredTaskAtItsHistoricalCutoff(t *testing.T) {
	h := newAdminHarness(t)
	ctx := context.Background()
	token, space := h.merchant()
	merchant, err := h.svc.Authenticate(ctx, identity.Merchant, token)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := catalogstore.NewService(h.transactions, catalog.Config{Now: func() time.Time { return *h.now }})
	if err != nil {
		t.Fatal(err)
	}
	actor, err := catalogtest.Admin(ctx, h.db, "summary-catalog@example.test")
	if err != nil {
		t.Fatal(err)
	}
	skill, err := catalogtest.PublishSkill(ctx, h.db, actor, "marketing_video", "营销视频")
	if err != nil {
		t.Fatal(err)
	}
	opened := h.now.Add(-5 * 24 * time.Hour)
	refs := creationstore.ReferenceQueries{Skill: catalogstore.DraftSkillQuery(cat)}
	create, err := creationstore.NewService(h.transactions, func() time.Time { return opened }).WithInputConfig([]byte(strings.Repeat("T", 32)), creationstore.InputPorts(h.transactions, refs))
	if err != nil {
		t.Fatal(err)
	}
	var project string
	if err := h.transactions.WithWorkspaceTx(ctx, merchant, space.ID, func(tx *sql.Tx) error {
		var err error
		project, _, err = create.CreateProject(ctx, creationstore.New(tx, creationstore.References{}), space.ID, merchant.UserID, "合成汇总项目", "summary-project")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	draft, err := create.SaveInput(ctx, merchant, space.ID, "summary-input", creation.InputWrite{
		ExpectedRevision: "0", Mode: "guided", Content: creation.InputContent{Prompt: "合成汇总资料", Preferences: map[string]json.RawMessage{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	app := application.New(h.transactions, nil, create, nil, nil, nil).WithAdmissionReferences(refs)
	admit := func(key string, batch bool) creation.Admission {
		t.Helper()
		out, err := app.SubmitInput(ctx, merchant, space.ID, creation.AdmissionInput{
			ProjectRef: project, DraftID: draft.ID, Revision: draft.Revision, Key: key, LicenseRegion: "CN", Batch: batch,
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	target := admit("expires-then-returns", false)
	parent := admit("batch-parent", true)
	var intent creation.StageIntent
	if err := h.transactions.WithWorkspaceTx(ctx, merchant, space.ID, func(tx *sql.Tx) error {
		var err error
		intent, err = create.PrepareConfirmationTx(ctx, creationstore.New(tx, creationstore.References{}), merchant, space.ID,
			creation.IntentInput{ProjectRef: project, VideoTaskID: parent.VideoTaskID, Stage: "variants"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	variants, err := app.ConfirmVariantTasks(ctx, merchant, space.ID, creation.VariantTaskInput{
		ProjectRef: project, ConfirmationID: intent.ConfirmationID, Key: "summary-variant-list", VariantKeys: []string{"still-open"},
	})
	if err != nil || len(variants.Tasks) != 1 {
		t.Fatalf("could not admit the original batch child: %+v %v", variants, err)
	}
	policy := creation.TaskWaitPolicy{TimeoutVersion: 1, ReminderVersion: 1, TimeoutHours: 72, ReminderHours: 24}
	if err := h.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		return creation.RecordTaskWaitTx(ctx, taskSummaryClock{creationstore.New(tx, creationstore.References{}), opened},
			space.ID, target.VideoTaskID, creation.WaitForQuote, policy)
	}); err != nil {
		t.Fatal(err)
	}
	var waitID string
	var cutoff time.Time
	if err := h.db.QueryRow(`SELECT id::text,expires_at FROM creation_task_waits WHERE video_task_id=$1`, target.VideoTaskID).Scan(&waitID, &cutoff); err != nil {
		t.Fatal(err)
	}
	if err := h.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		return creation.ExpireTaskWaitTx(ctx, taskSummaryClock{creationstore.New(tx, creationstore.References{}), cutoff}, space.ID, waitID)
	}); err != nil {
		t.Fatal(err)
	}
	reader := h.admin("summary-reader@example.test", "video_task.read")
	type result struct {
		Total, Succeeded, Failed, Canceled, UserNotContinued, Unfinished int
		TechnicalSuccessRate, TerminalCoverage                           *float64
		VersionMetrics                                                   *monitoring.TaskVersionMetrics
		ProviderAttempts                                                 *monitoring.TaskProviderAttemptMetrics
		UserNotContinuedByStage                                          []struct {
			Stage string
			Tasks int
		}
	}
	params := url.Values{"workspaceId": {space.ID}, "createdFrom": {opened.Format(time.RFC3339)}, "createdBefore": {opened.Add(time.Hour).Format(time.RFC3339)}}
	summaryPath := func() string { return "/api/v1/admin/video-tasks/summary?" + params.Encode() }
	fetch := func() result {
		t.Helper()
		res := h.call(identity.Admin, "GET", summaryPath(), reader.token, nil)
		var got result
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &got) != nil || res.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("task summary: %d %s", res.Code, res.Body.String())
		}
		return got
	}
	read := func(asOf *time.Time, pending, expired int, coverage float64) {
		t.Helper()
		if asOf == nil {
			params.Del("asOf")
		} else {
			params.Set("asOf", asOf.UTC().Format(time.RFC3339Nano))
		}
		got := fetch()
		if got.Total != 2 || got.Unfinished != pending || got.UserNotContinued != expired || got.Succeeded != 0 || got.Failed != 0 ||
			got.Canceled != 0 || got.TechnicalSuccessRate != nil || got.TerminalCoverage == nil || *got.TerminalCoverage != coverage {
			t.Fatalf("incorrect outcome summary: %+v", got)
		}
		stages := got.UserNotContinuedByStage
		if expired > 0 && (len(stages) != 1 || stages[0].Stage != "quote" || stages[0].Tasks != expired) || expired == 0 && len(stages) != 0 {
			t.Fatalf("incorrect user-not-continued stages: %+v", stages)
		}
	}
	read(nil, 1, 1, 0.5)
	read(&cutoff, 1, 1, 0.5)
	calendar := url.Values{"workspaceId": {space.ID}, "fromDate": {opened.Format(time.DateOnly)}, "beforeDate": {opened.AddDate(0, 0, 1).Format(time.DateOnly)}, "timeZone": {"UTC"}}
	previous := params
	params = calendar
	read(nil, 1, 1, 0.5)
	calendar.Set("createdFrom", opened.Format(time.RFC3339))
	if mixed := h.call(identity.Admin, "GET", summaryPath(), reader.token, nil); mixed.Code != 400 {
		t.Fatal("mixed calendar and instant range", mixed.Code, mixed.Body.String())
	}
	params = previous
	type report struct {
		ID, TimeZone, CriteriaVersion, TimingCriteriaVersion string
		Summary                                              result
	}
	type reportItem struct {
		ID, Outcome     string
		OutcomeRevision int64
		Timing          *struct{ QueueMs, ExecutionMs, ElapsedMs *int64 }
	}
	type reportPage struct {
		Report     report
		Items      []reportItem
		NextOffset *int
	}
	const reportsPath = "/api/v1/admin/video-task-reports"
	reportCutoff := cutoff.Add(500 * time.Millisecond)
	payload, err := json.Marshal(map[string]any{
		"workspaceId": space.ID,
		"fromDate":    opened.Format(time.DateOnly), "beforeDate": opened.AddDate(0, 0, 1).Format(time.DateOnly),
		"timeZone": "UTC", "asOf": reportCutoff,
	})
	if err != nil {
		t.Fatal(err)
	}
	created := h.call(identity.Admin, "POST", reportsPath, reader.token, payload, "Idempotency-Key", "first-report")
	var frozen report
	if created.Code != 201 || json.Unmarshal(created.Body.Bytes(), &frozen) != nil ||
		frozen.ID == "" || frozen.TimeZone != "UTC" || frozen.CriteriaVersion != "task-outcomes-v4" || frozen.TimingCriteriaVersion != "job-provider-intervals-v2" ||
		frozen.Summary.Total != 2 || frozen.Summary.UserNotContinued != 1 ||
		frozen.Summary.TerminalCoverage == nil || *frozen.Summary.TerminalCoverage != 0.5 ||
		frozen.Summary.VersionMetrics == nil || frozen.Summary.VersionMetrics.Total != 0 ||
		frozen.Summary.VersionMetrics.MachineReview.PassRate != nil || frozen.Summary.VersionMetrics.ManualReview.PassRate != nil ||
		frozen.Summary.VersionMetrics.Acceptance.AcceptanceRate != nil || frozen.Summary.ProviderAttempts == nil ||
		frozen.Summary.ProviderAttempts.Total != 0 || frozen.Summary.ProviderAttempts.FailureRate != nil {
		t.Fatalf("report creation: %d %s", created.Code, created.Body.String())
	}
	firstPagePath := reportsPath + "/" + frozen.ID + "?limit=1"
	pageAt := func(path string) reportPage {
		t.Helper()
		res := h.call(identity.Admin, "GET", path, reader.token, nil)
		var page reportPage
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &page) != nil ||
			page.Report.ID != frozen.ID || page.Report.Summary.Total != 2 || page.Report.Summary.UserNotContinued != 1 ||
			page.Report.Summary.TerminalCoverage == nil || *page.Report.Summary.TerminalCoverage != 0.5 ||
			page.Report.Summary.VersionMetrics == nil || *page.Report.Summary.VersionMetrics != *frozen.Summary.VersionMetrics ||
			page.Report.Summary.ProviderAttempts == nil || *page.Report.Summary.ProviderAttempts != *frozen.Summary.ProviderAttempts ||
			len(page.Items) != 1 || res.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("report page: %d %s", res.Code, res.Body.String())
		}
		return page
	}
	firstPage := pageAt(firstPagePath)
	if firstPage.NextOffset == nil || *firstPage.NextOffset != 1 {
		t.Fatalf("report did not provide the second page: %+v", firstPage)
	}
	otherReader := h.admin("other-report-reader@example.test", "video_task.read")
	if res := h.call(identity.Admin, "GET", firstPagePath, otherReader.token, nil); res.Code != 404 {
		t.Fatalf("another operator could read this report: %d", res.Code)
	}
	if _, err := h.db.Exec(`UPDATE monitoring_task_reports SET document=document WHERE id=$1`, frozen.ID); err == nil {
		t.Fatal("database permitted rewriting a frozen report")
	}
	var expiryID string
	if err := h.db.QueryRow(`SELECT id::text FROM creation_task_outcome_events WHERE wait_id=$1`, waitID).Scan(&expiryID); err != nil {
		t.Fatal(err)
	}
	if err := h.transactions.WithinTx(ctx, func(tx *sql.Tx) error {
		store := taskSummaryClock{creationstore.New(tx, creationstore.References{}), cutoff.Add(time.Second)}
		if _, err := store.LockProject(ctx, space.ID, project); err != nil {
			return err
		}
		if err := creation.ReturnToFirstQuoteWaitTx(ctx, store, space.ID, target.VideoTaskID, expiryID, 1); err != nil {
			return err
		}
		return creation.RecordTaskWaitTx(ctx, store, space.ID, target.VideoTaskID, creation.WaitForQuote, policy)
	}); err != nil {
		t.Fatal(err)
	}
	read(nil, 2, 0, 0)
	read(&cutoff, 1, 1, 0.5)
	params.Del("asOf")
	params.Set("createdFrom", opened.Add(time.Nanosecond).Format(time.RFC3339Nano))
	if got := fetch(); got.Total != 0 || got.TechnicalSuccessRate != nil || got.TerminalCoverage != nil {
		t.Fatalf("creation start admitted a task outside the requested interval: %+v", got)
	}
	params.Set("createdFrom", opened.Format(time.RFC3339))
	params.Set("createdBefore", opened.Add(time.Nanosecond).Format(time.RFC3339Nano))
	if got := fetch(); got.Total != 2 {
		t.Fatalf("creation end excluded a task before the requested boundary: %+v", got)
	}
	params.Set("asOf", time.Now().UTC().Add(time.Hour).Format(time.RFC3339))
	if res := h.call(identity.Admin, "GET", summaryPath(), reader.token, nil); res.Code != 400 {
		t.Fatalf("future cutoff was accepted: %d", res.Code)
	}
	params.Del("asOf")
	params.Del("workspaceId")
	if got := fetch(); got.Total != 2 {
		t.Fatalf("global summary omitted the workspace: %+v", got)
	}
	badQuery := func(path string) {
		t.Helper()
		if res := h.call(identity.Admin, "GET", path, reader.token, nil); res.Code != 400 {
			t.Fatalf("invalid or ambiguous filter returned %d", res.Code)
		}
	}
	badQuery(summaryPath() + "&workspaceId=")
	badQuery(summaryPath() + "&workspaceId=%zz")
	badQuery(summaryPath() + "&asOf=")
	params["workspaceId"] = []string{space.ID, space.ID}
	badQuery(summaryPath())
	params.Del("workspaceId")
	// This task belongs to the original creation window, but was committed
	// after the report. It must be visible only in a newly generated snapshot.
	late := admit("late-commit", false)
	secondPage := pageAt(firstPagePath + "&offset=1")
	if !reflect.DeepEqual(pageAt(firstPagePath).Items[0], firstPage.Items[0]) || secondPage.NextOffset != nil ||
		firstPage.Items[0].ID == secondPage.Items[0].ID {
		t.Fatal("report pagination changed after recovery")
	}
	foundExpired := false
	foundVariant := false
	for _, row := range []reportItem{firstPage.Items[0], secondPage.Items[0]} {
		if row.ID == late.VideoTaskID {
			t.Fatal("late admission was included in the frozen report")
		}
		if row.ID == target.VideoTaskID && row.Outcome == "user_not_continued" && row.OutcomeRevision == 1 {
			if row.Timing == nil || row.Timing.ElapsedMs == nil || *row.Timing.ElapsedMs != cutoff.Sub(opened).Milliseconds() ||
				row.Timing.QueueMs == nil || *row.Timing.QueueMs != 0 || row.Timing.ExecutionMs == nil || *row.Timing.ExecutionMs != 0 {
				t.Fatal("expired task timing did not stop at the original event", row.Timing)
			}
			foundExpired = true
		}
		if row.ID == variants.Tasks[0].ID && row.Outcome == "unfinished" {
			if row.Timing == nil || row.Timing.ElapsedMs == nil || *row.Timing.ElapsedMs != reportCutoff.Sub(opened).Milliseconds() {
				t.Fatal("open task timing did not stop at the report cutoff", row.Timing)
			}
			foundVariant = true
		}
	}
	if !foundExpired || !foundVariant {
		t.Fatal("frozen report lost the original task expiry or the batch child")
	}
	replayed := h.call(identity.Admin, "POST", reportsPath, reader.token, payload, "Idempotency-Key", "first-report")
	if replayed.Code != 201 || replayed.Body.String() != created.Body.String() {
		t.Fatalf("same action failed to restore the frozen report: %d %s", replayed.Code, replayed.Body.String())
	}
	created = h.call(identity.Admin, "POST", reportsPath, reader.token, payload, "Idempotency-Key", "second-report")
	var newer report
	if created.Code != 201 || json.Unmarshal(created.Body.Bytes(), &newer) != nil ||
		newer.ID == frozen.ID || newer.Summary.Total != 3 || newer.Summary.UserNotContinued != 1 {
		t.Fatalf("new report did not include the late admission: %d %s", created.Code, created.Body.String())
	}
	var currentRequest map[string]any
	if err := json.Unmarshal(payload, &currentRequest); err != nil {
		t.Fatal(err)
	}
	delete(currentRequest, "asOf")
	currentPayload, err := json.Marshal(currentRequest)
	if err != nil {
		t.Fatal(err)
	}
	if res := h.call(identity.Admin, "POST", reportsPath, reader.token, currentPayload, "Idempotency-Key", "first-report"); res.Code != 409 {
		t.Fatalf("same key accepted changed report selection: %d", res.Code)
	}
	created = h.call(identity.Admin, "POST", reportsPath, reader.token, currentPayload, "Idempotency-Key", "current-report")
	var currentReport report
	if created.Code != 201 || json.Unmarshal(created.Body.Bytes(), &currentReport) != nil ||
		currentReport.Summary.Total != 3 || currentReport.Summary.Unfinished != 3 || currentReport.Summary.UserNotContinued != 0 {
		t.Fatalf("current report still used the expired state: %d %s", created.Code, created.Body.String())
	}
	t.Run("same filter uses current and historical status", func(t *testing.T) {
		var filteredRequest map[string]any
		if err := json.Unmarshal(payload, &filteredRequest); err != nil {
			t.Fatal(err)
		}
		filters := map[string]string{
			"actorId": merchant.UserID, "projectId": project, "skillId": skill.SkillID, "status": "user_not_continued",
		}
		filteredRequest["filters"] = filters
		filteredPayload, err := json.Marshal(filteredRequest)
		if err != nil {
			t.Fatal(err)
		}
		res := h.call(identity.Admin, "POST", reportsPath, reader.token, filteredPayload, "Idempotency-Key", "filtered-report")
		var filtered struct {
			report
			Filters map[string]string
		}
		if res.Code != 201 || json.Unmarshal(res.Body.Bytes(), &filtered) != nil ||
			filtered.Summary.Total != 1 || filtered.Summary.UserNotContinued != 1 || !reflect.DeepEqual(filtered.Filters, filters) {
			t.Fatalf("filtered historical report: %d %s", res.Code, res.Body.String())
		}
		res = h.call(identity.Admin, "GET", reportsPath+"/"+filtered.ID, reader.token, nil)
		var page reportPage
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &page) != nil || len(page.Items) != 1 ||
			page.Items[0].ID != target.VideoTaskID || page.Items[0].Outcome != "user_not_continued" || page.NextOffset != nil {
			t.Fatalf("filtered frozen page: %d %s", res.Code, res.Body.String())
		}
		q := url.Values{
			"workspaceId": {space.ID}, "fromDate": {filteredRequest["fromDate"].(string)},
			"beforeDate": {filteredRequest["beforeDate"].(string)}, "timeZone": {"UTC"},
		}
		for name, value := range filters {
			q.Set(name, value)
		}
		var reportsBeforeBrowse int
		if err := h.db.QueryRow(`SELECT count(*) FROM monitoring_task_reports`).Scan(&reportsBeforeBrowse); err != nil {
			t.Fatal(err)
		}
		const listPath = "/api/v1/admin/video-tasks?"
		type livePage struct {
			Items    []reportItem
			ReadAt   time.Time
			PageInfo struct{ NextCursor *string }
		}
		fetchLive := func(t *testing.T) livePage {
			t.Helper()
			res := h.call(identity.Admin, "GET", listPath+q.Encode(), reader.token, nil)
			var live livePage
			if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &live) != nil || live.Items == nil ||
				live.ReadAt.IsZero() || res.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("filtered current list: %d %s", res.Code, res.Body.String())
			}
			return live
		}
		if live := fetchLive(t); len(live.Items) != 0 {
			t.Fatalf("current list returned a task after recovery: %+v", live)
		}
		q.Set("status", "unfinished")
		q.Set("limit", "2")
		first := fetchLive(t)
		if len(first.Items) != 2 || first.PageInfo.NextCursor == nil {
			t.Fatalf("expected a second page of actual video tasks: %+v", first)
		}
		q.Set("cursor", *first.PageInfo.NextCursor)
		last := fetchLive(t)
		if len(last.Items) != 1 || last.PageInfo.NextCursor != nil || last.ReadAt.Before(first.ReadAt) {
			t.Fatalf("expected a live keyset page: %+v", last)
		}
		q.Set("skillId", identity.NewID())
		if res := h.call(identity.Admin, "GET", listPath+q.Encode(), reader.token, nil); res.Code != 400 {
			t.Fatalf("cursor accepted changed filters: %d %s", res.Code, res.Body.String())
		}
		q.Del("cursor")
		if live := fetchLive(t); len(live.Items) != 0 {
			t.Fatalf("different skill matched existing tasks: %+v", live)
		}
		historical := url.Values{
			"workspaceId": {space.ID}, "createdFrom": {opened.UTC().Format(time.RFC3339Nano)},
			"createdBefore": {opened.Add(time.Hour).UTC().Format(time.RFC3339Nano)}, "asOf": {reportCutoff.UTC().Format(time.RFC3339Nano)},
		}
		for name, value := range filters {
			historical.Set(name, value)
		}
		res = h.call(identity.Admin, "GET", "/api/v1/admin/video-tasks/summary?"+historical.Encode(), reader.token, nil)
		var sameSummary result
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &sameSummary) != nil || !reflect.DeepEqual(sameSummary, filtered.Summary) {
			t.Fatalf("outcome summary disagreed with the report: %d %s", res.Code, res.Body.String())
		}
		var reportsAfterBrowse int
		if err := h.db.QueryRow(`SELECT count(*) FROM monitoring_task_reports`).Scan(&reportsAfterBrowse); err != nil {
			t.Fatal(err)
		}
		if reportsAfterBrowse != reportsBeforeBrowse {
			t.Fatal("browsing the list or live summary created a report")
		}
		filters["status"] = "awaiting_confirmation"
		filters["taskId"] = variants.Tasks[0].ID
		waitingPayload, err := json.Marshal(filteredRequest)
		if err != nil {
			t.Fatal(err)
		}
		if res := h.call(identity.Admin, "POST", reportsPath, reader.token, waitingPayload, "Idempotency-Key", "filtered-report"); res.Code != 409 {
			t.Fatalf("the original action key accepted a different filter: %d %s", res.Code, res.Body.String())
		}
		res = h.call(identity.Admin, "POST", reportsPath, reader.token, waitingPayload, "Idempotency-Key", "filtered-unconfirmed")
		var waiting report
		if res.Code != 201 || json.Unmarshal(res.Body.Bytes(), &waiting) != nil ||
			waiting.Summary.Total != 1 || waiting.Summary.Unfinished != 1 {
			t.Fatalf("historical filter lost the admitted variant that still awaited confirmation: %d %s", res.Code, res.Body.String())
		}
	})
	opened = time.Date(2009, 11, 1, 3, 0, 0, 0, time.UTC)
	admit("before-midnight-rollback", false)
	opened = opened.Add(30 * time.Minute)
	admit("in-previous-local-date", false)
	opened = opened.Add(30 * time.Minute)
	admit("after-midnight-rollback", false)
	past := h.call(identity.Admin, "POST", reportsPath, reader.token,
		[]byte(`{"fromDate":"2009-11-01","beforeDate":"2009-11-02","timeZone":"America/Goose_Bay"}`),
		"Idempotency-Key", "midnight-rollback-report")
	if past.Code != 201 || json.Unmarshal(past.Body.Bytes(), &currentReport) != nil || currentReport.Summary.Total != 2 {
		t.Fatalf("midnight rollback included a task from the previous local date: %d %s", past.Code, past.Body.String())
	}
	day := url.Values{"fromDate": {"2009-11-01"}, "beforeDate": {"2009-11-02"}, "timeZone": {"America/Goose_Bay"}}
	live := h.call(identity.Admin, "GET", "/api/v1/admin/video-tasks?"+day.Encode(), reader.token, nil)
	var liveDay struct{ Items []reportItem }
	if live.Code != 200 || json.Unmarshal(live.Body.Bytes(), &liveDay) != nil || len(liveDay.Items) != 2 {
		t.Fatalf("current list considered the wrong local date: %d %s", live.Code, live.Body.String())
	}
	t.Run("current report and list include an admission with an ahead application clock", func(t *testing.T) {
		var databaseNow time.Time
		if err := h.db.QueryRow("SELECT clock_timestamp()").Scan(&databaseNow); err != nil {
			t.Fatal(err)
		}
		opened = databaseNow.UTC().Add(10 * time.Minute)
		ahead := admit("ahead-of-database-clock", false)
		filters := map[string]string{"taskId": ahead.VideoTaskID, "status": "awaiting_confirmation"}
		request := map[string]any{
			"fromDate": opened.Format(time.DateOnly), "beforeDate": opened.AddDate(0, 0, 1).Format(time.DateOnly),
			"timeZone": "UTC", "filters": filters,
		}
		query := url.Values{
			"fromDate": {request["fromDate"].(string)}, "beforeDate": {request["beforeDate"].(string)}, "timeZone": {"UTC"},
			"taskId": {ahead.VideoTaskID}, "status": {"awaiting_confirmation"},
		}
		res := h.call(identity.Admin, "GET", "/api/v1/admin/video-tasks?"+query.Encode(), reader.token, nil)
		var listed struct{ Items []reportItem }
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &listed) != nil || len(listed.Items) != 1 || listed.Items[0].ID != ahead.VideoTaskID {
			t.Fatalf("ordinary list lost a committed admission: %d %s", res.Code, res.Body.String())
		}
		createReport := func(key string, want int) {
			t.Helper()
			body, err := json.Marshal(request)
			if err != nil {
				t.Fatal(err)
			}
			res := h.call(identity.Admin, "POST", reportsPath, reader.token, body, "Idempotency-Key", key)
			var snapshot report
			if res.Code != 201 || json.Unmarshal(res.Body.Bytes(), &snapshot) != nil || snapshot.Summary.Total != want ||
				snapshot.Summary.Unfinished != want {
				t.Fatalf("report should include %d committed admissions: %d %s", want, res.Code, res.Body.String())
			}
		}
		createReport("ahead-clock-current", 1)
		request["asOf"] = databaseNow.UTC()
		createReport("ahead-clock-historical", 0)
	})
	if _, err := h.db.Exec(`UPDATE admin_users SET permissions='[]' WHERE id=$1`, reader.session.UserID); err != nil {
		t.Fatal(err)
	}
	if res := h.call(identity.Admin, "GET", summaryPath(), reader.token, nil); res.Code != 403 {
		t.Fatalf("revoked admin can access task aggregates: %d", res.Code)
	}
	if res := h.call(identity.Admin, "GET", firstPagePath, reader.token, nil); res.Code != 403 {
		t.Fatalf("revoked admin can access its frozen report: %d", res.Code)
	}
}
