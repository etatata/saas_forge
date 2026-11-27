package identity

import (
	"context"
	"database/sql"
	"saasforge.local/backend/internal/identity/store"
	workspacestore "saasforge.local/backend/internal/workspace/store"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"saasforge.local/backend/internal/database"
	"github.com/pquerna/otp/totp"
)

var operatorPermissions = []string{"admin.manage", "merchant.read", "merchant.manage"}

type testAdmin struct {
	session Session
	token   string
	secret  string
}

func loginAdmin(t *testing.T, s *Service, now *time.Time, email string, permissions []string) testAdmin {
	t.Helper()
	ctx := context.Background()
	e, err := s.ProvisionAdmin(ctx, email, fixturePassword, permissions)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixtureDB(t, s).Exec("UPDATE admin_users SET email_verified_at=$1 WHERE id=$2", *now, e.UserID); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(e.URI)
	secret := u.Query().Get("secret")
	code, _ := totp.GenerateCode(secret, *now)
	session, token, err := s.Login(ctx, Admin, email, fixturePassword, code, "client")
	if err != nil {
		t.Fatal(err)
	}
	return testAdmin{session, token, secret}
}

func stepUp(t *testing.T, s *Service, now *time.Time, a testAdmin) {
	t.Helper()
	*now = now.Add(30 * time.Second)
	code, _ := totp.GenerateCode(a.secret, *now)
	if err := s.Reauthenticate(context.Background(), a.session, fixturePassword, code); err != nil {
		t.Fatal(err)
	}
}

func activationToken(t *testing.T, s *Service, mail *captureSender, email string) string {
	t.Helper()
	if _, err := s.ProcessMailBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i := len(mail.messages) - 1; i >= 0; i-- {
		m := mail.messages[i]
		if m.To != email || !strings.Contains(m.Text, "https://admin.test/admin/activate?token=") {
			continue
		}
		words := strings.Fields(m.Text)
		u, err := url.Parse(words[len(words)-1])
		if err != nil {
			t.Fatal(err)
		}
		return u.Query().Get("token")
	}
	t.Fatal("no activation link delivered to", email)
	return ""
}

type auditRow struct {
	actor, target, workspace, action string
	details                          map[string]any
}

