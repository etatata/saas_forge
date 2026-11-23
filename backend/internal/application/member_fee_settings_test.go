package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

func memberFeeFixture(t *testing.T) (admissionFixture, *MemberFeeSettings, billing.MemberFeeLimitCommand) {
	t.Helper()
	f := admissionFixtureFor(t)
	ctx := context.Background()
	target := kernel.NewID()
	if _, err := f.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) SELECT $1,'fee-target@example.test',password_hash,$2 FROM merchant_users WHERE id=$3`, target, f.now(), f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'member')`, f.wid, target); err != nil {
		t.Fatal(err)
	}
	var revision string
	if err := f.db.QueryRow(`SELECT revision::text FROM workspace_memberships WHERE workspace_id=$1 AND user_id=$2`, f.wid, target).Scan(&revision); err != nil {
		t.Fatal(err)
	}
	s, err := NewMemberFeeSettings(f.transactions, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.auth.Reauthenticate(ctx, f.session, "input-admission-fixture-only", ""); err != nil {
		t.Fatal(err)
	}
	single, monthly := int64(300), int64(2000)
	return f, s, billing.MemberFeeLimitCommand{WorkspaceID: f.wid, UserID: target, ActionID: kernel.NewID(), ExpectedMemberRevision: revision, Single: &single, Monthly: &monthly, Reason: "合成费用授权设置"}
}

