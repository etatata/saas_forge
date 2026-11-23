package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/assets"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
)

func (f marketingConfirmationHTTPFixture) quote(t *testing.T, path, token, key string) application.MarketingTotalQuote {
	t.Helper()
	response := f.h.call(identity.Merchant, "GET", path+"/quote-summary", token, nil)
	if response.Code != 200 {
		t.Fatal("summary", response.Code, response.Body.String())
	}
	var summary application.MarketingQuoteSummary
	if err := json.Unmarshal(response.Body.Bytes(), &summary); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]string{"summaryDigest": summary.Digest})
	response = f.h.call(identity.Merchant, "POST", path+"/total-quotes", token, body, "Idempotency-Key", key)
	if response.Code != 200 {
		t.Fatal("quote", response.Code, response.Body.String())
	}
	var quote application.MarketingTotalQuote
	if err := json.Unmarshal(response.Body.Bytes(), &quote); err != nil {
		t.Fatal(err)
	}
	if quote.MaxCredits != "110" {
		t.Fatal("unexpected fixture price", quote.MaxCredits)
	}
	return quote
}
func confirmPath(path string, q application.MarketingTotalQuote) string {
	return path + "/total-quotes/" + q.QuoteID + "/confirm"
}
func (f marketingConfirmationHTTPFixture) grant(t *testing.T, amount int64) {
	t.Helper()
	if err := billingstore.NewService(f.h.transactions, nil).Grant(context.Background(), f.session, f.workspace.ID, "synthetic-integration-grant", amount); err != nil {
		t.Fatal(err)
	}
}
func (f marketingConfirmationHTTPFixture) member(t *testing.T, role string) (string, string) {
	t.Helper()
	uid := identity.NewID()
	if _, err := f.h.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) SELECT $1,'confirmation-peer@example.test',password_hash,$2 FROM merchant_users WHERE id=$3`, uid, *f.h.now, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,$3)`, f.workspace.ID, uid, role); err != nil {
		t.Fatal(err)
	}
	_, token, err := f.h.svc.Login(context.Background(), identity.Merchant, "confirmation-peer@example.test", adminTestPassword, "", "confirmation-http")
	if err != nil {
		t.Fatal(err)
	}
	return uid, token
}