func auditRows(t *testing.T, s *Service, action string) []auditRow {
	t.Helper()
	rows, err := fixtureDB(t, s).Query("SELECT COALESCE(actor_id::text,''),COALESCE(target_id::text,''),COALESCE(workspace_id::text,''),action,details FROM identity_audit WHERE identity_domain='admin' AND action=$1 ORDER BY occurred_at,id", action)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []auditRow
	for rows.Next() {
		var r auditRow
		var raw []byte
		if err := rows.Scan(&r.actor, &r.target, &r.workspace, &r.action, &raw); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &r.details); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func assertNoSecretsInAudit(t *testing.T, s *Service, secrets ...string) {
	t.Helper()
	var all string
	if err := fixtureDB(t, s).QueryRow("SELECT COALESCE(string_agg(details::text,' '),'') FROM identity_audit").Scan(&all); err != nil {
		t.Fatal(err)
	}
	for _, secret := range secrets {
		if secret != "" && strings.Contains(all, secret) {
			t.Fatal("audit details contain credential material")
		}
	}
	for _, key := range []string{"password", "token", "secret", "otpauth"} {
		if strings.Contains(strings.ToLower(all), key) {
			t.Fatalf("audit details contain %q", key)
		}
	}
}

// Console provisioning never hands the operator a password or MFA secret; the
// account stays pending until the mailbox owner binds MFA on the activation page.
func TestConsoleProvisionedAdminActivatesWithMFAAndLogsInWithFreshCode(t *testing.T) {
	s, now := fixture(t)
	ctx := context.Background()
	mail := &captureSender{}
	s.cfg.Sender = mail
	op := loginAdmin(t, s, now, "operator@example.test", operatorPermissions)
	stepUp(t, s, now, op)
	account, err := s.ProvisionAdminAccount(ctx, op.session, "New@Example.test", []string{"merchant.read"}, "新运营入职")
	if err != nil {
		t.Fatal(err)
	}
	if account.Status != "pending" || account.Email != "new@example.test" || !slices.Equal(account.Permissions, []string{"merchant.read"}) {
		t.Fatalf("unexpected provisioned account %+v", account)
	}
	var ciphertext []byte
	var verified sql.NullTime
	if err := fixtureDB(t, s).QueryRow("SELECT mfa_ciphertext,email_verified_at FROM admin_users WHERE id=$1", account.ID).Scan(&ciphertext, &verified); err != nil {
		t.Fatal(err)
	}
	if len(ciphertext) != 0 || verified.Valid {
		t.Fatal("pending account was created with MFA or a verified email")
	}
	if _, _, err := s.Login(ctx, Admin, "new@example.test", fixturePassword, "000000", "client"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("pending account could log in", err)
	}
	token := activationToken(t, s, mail, "new@example.test")
	if _, err := s.StartAdminActivation(ctx, "short"); !errors.Is(err, ErrInvalid) {
		t.Fatal("malformed activation token accepted")
	}
	first, err := s.StartAdminActivation(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	enrollment, err := s.StartAdminActivation(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	if enrollment.Secret == "" || enrollment.Secret == first.Secret || !strings.HasPrefix(enrollment.URI, "otpauth://totp/") || enrollment.Email != "new@example.test" {
		t.Fatal("activation start did not regenerate a fresh MFA enrollment")
	}
	stale, _ := totp.GenerateCode(first.Secret, *now)
	if err := s.CompleteAdminActivation(ctx, token, "a-chosen-admin-passphrase", stale, "client"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("replaced MFA secret still activated the account", err)
	}
	code, _ := totp.GenerateCode(enrollment.Secret, *now)
	if err := s.CompleteAdminActivation(ctx, token, "too-short", code, "client"); !errors.Is(err, ErrInvalid) {
		t.Fatal("weak password accepted", err)
	}
	if err := s.CompleteAdminActivation(ctx, token, "a-chosen-admin-passphrase", code, "client"); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteAdminActivation(ctx, token, "another-admin-passphrase", code, "client"); !errors.Is(err, ErrInvalid) {
		t.Fatal("activation link was reusable", err)
	}
	if _, err := s.StartAdminActivation(ctx, token); !errors.Is(err, ErrInvalid) {
		t.Fatal("consumed activation link restarted enrollment")
	}
	if _, _, err := s.Login(ctx, Admin, "new@example.test", "a-chosen-admin-passphrase", code, "client"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("activation code was replayed for login")
	}
	*now = now.Add(30 * time.Second)
	code, _ = totp.GenerateCode(enrollment.Secret, *now)
	session, _, err := s.Login(ctx, Admin, "new@example.test", "a-chosen-admin-passphrase", code, "client")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(session.Permissions, []string{"merchant.read"}) {
		t.Fatal("activated account permissions changed", session.Permissions)
	}
	var provisions []auditRow
	for _, row := range auditRows(t, s, "admin_provision") {
		if row.actor != "" {
			provisions = append(provisions, row)
		}
	}
	if len(provisions) != 1 || provisions[0].actor != op.session.UserID || provisions[0].target != account.ID || provisions[0].details["reason"] != "新运营入职" {
		t.Fatalf("provision audit = %+v", provisions)
	}
	if after, _ := provisions[0].details["permissionsAfter"].([]any); len(after) != 1 || after[0] != "merchant.read" {
		t.Fatal("provision audit lacks granted permissions", provisions[0].details)
	}
	if rows := auditRows(t, s, "admin_activate"); len(rows) != 1 || rows[0].target != account.ID {
		t.Fatalf("activation audit = %+v", rows)
	}
	assertNoSecretsInAudit(t, s, token, enrollment.Secret, first.Secret)
}

func TestActivationLinkExpiresAndResendInvalidatesOlderLink(t *testing.T) {
	s, now := fixture(t)
	ctx := context.Background()
	mail := &captureSender{}
	s.cfg.Sender = mail
	op := loginAdmin(t, s, now, "operator@example.test", operatorPermissions)
	stepUp(t, s, now, op)
	account, err := s.ProvisionAdminAccount(ctx, op.session, "new@example.test", []string{}, "入职")
	if err != nil {
		t.Fatal(err)
	}
	old := activationToken(t, s, mail, "new@example.test")
	if _, err := s.ResendAdminActivation(ctx, op.session, account.ID, ""); err != nil {
		t.Fatal(err)
	}
	fresh := activationToken(t, s, mail, "new@example.test")
	if fresh == old {
		t.Fatal("resend reused the previous link")
	}
	if _, err := s.StartAdminActivation(ctx, old); !errors.Is(err, ErrInvalid) {
		t.Fatal("resend left the previous link usable")
	}
	if _, err := s.StartAdminActivation(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	if rows := auditRows(t, s, "admin_activation_resend"); len(rows) != 1 || rows[0].actor != op.session.UserID || rows[0].target != account.ID {
		t.Fatalf("resend audit = %+v", rows)
	}
	if _, err := s.ResendAdminActivation(ctx, op.session, op.session.UserID, ""); !errors.Is(err, ErrSelfChange) {
		t.Fatal("operator resent activation for an active self", err)
	}
	*now = now.Add(24*time.Hour + time.Minute)
	if _, err := s.StartAdminActivation(ctx, fresh); !errors.Is(err, ErrInvalid) {
		t.Fatal("expired activation link accepted")
	}
	other := loginAdmin(t, s, now, "other@example.test", operatorPermissions)
	stepUp(t, s, now, other)
	if _, err := s.SetAdminStatus(ctx, other.session, account.ID, true, "离职"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResendAdminActivation(ctx, other.session, account.ID, ""); !errors.Is(err, ErrConflict) {
		t.Fatal("disabled account received a new activation link", err)
	}
	restored, err := s.SetAdminStatus(ctx, other.session, account.ID, false, "返岗")
	if err != nil {
		t.Fatal(err)
	}
	if restored.Status != "pending" {
		t.Fatal("restoring a never-activated account made it active", restored.Status)
	}
}

func TestAdminCannotGrantOrRemovePermissionsBeyondOwn(t *testing.T) {
	s, now := fixture(t)
	ctx := context.Background()
	op := loginAdmin(t, s, now, "operator@example.test", []string{"admin.manage", "merchant.read"})
	peer := loginAdmin(t, s, now, "peer@example.test", []string{"merchant.read"})
	costly := loginAdmin(t, s, now, "costly@example.test", []string{"cost.read", "merchant.read"})
	stepUp(t, s, now, op)
	permissions := func(id string) []string {
		t.Helper()
		u, err := s.cfg.Store.ReadAccount(ctx, Admin, "id", id, false)
		if err != nil {
			t.Fatal(err)
		}
		return u.Permissions
	}
	if _, err := s.SetAdminPermissions(ctx, op.session, peer.session.UserID, []string{"merchant.read", "cost.read"}, "越权"); !errors.Is(err, ErrForbidden) {
		t.Fatal("operator granted a permission it does not hold", err)
	}
	if got := permissions(peer.session.UserID); !slices.Equal(got, []string{"merchant.read"}) {
		t.Fatal("rejected grant changed permissions", got)
	}
	if _, err := s.ProvisionAdminAccount(ctx, op.session, "new@example.test", []string{"cost.read"}, "越权"); !errors.Is(err, ErrForbidden) {
		t.Fatal("operator provisioned a permission it does not hold", err)
	}
	if _, err := s.SetAdminPermissions(ctx, op.session, costly.session.UserID, []string{"merchant.read"}, "越权移除"); !errors.Is(err, ErrForbidden) {
		t.Fatal("operator removed a permission it does not hold", err)
	}
	if _, err := s.SetAdminPermissions(ctx, op.session, peer.session.UserID, []string{"merchant.read", "*"}, "通配"); !errors.Is(err, ErrInvalid) {
		t.Fatal("unknown permission accepted", err)
	}
	updated, err := s.SetAdminPermissions(ctx, op.session, costly.session.UserID, []string{"cost.read"}, "调整")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(updated.Permissions, []string{"cost.read"}) {
		t.Fatal("held permission removal not applied", updated.Permissions)
	}
	rows := auditRows(t, s, "admin_permissions_change")
	if len(rows) != 1 || rows[0].actor != op.session.UserID || rows[0].target != costly.session.UserID || rows[0].details["reason"] != "调整" {
		t.Fatalf("permission audit = %+v", rows)
	}
	if before, _ := rows[0].details["permissionsBefore"].([]any); len(before) != 2 {
		t.Fatal("permission audit lacks previous value", rows[0].details)
	}
	if _, err := s.SetAdminPermissions(ctx, op.session, op.session.UserID, []string{"merchant.read"}, "自改"); !errors.Is(err, ErrSelfChange) {
		t.Fatal("operator changed its own permissions", err)
	}
	if _, err := s.SetAdminStatus(ctx, op.session, op.session.UserID, true, "自停"); !errors.Is(err, ErrSelfChange) {
		t.Fatal("operator disabled itself", err)
	}
	stepUp(t, s, now, peer)
	if _, err := s.SetAdminPermissions(ctx, peer.session, costly.session.UserID, []string{"cost.read", "merchant.read"}, "无权"); !errors.Is(err, ErrForbidden) {
		t.Fatal("admin without admin.manage changed permissions", err)
	}
	if _, err := s.ListAdmins(ctx, peer.session, "", 20); !errors.Is(err, ErrForbidden) {
		t.Fatal("admin without admin.manage listed admins", err)
	}
}

func TestLastAdminManagerGuardLocksAllHolders(t *testing.T) {
	s, now := fixture(t)
	ctx := context.Background()
	a := loginAdmin(t, s, now, "a@example.test", []string{"admin.manage"})
	b := loginAdmin(t, s, now, "b@example.test", []string{"admin.manage"})
	err := database.WithinTx(ctx, fixtureDB(t, s), func(tx *sql.Tx) error {
		if err := lockAdminManagers(ctx, store.New(tx), nil); err != nil {
			return err
		}
		return requireAdminManagerRemains(ctx, store.New(tx), []string{a.session.UserID, b.session.UserID})
	})
	if !errors.Is(err, ErrLastAdminManager) {
		t.Fatal("removing every admin.manage holder was not rejected", err)
	}
	stepUp(t, s, now, a)
	stepUp(t, s, now, b)
	type attempt struct {
		name string
		run  func() error
	}
	attempts := []attempt{
		{"a disables b", func() error { _, err := s.SetAdminStatus(ctx, a.session, b.session.UserID, true, "并发"); return err }},
		{"b removes admin.manage from a", func() error {
			_, err := s.SetAdminPermissions(ctx, b.session, a.session.UserID, []string{}, "并发")
			return err
		}},
	}
	blocker, err := fixtureDB(t, s).BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := blocker.Exec("SELECT id FROM admin_users ORDER BY id FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	results := make([]error, len(attempts))
	var wg sync.WaitGroup
	for i, item := range attempts {
		wg.Add(1)
		go func() { defer wg.Done(); results[i] = item.run() }()
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting int
		if err := fixtureDB(t, s).QueryRow("SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%FROM admin_users%FOR UPDATE%'").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("concurrent operations did not wait for admin locks")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := blocker.Commit(); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	succeeded := 0
	for _, err := range results {
		if err == nil {
			succeeded++
		}
	}
	if succeeded != 1 {
		t.Fatalf("expected exactly one concurrent change to win, results=%v", results)
	}
	var holders int
	if err := fixtureDB(t, s).QueryRow(`SELECT count(*) FROM admin_users WHERE status='active' AND permissions @> '["admin.manage"]'::jsonb`).Scan(&holders); err != nil {
		t.Fatal(err)
	}
	if holders != 1 {
		t.Fatal("concurrent changes removed the last admin.manage holder", holders)
	}
}

func TestAdminHighRiskOperationsRequireRecentReauthentication(t *testing.T) {
	s, now := fixture(t)
	ctx := context.Background()
	s.cfg.Sender = &captureSender{}
	op := loginAdmin(t, s, now, "operator@example.test", operatorPermissions)
	uid := seedMerchant(t, s)
	_, merchantToken, err := s.Login(ctx, Merchant, "owner@example.test", fixturePassword, "", "client")
	if err != nil {
		t.Fatal(err)
	}
	merchant, _ := s.Authenticate(ctx, Merchant, merchantToken)
	w, err := s.WorkspaceService(merchant).EnsureWorkspace(ctx, workspaceActor(merchant))
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string]func() error{
		"provision": func() error {
			_, err := s.ProvisionAdminAccount(ctx, op.session, "x@example.test", []string{}, "入职")
			return err
		},
		"disable":    func() error { _, err := s.SetMerchantUserStatus(ctx, op.session, uid, true, "违规"); return err },
		"restrict":   func() error { _, err := s.SetWorkspaceRestriction(ctx, op.session, w.ID, true, "风控"); return err },
		"permission": func() error { _, err := s.SetAdminPermissions(ctx, op.session, uid, []string{}, "调整"); return err },
	}
	for name, run := range checks {
		if err := run(); !errors.Is(err, ErrReauthentication) {
			t.Fatalf("%s without step-up = %v", name, err)
		}
	}
	stepUp(t, s, now, op)
	*now = now.Add(6 * time.Minute)
	for name, run := range checks {
		if err := run(); !errors.Is(err, ErrReauthentication) {
			t.Fatalf("%s with stale step-up = %v", name, err)
		}
	}
	stepUp(t, s, now, op)
	if err := checks["provision"](); err != nil {
		t.Fatal(err)
	}
	if err := checks["restrict"](); err != nil {
		t.Fatal(err)
	}
}

// Disabling bumps the account security version through the existing trigger, so
// the next request fails while memberships and workspace data stay untouched.
func TestDisablingMerchantUserEndsNextRequestAndKeepsWorkspace(t *testing.T) {
	s, now := fixture(t)
	ctx := context.Background()
	op := loginAdmin(t, s, now, "operator@example.test", operatorPermissions)
	uid := seedMerchant(t, s)
	_, token, err := s.Login(ctx, Merchant, "owner@example.test", fixturePassword, "", "client")
	if err != nil {
		t.Fatal(err)
	}
	merchant, _ := s.Authenticate(ctx, Merchant, token)
	w, err := s.WorkspaceService(merchant).EnsureWorkspace(ctx, workspaceActor(merchant))
	if err != nil {
		t.Fatal(err)
	}
	stepUp(t, s, now, op)
	user, err := s.SetMerchantUserStatus(ctx, op.session, uid, true, "违规内容")
	if err != nil {
		t.Fatal(err)
	}
	if user.Status != "disabled" || user.MaskedEmail != "o***@example.test" {
		t.Fatalf("disable result %+v", user)
	}
	if _, err := s.Authenticate(ctx, Merchant, token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("disabled merchant session still authenticated")
	}
	if _, _, err := s.Login(ctx, Merchant, "owner@example.test", fixturePassword, "", "client"); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("disabled merchant could log in")
	}
	var memberships, workspaces int
	if err := fixtureDB(t, s).QueryRow("SELECT count(*) FROM workspace_memberships WHERE user_id=$1 AND role='owner'", uid).Scan(&memberships); err != nil {
		t.Fatal(err)
	}
	if err := fixtureDB(t, s).QueryRow("SELECT count(*) FROM workspaces WHERE id=$1", w.ID).Scan(&workspaces); err != nil {
		t.Fatal(err)
	}
	if memberships != 1 || workspaces != 1 {
		t.Fatal("disabling removed workspace ownership")
	}
	if _, err := s.SetMerchantUserStatus(ctx, op.session, uid, true, "重复"); !errors.Is(err, ErrConflict) {
		t.Fatal("disabling twice was not a conflict", err)
	}
	if _, err := s.SetMerchantUserStatus(ctx, op.session, uid, false, "申诉通过"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, Merchant, token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("restore revived an old merchant session")
	}
	if _, _, err := s.Login(ctx, Merchant, "owner@example.test", fixturePassword, "", "client"); err != nil {
		t.Fatal("restored merchant cannot log in", err)
	}
	rows := auditRows(t, s, "merchant_user_disable")
	if len(rows) != 1 || rows[0].actor != op.session.UserID || rows[0].target != uid || rows[0].details["targetDomain"] != "merchant" || rows[0].details["reason"] != "违规内容" {
		t.Fatalf("merchant disable audit = %+v", rows)
	}
	if rows := auditRows(t, s, "merchant_user_restore"); len(rows) != 1 {
		t.Fatalf("merchant restore audit = %+v", rows)
	}
	assertNoSecretsInAudit(t, s, token)
}

func TestWorkspaceRestrictionGateAndMerchantReadFlag(t *testing.T) {
	s, now := fixture(t)
	ctx := context.Background()
	op := loginAdmin(t, s, now, "operator@example.test", operatorPermissions)
	seedMerchant(t, s)
	_, token, err := s.Login(ctx, Merchant, "owner@example.test", fixturePassword, "", "client")
	if err != nil {
		t.Fatal(err)
	}
	merchant, _ := s.Authenticate(ctx, Merchant, token)
	w, err := s.WorkspaceService(merchant).EnsureWorkspace(ctx, workspaceActor(merchant))
	if err != nil {
		t.Fatal(err)
	}
	gate := func() error {
		return database.WithinTx(ctx, fixtureDB(t, s), func(tx *sql.Tx) error { return RequireWorkspaceUnrestricted(ctx, workspacestore.New(tx), w.ID) })
	}
	if err := gate(); err != nil || w.Restricted {
		t.Fatal("new workspace started restricted", err)
	}
	stepUp(t, s, now, op)
	if _, err := s.SetWorkspaceRestriction(ctx, op.session, w.ID, true, ""); !errors.Is(err, ErrInvalid) {
		t.Fatal("restriction without reason accepted", err)
	}
	detail, err := s.SetWorkspaceRestriction(ctx, op.session, w.ID, true, "疑似欺诈")
	if err != nil {
		t.Fatal(err)
	}
	if detail.Restriction == nil || detail.Restriction.Reason != "疑似欺诈" || detail.Restriction.RestrictedBy != "operator@example.test" {
		t.Fatalf("restriction detail %+v", detail.Restriction)
	}
	if err := gate(); !errors.Is(err, ErrWorkspaceRestricted) {
		t.Fatal("restricted workspace passed the gate", err)
	}
	current, err := s.WorkspaceService(merchant).GetWorkspace(ctx, workspaceActor(merchant), w.ID)
	if err != nil || !current.Restricted {
		t.Fatal("merchant workspace read lacks restriction flag", err)
	}
	if _, err := s.SetWorkspaceRestriction(ctx, op.session, w.ID, true, "重复"); !errors.Is(err, ErrConflict) {
		t.Fatal("double restriction was not a conflict", err)
	}
	if _, err := s.SetWorkspaceRestriction(ctx, op.session, w.ID, false, "核实无误"); err != nil {
		t.Fatal(err)
	}
	if err := gate(); err != nil {
		t.Fatal("unrestricted workspace still blocked", err)
	}
	if err := database.WithinTx(ctx, fixtureDB(t, s), func(tx *sql.Tx) error { return RequireWorkspaceUnrestricted(ctx, workspacestore.New(tx), NewID()) }); !errors.Is(err, ErrNotFound) {
		t.Fatal("unknown workspace passed the gate", err)
	}
	rows := auditRows(t, s, "workspace_restrict")
	if len(rows) != 1 || rows[0].workspace != w.ID || rows[0].target != w.ID || rows[0].actor != op.session.UserID || rows[0].details["targetDomain"] != "merchant" {
		t.Fatalf("restriction audit = %+v", rows)
	}
	if rows := auditRows(t, s, "workspace_unrestrict"); len(rows) != 1 || rows[0].details["reason"] != "核实无误" {
		t.Fatalf("unrestriction audit = %+v", rows)
	}
}

func TestMerchantReadCannotManageAndQueriesAreMasked(t *testing.T) {
	s, now := fixture(t)
	ctx := context.Background()
	reader := loginAdmin(t, s, now, "reader@example.test", []string{"merchant.read"})
	none := loginAdmin(t, s, now, "none@example.test", []string{})
	uid := seedMerchant(t, s)
	_, token, err := s.Login(ctx, Merchant, "owner@example.test", fixturePassword, "", "client")
	if err != nil {
		t.Fatal(err)
	}
	merchant, _ := s.Authenticate(ctx, Merchant, token)
	w, err := s.WorkspaceService(merchant).EnsureWorkspace(ctx, workspaceActor(merchant))
	if err != nil {
		t.Fatal(err)
	}
	seedBillingQueryFacts(t, s, w.ID, *now)
	if _, err := fixtureDB(t, s).Exec("INSERT INTO registration_invitations(id,email,token_digest,issuer_ref,created_at,expires_at,revoked_at,delivered_at) VALUES ($1,'owner@example.test',$2,'test:operator',$3,$4,$3,$3)", NewID(), digest("seeded-invitation"), now.Add(-time.Hour), now.Add(6*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	page, err := s.ListMerchantUsers(ctx, reader.session, "", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].MaskedEmail != "o***@example.test" || page.Items[0].ID != uid {
		t.Fatalf("merchant list %+v", page.Items)
	}
	for _, q := range []string{"OWNER@example.test", uid} {
		found, err := s.ListMerchantUsers(ctx, reader.session, q, "", 20)
		if err != nil || len(found.Items) != 1 {
			t.Fatalf("exact lookup %q = %+v %v", q, found.Items, err)
		}
	}
	if found, err := s.ListMerchantUsers(ctx, reader.session, "owner", "", 20); err != nil || len(found.Items) != 0 {
		t.Fatal("partial email matched a merchant account", found.Items, err)
	}
	detail, err := s.GetMerchantUser(ctx, reader.session, uid)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Memberships) != 1 || detail.Memberships[0].WorkspaceID != w.ID || detail.Memberships[0].Role != "owner" || len(detail.RecentLogins) != 1 {
		t.Fatalf("merchant detail %+v", detail)
	}
	if len(detail.Invitations) != 1 || detail.Invitations[0].Status != "revoked" || detail.Invitations[0].DeliveredAt == nil {
		t.Fatalf("merchant invitation records %+v", detail.Invitations)
	}
	spaces, err := s.ListAdminWorkspaces(ctx, reader.session, "我的", "", 20)
	if err != nil || len(spaces.Items) != 1 || spaces.Items[0].ID != w.ID {
		t.Fatalf("workspace search %+v %v", spaces.Items, err)
	}
	space, err := s.GetAdminWorkspace(ctx, reader.session, w.ID)
	if err != nil {
		t.Fatal(err)
	}
	if space.Wallet.Available != "120" || space.Wallet.Reserved != "30" || space.Wallet.RefundReserved != "5" || len(space.Members) != 1 || space.Members[0].MaskedEmail != "o***@example.test" || space.Members[0].Status != "active" {
		t.Fatalf("workspace detail %+v", space)
	}
	usage := map[string]string{}
	for _, item := range space.Usage {
		usage[item.Kind] = item.Amount
	}
	if usage["grant"] != "30" || usage["generation_reserve"] != "30" || usage["refund_reserve"] != "5" || len(usage) != 3 {
		t.Fatal("30-day ledger summary wrong", usage)
	}
	raw, _ := json.Marshal([]any{page, detail, spaces, space})
	if strings.Contains(string(raw), "owner@example.test") {
		t.Fatal("merchant query exposed an unmasked email")
	}
	stepUp(t, s, now, reader)
	if _, err := s.SetMerchantUserStatus(ctx, reader.session, uid, true, "违规"); !errors.Is(err, ErrForbidden) {
		t.Fatal("merchant.read disabled a merchant user", err)
	}
	if _, err := s.SetWorkspaceRestriction(ctx, reader.session, w.ID, true, "风控"); !errors.Is(err, ErrForbidden) {
		t.Fatal("merchant.read restricted a workspace", err)
	}
	if _, err := s.ListMerchantUsers(ctx, none.session, "", "", 20); !errors.Is(err, ErrForbidden) {
		t.Fatal("admin without merchant.read listed merchant users", err)
	}
	if _, err := s.GetAdminWorkspace(ctx, none.session, w.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal("admin without merchant.read opened a workspace", err)
	}
	if _, err := s.ListMerchantUsers(ctx, merchant, "", "", 20); !errors.Is(err, ErrForbidden) {
		t.Fatal("merchant session reached admin query", err)
	}
}

func TestMaskEmailKeepsFirstCharacterAndDomain(t *testing.T) {
	for in, want := range map[string]string{"owner@example.test": "o***@example.test", "a@b.test": "a***@b.test", "张三@例子.test": "张***@例子.test"} {
		if got := maskEmail(in); got != want {
			t.Fatalf("maskEmail(%q)=%q want %q", in, got, want)
		}
	}
}