func TestMemberFeeSettingsConcurrentOwnersCannotOverwriteSameBaseline(t *testing.T) {
	f, s, in := memberFeeFixture(t)
	ctx := context.Background()
	uid := kernel.NewID()
	if _, err := f.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) SELECT $1,'fee-other-owner@example.test',password_hash,$2 FROM merchant_users WHERE id=$3`, uid, f.now(), f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'owner')`, f.wid, uid); err != nil {
		t.Fatal(err)
	}
	other, _, err := f.auth.Login(ctx, identity.Merchant, "fee-other-owner@example.test", "input-admission-fixture-only", "", "fee-concurrency")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.auth.Reauthenticate(ctx, other, "input-admission-fixture-only", ""); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for _, actor := range []identity.Session{f.session, other} {
		go func(actor identity.Session) {
			command := in
			command.ActionID = kernel.NewID()
			_, err := s.Update(ctx, actor, command)
			results <- err
		}(actor)
	}
	wins, conflicts := 0, 0
	for n := 0; n < 2; n++ {
		err := <-results
		if err == nil {
			wins++
		} else if errors.Is(err, kernel.ErrConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM billing_member_fee_limit_versions`).Scan(&count); err != nil || count != 1 || wins != 1 || conflicts != 1 {
		t.Fatal("stale owner overwrote concurrent authority", count, wins, conflicts, err)
	}
}

func TestMemberFeeSettingsRechecksFreshnessAfterWriteWait(t *testing.T) {
	f, s, in := memberFeeFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	blocker, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback()
	var pid int
	if err := blocker.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if _, err := blocker.ExecContext(ctx, `SELECT pg_advisory_xact_lock(7162077)`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.ExecContext(ctx, `CREATE FUNCTION hold_fee_head() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_advisory_xact_lock(7162077); RETURN NEW; END $$; CREATE TRIGGER hold_fee_head BEFORE INSERT ON billing_member_fee_limit_heads FOR EACH ROW EXECUTE FUNCTION hold_fee_head()`); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { _, err := s.Update(ctx, f.session, in); result <- err }()
	for {
		var waiting bool
		if err := f.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(5 * time.Millisecond):
		}
	}
	if _, err := f.db.ExecContext(ctx, `UPDATE merchant_sessions SET reauthenticated_at=$1 WHERE user_id=$2`, f.now().Add(-10*time.Minute), f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if err := blocker.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, identity.ErrReauthentication) {
		t.Fatal("stale password verification survived write wait", err)
	}
	var count int
	if err := f.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM billing_member_fee_limit_versions)+(SELECT count(*) FROM billing_member_fee_limit_heads)`).Scan(&count); err != nil || count != 0 {
		t.Fatal("late authentication rejection committed authority", count, err)
	}
}
func TestMemberFeeSettingsOwnerAppendReplayConflictAndSourceScope(t *testing.T) {
	f, s, in := memberFeeFixture(t)
	ctx := context.Background()
	first, err := s.Update(ctx, f.session, in)
	if err != nil || first.Revision != 1 {
		t.Fatal(first, err)
	}
	replay, err := s.Update(ctx, f.session, in)
	if err != nil || replay.ID != first.ID {
		t.Fatal("original receipt lost", replay, err)
	}
	monthly := int64(1000)
	changed := in
	changed.Monthly = &monthly
	if _, err := s.Update(ctx, f.session, changed); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("action changed authority", err)
	}
	changed.ActionID, changed.ExpectedRevision = kernel.NewID(), 1
	changed.Single = nil
	second, err := s.Update(ctx, f.session, changed)
	if err != nil || second.Revision != 2 || second.PreviousID != first.ID || second.Command.Single != nil || *second.PreviousSingle != 300 {
		t.Fatal(second, err)
	}
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM billing_member_fee_limit_versions`).Scan(&count); err != nil || count != 2 {
		t.Fatal("history lost", count, err)
	}
	promoted, err := f.auth.UpdateWorkspaceMember(ctx, f.session, f.wid, in.UserID, "admin", in.ExpectedMemberRevision)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.auth.UpdateWorkspaceMember(ctx, f.session, f.wid, in.UserID, "member", promoted.Revision); err != nil {
		t.Fatal(err)
	}
	if replay, err := s.Update(ctx, f.session, in); err != nil || replay.ID != first.ID {
		t.Fatal("membership change lost original setting receipt", replay, err)
	}
	var head string
	if err := f.db.QueryRow(`SELECT receipt_id::text FROM billing_member_fee_limit_heads WHERE workspace_id=$1 AND user_id=$2`, f.wid, in.UserID).Scan(&head); err != nil || head != second.ID {
		t.Fatal("old action restored obsolete authority", head, err)
	}
	changed.ActionID, changed.ExpectedRevision, changed.UserID = kernel.NewID(), 2, kernel.NewID()
	if _, err := s.Update(ctx, f.session, changed); !errors.Is(err, identity.ErrNotFound) {
		t.Fatal("foreign target accepted", err)
	}
	for _, role := range []string{"admin", "member"} {
		if _, err := f.db.Exec(`UPDATE workspace_memberships SET role=$1 WHERE workspace_id=$2 AND user_id=$3`, role, f.wid, f.session.UserID); err != nil {
			t.Fatal(err)
		}
		changed = in
		changed.ActionID = kernel.NewID()
		changed.ExpectedRevision = 2
		if _, err := s.Update(ctx, f.session, changed); !errors.Is(err, identity.ErrForbidden) {
			t.Fatal("non-owner changed financial authority", role, err)
		}
	}
}
func TestMemberFeeSettingsWriteFailureAndFactMutationLeaveOriginalAuthority(t *testing.T) {
	f, s, in := memberFeeFixture(t)
	ctx := context.Background()
	first, err := s.Update(ctx, f.session, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`CREATE FUNCTION fail_fee_head() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic fee head fault'; END $$; CREATE TRIGGER fail_fee_head BEFORE UPDATE ON billing_member_fee_limit_heads FOR EACH ROW EXECUTE FUNCTION fail_fee_head()`); err != nil {
		t.Fatal(err)
	}
	in.ActionID, in.ExpectedRevision = kernel.NewID(), 1
	in.Single = nil
	if _, err := s.Update(ctx, f.session, in); err == nil {
		t.Fatal("failed transaction returned success")
	}
	if _, err := f.db.Exec(`DROP FUNCTION fail_fee_head() CASCADE`); err != nil {
		t.Fatal(err)
	}
	var count, head int
	if err := f.db.QueryRow(`SELECT (SELECT count(*) FROM billing_member_fee_limit_versions),(SELECT revision FROM billing_member_fee_limit_heads WHERE workspace_id=$1 AND user_id=$2)`, f.wid, in.UserID).Scan(&count, &head); err != nil || count != 1 || head != 1 {
		t.Fatal("failed head left financial history", count, head, err)
	}
	if _, err := s.Update(ctx, f.session, in); err != nil {
		t.Fatal("same failed action could not resume", err)
	}
	for _, query := range []string{`UPDATE billing_member_fee_limit_versions SET single_limit=999`, `DELETE FROM billing_member_fee_limit_versions`, `TRUNCATE billing_member_fee_limit_versions CASCADE`, `UPDATE billing_member_fee_limit_heads SET revision=1,receipt_id='` + first.ID + `'`} {
		if _, err := f.db.Exec(query); err == nil {
			t.Fatal("immutable financial setting accepted mutation", query)
		}
	}
}