// Rejection events are separately committed facts; this snapshot checks that
// a rejection leaves all financial/execution facts and action receipts intact.
func confirmationHTTPState(t *testing.T, db *sql.DB) string {
	t.Helper()
	facts := map[string]json.RawMessage{}
	for _, table := range []string{"billing_wallets", "billing_units", "billing_reservations", "billing_credit_grant_lots", "billing_credit_allocations", "billing_ledger", "billing_ledger_allocations", "billing_transaction_groups", "billing_dispatch_outbox", "billing_marketing_budgets", "billing_marketing_grants", "workflow_runs", "workflow_jobs", "workflow_outbox", "workflow_submissions", "workflow_submission_receipts", "creation_video_tasks"} {
		var raw []byte
		if err := db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(r) ORDER BY to_jsonb(r)::text),'[]') FROM ` + table + ` r`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		facts[table] = raw
	}
	var events []byte
	if err := db.QueryRow(`SELECT COALESCE(jsonb_agg(to_jsonb(e) ORDER BY to_jsonb(e)::text),'[]') FROM creation_task_events e WHERE kind<>'confirmation_rejected'`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	facts["creation_task_events"] = events
	raw, _ := json.Marshal(facts)
	return string(raw)
}
func (f marketingConfirmationHTTPFixture) assertCommitted(t *testing.T, q application.MarketingTotalQuote, task, project string) {
	t.Helper()
	var matched int
	err := f.h.db.QueryRow(`SELECT count(*) FROM billing_units u
 JOIN billing_reservations res ON res.workspace_id=u.workspace_id AND res.billing_unit_id=u.id AND res.kind='generation' AND res.amount=110
 JOIN billing_ledger l ON l.workspace_id=u.workspace_id AND l.billing_unit_id=u.id AND l.reservation_id=res.id AND l.kind='generation_reserve' AND l.amount=110
 JOIN billing_transaction_groups tg ON tg.workspace_id=l.workspace_id AND tg.id=l.transaction_group_id
 JOIN billing_credit_allocations a ON a.workspace_id=u.workspace_id AND a.reservation_id=res.id AND a.amount=110
 JOIN billing_ledger_allocations la ON la.workspace_id=u.workspace_id AND la.ledger_id=l.id AND la.allocation_id=a.id AND la.amount=110
 JOIN creation_confirmations c ON c.workspace_id=u.workspace_id AND c.id=u.confirmation_id
 JOIN creation_video_tasks t ON t.workspace_id=c.workspace_id AND t.id=c.video_task_id AND t.project_id=c.project_id AND t.status='queued'
 JOIN creation_requests rq ON rq.workspace_id=t.workspace_id AND rq.id=t.request_id AND rq.workflow_type='marketing_video'
 JOIN workflow_runs r ON r.workspace_id=u.workspace_id AND r.billing_unit_id=u.id AND r.confirmation_id=c.id AND r.video_task_id=t.id AND r.request_id=rq.id AND r.project_revision=c.project_revision AND r.project_id=c.project_id AND r.stage=c.stage
 JOIN workflow_jobs j ON j.workspace_id=r.workspace_id AND j.run_id=r.id AND j.kind='stage_start'
 JOIN workflow_outbox o ON o.workspace_id=r.workspace_id AND o.run_id=r.id AND o.job_id=j.id AND o.kind='run_ready'
 JOIN creation_task_events e ON e.workspace_id=r.workspace_id AND e.video_task_id=t.id AND e.confirmation_id=c.id AND e.billing_unit_id=u.id AND e.run_id=r.id AND e.kind='stage_queued'
 JOIN workflow_submissions s ON s.workspace_id=r.workspace_id AND s.billing_unit_id=u.id AND s.project_ref=r.project_id::text
 JOIN billing_dispatch_outbox d ON d.workspace_id=u.workspace_id AND d.unit_id=u.id
 JOIN billing_marketing_budgets b ON b.workspace_id=u.workspace_id AND b.base_unit_id=u.id AND b.video_task_id=t.id AND b.project_id=r.project_id AND b.max_credits=110
 JOIN billing_marketing_grants g ON g.workspace_id=u.workspace_id AND g.budget_id=b.id AND g.unit_id=u.id AND g.credits=110
 WHERE u.workspace_id=$1 AND u.business_key=$2 AND u.quote_status='confirmed' AND t.id=$3 AND r.project_id=$4
 AND EXISTS(SELECT 1 FROM workflow_submission_receipts receipt WHERE receipt.workspace_id=s.workspace_id AND receipt.submission_id=s.id)`, f.workspace.ID, "quote:"+q.QuoteID, task, project).Scan(&matched)
	if err != nil || matched != 1 {
		t.Fatal("accepted HTTP confirmation lacks complete financial/task/execution association", matched, err)
	}
	var reservations, runs, jobs, outbox, confirmed int
	if err = f.h.db.QueryRow(`SELECT (SELECT count(*) FROM billing_reservations),(SELECT count(*) FROM workflow_runs),(SELECT count(*) FROM workflow_jobs),(SELECT count(*) FROM workflow_outbox),(SELECT count(*) FROM billing_units WHERE quote_status='confirmed')`).Scan(&reservations, &runs, &jobs, &outbox, &confirmed); err != nil {
		t.Fatal(err)
	}
	if reservations != 1 || runs != 1 || jobs != 1 || outbox != 1 || confirmed != 1 {
		t.Fatal("duplicate confirmation effects", reservations, runs, jobs, outbox, confirmed)
	}
}
func (f marketingConfirmationHTTPFixture) hold(t *testing.T, table, id string) (func(), func(int)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	tx, err := f.h.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	var pid int
	if err = tx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	query := `SELECT id FROM projects WHERE id=$1 FOR UPDATE`
	if table == "wallet" {
		query = `SELECT id FROM billing_wallets WHERE workspace_id=$1 FOR UPDATE`
	}
	if _, err = tx.ExecContext(ctx, query, id); err != nil {
		t.Fatal(err)
	}
	return func() {
			if err := tx.Rollback(); err != nil {
				t.Fatal(err)
			}
		}, func(n int) {
			for {
				var count int
				err := f.h.db.QueryRowContext(ctx, `WITH RECURSIVE waiting AS (SELECT pid FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)) UNION SELECT a.pid FROM pg_stat_activity a JOIN waiting w ON w.pid=ANY(pg_blocking_pids(a.pid))) SELECT count(*) FROM waiting`, pid).Scan(&count)
				if err != nil {
					t.Fatal(err)
				}
				if count >= n {
					return
				}
				if ctx.Err() != nil {
					t.Fatal(ctx.Err())
				}
				time.Sleep(5 * time.Millisecond)
			}
		}
}
func TestMarketingConfirmationHTTPFirstCompetitionConsumesOneIntent(t *testing.T) {
	for _, different := range []bool{false, true} {
		t.Run(fmt.Sprint(different), func(t *testing.T) {
			f := marketingConfirmationFixture(t)
			_, peer := f.member(t, "admin")
			f.grant(t, 1000)
			a := f.quote(t, f.path, f.token, "quote-owner")
			b := a
			if different {
				b = f.quote(t, f.path, peer, "quote-peer")
			}
			release, wait := f.hold(t, "project", f.project)
			results := make(chan *httptest.ResponseRecorder, 2)
			go func() {
				results <- f.h.call(identity.Merchant, "POST", confirmPath(f.path, a), f.token, []byte(`{}`), "Idempotency-Key", "first-owner")
			}()
			wait(1)
			go func() {
				results <- f.h.call(identity.Merchant, "POST", confirmPath(f.path, b), peer, []byte(`{}`), "Idempotency-Key", "first-peer")
			}()
			wait(2)
			release()
			accepted, conflicts := 0, 0
			for range 2 {
				response := <-results
				switch response.Code {
				case 202:
					accepted++
				case 409:
					conflicts++
				default:
					t.Fatal(response.Code, response.Body.String())
				}
			}
			want := 2
			if different {
				want = 1
			}
			if accepted != want || conflicts != 2-want {
				t.Fatal("initial competition", accepted, conflicts)
			}
			var key string
			if err := f.h.db.QueryRow(`SELECT business_key FROM billing_units WHERE quote_status='confirmed'`).Scan(&key); err != nil {
				t.Fatal(err)
			}
			winner := a
			if key == "quote:"+b.QuoteID {
				winner = b
			}
			f.assertCommitted(t, winner, f.admitted.VideoTaskID, f.project)
			balance, err := billingstore.NewService(f.h.transactions, nil).GetBalance(context.Background(), f.session, f.workspace.ID)
			if err != nil || balance.Available != 890 || balance.Reserved != 110 {
				t.Fatal(balance, err)
			}
		})
	}
}
func TestMarketingConfirmationHTTPIdentityAndReadOnlyReplay(t *testing.T) {
	f := marketingConfirmationFixture(t)
	uid, member := f.member(t, "member")
	if err := f.h.svc.Reauthenticate(context.Background(), f.session, adminTestPassword, ""); err != nil {
		t.Fatal(err)
	}
	limitPath := "/api/v1/workspaces/" + f.workspace.ID + "/members/" + uid + "/fee-limits"
	limit := []byte(`{"expectedRevision":"0","expectedMemberRevision":"0","single":"0","monthly":null,"reason":"合成确认限额"}`)
	if r := f.h.call(identity.Merchant, "PUT", limitPath, f.token, limit, "Idempotency-Key", identity.NewID()); r.Code != 200 {
		t.Fatal("could not set a zero confirmation limit", r.Code, r.Body.String())
	}
	q := f.quote(t, f.path, f.token, "quote")
	f.grant(t, 1000)
	path := confirmPath(f.path, q)
	for _, tc := range []struct {
		name, token string
		headers     []string
		status      int
	}{{"anonymous", "", nil, 401}, {"admin identity", f.admin.token, nil, 401}, {"origin", f.token, []string{"Origin", "https://foreign.test"}, 403}, {"csrf", f.token, []string{"X-CSRF-Token", "forged"}, 403}, {"member over confirmation limit", member, nil, 409}} {
		t.Run(tc.name, func(t *testing.T) {
			before := confirmationHTTPState(t, f.h.db)
			headers := append([]string{"Idempotency-Key", "denied-" + tc.name}, tc.headers...)
			r := f.h.call(identity.Merchant, "POST", path, tc.token, []byte(`{}`), headers...)
			if r.Code != tc.status {
				t.Fatal(r.Code, r.Body.String())
			}
			if tc.token == member && !strings.Contains(r.Body.String(), `"code":"MEMBER_FEE_LIMIT"`) {
				t.Fatal("expected a member limit rejection", r.Body.String())
			}
			if confirmationHTTPState(t, f.h.db) != before {
				t.Fatal("identity denial retained financial/execution effects")
			}
		})
	}
	if r := f.h.call(identity.Merchant, "POST", path, f.token, []byte(`{}`), "Idempotency-Key", "successful-owner"); r.Code != 202 {
		t.Fatal(r.Code, r.Body.String())
	}
	f.assertCommitted(t, q, f.admitted.VideoTaskID, f.project)
	before := confirmationHTTPState(t, f.h.db)
	if r := f.h.call(identity.Merchant, "POST", path, member, []byte(`{}`), "Idempotency-Key", "successful-owner"); r.Code != 202 {
		t.Fatal("current member cannot restore existing receipt", r.Code, r.Body.String())
	}
	if r := f.h.call(identity.Merchant, "POST", path, member, []byte(`{}`), "Idempotency-Key", "new-member-action"); r.Code != 409 {
		t.Fatal("a different member action reused the consumed quote", r.Code, r.Body.String())
	}
	if _, err := f.h.db.Exec(`DELETE FROM workspace_memberships WHERE workspace_id=$1 AND user_id=$2`, f.workspace.ID, uid); err != nil {
		t.Fatal(err)
	}
	if r := f.h.call(identity.Merchant, "POST", path, member, []byte(`{}`), "Idempotency-Key", "successful-owner"); r.Code != 404 {
		t.Fatal("removed member restored a receipt", r.Code, r.Body.String())
	}
	if err := f.h.svc.Logout(context.Background(), identity.Merchant, f.token); err != nil {
		t.Fatal(err)
	}
	if r := f.h.call(identity.Merchant, "POST", path, f.token, []byte(`{}`), "Idempotency-Key", "successful-owner"); r.Code != 401 {
		t.Fatal("revoked session restored a receipt", r.Code, r.Body.String())
	}
	if confirmationHTTPState(t, f.h.db) != before {
		t.Fatal("read-only recovery or denial changed committed facts")
	}
}
func TestMarketingConfirmationHTTPProfileAdoptionRejectsOldQuoteAndKeepsReceipt(t *testing.T) {
	f := marketingConfirmationFixture(t)
	f.grant(t, 1000)
	old := f.quote(t, f.path, f.token, "before-adoption")
	base := "/api/v1/workspaces/" + f.workspace.ID
	r := f.h.call(identity.Merchant, "POST", base+"/asset-profiles", f.token, []byte(`{"kind":"product","name":"合成商品"}`), "Idempotency-Key", "create-profile")
	if r.Code != 201 {
		t.Fatal(r.Code, r.Body.String())
	}
	var profile assets.Profile
	if err := json.Unmarshal(r.Body.Bytes(), &profile); err != nil {
		t.Fatal(err)
	}
	previous := ""
	adopt := func(revision string) assets.ProfileSnapshot {
		t.Helper()
		price := "10"
		if revision == "1" {
			price = "12"
		}
		body, _ := json.Marshal(map[string]any{"expectedRevision": revision, "files": []any{}, "data": map[string]string{"name": "合成商品", "price": price, "currency": "CNY"}})
		response := f.h.call(identity.Merchant, "POST", base+"/asset-profiles/"+profile.ID+"/versions", f.token, body, "Idempotency-Key", "version-"+revision)
		if response.Code != 201 {
			t.Fatal(response.Code, response.Body.String())
		}
		var version assets.ProfileVersion
		if err := json.Unmarshal(response.Body.Bytes(), &version); err != nil {
			t.Fatal(err)
		}
		body, _ = json.Marshal(map[string]any{"projectRef": f.project, "expectedProjectRevision": revision, "previousSnapshotId": previous, "confirmChanges": true, "profileId": profile.ID, "profileVersionId": version.ID})
		response = f.h.call(identity.Merchant, "POST", base+"/asset-snapshots", f.token, body, "Idempotency-Key", "adopt-"+revision)
		if response.Code != 201 {
			t.Fatal(response.Code, response.Body.String())
		}
		var snapshot assets.ProfileSnapshot
		if err := json.Unmarshal(response.Body.Bytes(), &snapshot); err != nil {
			t.Fatal(err)
		}
		previous = snapshot.ID
		return snapshot
	}
	adopt("0")
	projectResponse := f.h.call(identity.Merchant, "GET", base+"/projects/"+f.project, f.token, nil)
	var currentProject assets.ProfileProject
	if projectResponse.Code != 200 || json.Unmarshal(projectResponse.Body.Bytes(), &currentProject) != nil {
		t.Fatal("read adopted project", projectResponse.Code, projectResponse.Body.String())
	}
	quoteRequired := false
	for _, kind := range currentProject.RequiredConfirmations {
		quoteRequired = quoteRequired || kind == "quote"
	}
	if !quoteRequired {
		t.Fatal("adopted project omitted the current stale quote confirmation", currentProject.RequiredConfirmations)
	}
	before := confirmationHTTPState(t, f.h.db)
	if r = f.h.call(identity.Merchant, "POST", confirmPath(f.path, old), f.token, []byte(`{}`), "Idempotency-Key", "stale"); r.Code != 409 {
		t.Fatal("adopted facts did not invalidate old quote", r.Code, r.Body.String())
	}
	if confirmationHTTPState(t, f.h.db) != before {
		t.Fatal("stale confirmation retained effects")
	}
	fresh := f.quote(t, f.path, f.token, "after-adoption")
	if fresh.Summary.ProjectRevision != "1" {
		t.Fatal("new quote did not bind adopted revision", fresh.Summary.ProjectRevision)
	}
	if r = f.h.call(identity.Merchant, "POST", confirmPath(f.path, fresh), f.token, []byte(`{}`), "Idempotency-Key", "committed"); r.Code != 202 {
		t.Fatal(r.Code, r.Body.String())
	}
	f.assertCommitted(t, fresh, f.admitted.VideoTaskID, f.project)
	adopt("1")
	before = confirmationHTTPState(t, f.h.db)
	for _, tc := range []struct {
		key    string
		status int
	}{{"committed", 202}, {"new-after-adoption", 409}} {
		r = f.h.call(identity.Merchant, "POST", confirmPath(f.path, fresh), f.token, []byte(`{}`), "Idempotency-Key", tc.key)
		if r.Code != tc.status {
			t.Fatal("historical receipt/new action boundary", r.Code, r.Body.String())
		}
	}
	if confirmationHTTPState(t, f.h.db) != before {
		t.Fatal("receipt recovery or stale new action changed committed facts")
	}
}
func TestMarketingConfirmationHTTPSharedWalletRejectsSecondReservation(t *testing.T) {
	f := marketingConfirmationFixture(t)
	first := f.quote(t, f.path, f.token, "first")
	f.grant(t, 150)
	var project string
	if err := f.h.transactions.WithWorkspaceTx(context.Background(), f.session, f.workspace.ID, func(tx *sql.Tx) error {
		var err error
		project, _, err = f.create.CreateProject(context.Background(), creationstore.New(tx, creationstore.References{}), f.workspace.ID, f.session.UserID, "第二合成项目", "second-project")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/workspaces/" + f.workspace.ID + "/projects/" + project + "/marketing-requests"
	r := f.h.call(identity.Merchant, "POST", base, f.token, []byte(`{"licenseRegion":"CN","draftId":"quote-input","revision":"1"}`), "Idempotency-Key", "second-request")
	if r.Code != 202 {
		t.Fatal(r.Code, r.Body.String())
	}
	var admitted creation.Admission
	if err := json.Unmarshal(r.Body.Bytes(), &admitted); err != nil {
		t.Fatal(err)
	}
	path := base + "/" + admitted.VideoTaskID
	second := f.quote(t, path, f.token, "second")
	release, wait := f.hold(t, "wallet", f.workspace.ID)
	responses := make(chan struct {
		index    int
		response *httptest.ResponseRecorder
	}, 2)
	for i, target := range []string{confirmPath(f.path, first), confirmPath(path, second)} {
		go func(i int, target string) {
			responses <- struct {
				index    int
				response *httptest.ResponseRecorder
			}{i, f.h.call(identity.Merchant, "POST", target, f.token, []byte(`{}`), "Idempotency-Key", fmt.Sprint("wallet-", i))}
		}(i, target)
	}
	wait(2)
	release()
	winner, loser := -1, -1
	for range 2 {
		out := <-responses
		if out.response.Code == 202 {
			winner = out.index
		} else if out.response.Code == 409 && errorCode(t, out.response) == "INSUFFICIENT_CREDITS" {
			loser = out.index
		} else {
			t.Fatal(out.response.Code, out.response.Body.String())
		}
	}
	if winner < 0 || loser < 0 {
		t.Fatal("both concurrent requests reserved beyond the wallet", winner, loser)
	}
	quotes := []application.MarketingTotalQuote{first, second}
	paths := []string{f.path, path}
	tasks := []string{f.admitted.VideoTaskID, admitted.VideoTaskID}
	projects := []string{f.project, project}
	f.assertCommitted(t, quotes[winner], tasks[winner], projects[winner])
	balance, err := billingstore.NewService(f.h.transactions, nil).GetBalance(context.Background(), f.session, f.workspace.ID)
	if err != nil || balance.Available != 40 || balance.Reserved != 110 {
		t.Fatal("wallet conservation", balance, err)
	}
	before := confirmationHTTPState(t, f.h.db)
	r = f.h.call(identity.Merchant, "POST", confirmPath(paths[loser], quotes[loser]), f.token, []byte(`{}`), "Idempotency-Key", fmt.Sprint("wallet-", loser))
	if r.Code != 409 || errorCode(t, r) != "INSUFFICIENT_CREDITS" {
		t.Fatal(r.Code, r.Body.String())
	}
	if confirmationHTTPState(t, f.h.db) != before {
		t.Fatal("insufficient-funds retry changed financial/execution facts")
	}
	var status string
	if err = f.h.db.QueryRow(`SELECT status FROM creation_video_tasks WHERE id=$1`, tasks[loser]).Scan(&status); err != nil || status != "awaiting_confirmation" {
		t.Fatal("rejected task was queued", status, err)
	}
}
