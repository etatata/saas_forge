package application

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"github.com/pquerna/otp/totp"
)

func TestMemberFeeConfirmationRecoversReleasedAllowance(t *testing.T) {
	f, request, member := memberFeeConfirmFixture(t)
	ctx := context.Background()
	first, second := request, request
	first.ID, first.ConfirmationID = "member-fee-first", ""
	second.ID, second.ConfirmationID = "member-fee-second", ""
	one, err := f.service.CreateQuote(ctx, f.session, first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.CreateQuote(ctx, f.session, second); err != nil {
		t.Fatal(err)
	}
	if err := setMemberFeeTestLimits(ctx, f, member.UserID, one.MaxCredits); err != nil {
		t.Fatal(err)
	}
	confirm := func(id, key string) error {
		return f.service.ConfirmQuoteAndSubmit(ctx, member, f.wid, f.project, id, key)
	}
	type result struct {
		id, key string
		err     error
	}
	out := make(chan result, 2)
	for _, quote := range []QuoteRequest{first, second} {
		go func() {
			key := quote.ID + "-confirm"
			out <- result{id: quote.ID, key: key, err: confirm(quote.ID, key)}
		}()
	}
	winner, rejected := <-out, <-out
	if winner.err != nil {
		winner, rejected = rejected, winner
	}
	if winner.err != nil || !errors.Is(rejected.err, billing.ErrMemberFeeLimit) {
		t.Fatalf("expected exactly one permitted confirmation: %v, %v", winner.err, rejected.err)
	}
	if err := confirm(winner.id, winner.key); err != nil {
		t.Fatal("member replay failed", err)
	}
	for range 2 {
		if err := f.service.billing.Release(ctx, f.session, f.wid, "quote:"+winner.id, one.MaxCredits); err != nil {
			t.Fatal(err)
		}
	}
	if err := confirm(rejected.id, rejected.key); err != nil {
		t.Fatalf("released credits did not restore the member's original month allowance: %v", err)
	}
}

func TestMemberFeeReturnRestoresOnlyTheOriginalBusinessMonth(t *testing.T) {
	f, request, member := memberFeeConfirmFixture(t)
	ctx := context.Background()
	phase := time.Date(2026, 11, 30, 15, 59, 0, 0, time.UTC)
	clock := func() time.Time { return phase }
	f.service.now = clock
	f.service.billing = billingstore.NewService(f.transactions, clock)
	create := func(id string) billing.Quote {
		t.Helper()
		request.ID, request.ConfirmationID = id, ""
		quote, err := f.service.CreateQuote(ctx, f.session, request)
		if err != nil {
			t.Fatal(err)
		}
		return quote
	}
	confirm := func(id string) error {
		return f.service.ConfirmQuoteAndSubmit(ctx, member, f.wid, f.project, id, id+"-confirm")
	}
	november := create("member-november")
	if err := setMemberFeeTestLimits(ctx, f, member.UserID, november.MaxCredits); err != nil {
		t.Fatal(err)
	}
	if err := confirm(november.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.service.billing.Settle(ctx, f.session, f.wid, "quote:"+november.ID, november.MaxCredits); err != nil {
		t.Fatal(err)
	}
	phase = phase.Add(2 * time.Minute)
	december := create("member-december")
	if err := confirm(december.ID); err != nil {
		t.Fatal("new business month should have its own allowance", err)
	}
	for range 2 {
		if err := f.service.billing.Refund(ctx, f.session, f.wid, "quote:"+november.ID, 1); err != nil {
			t.Fatal(err)
		}
	}
	var novemberUsage, decemberUsage int64
	if err := f.db.QueryRow(`SELECT billing_member_fee_usage($1,$2,DATE '2026-11-01')::bigint,
	 billing_member_fee_usage($1,$2,DATE '2026-12-01')::bigint`, f.wid, member.UserID).Scan(&novemberUsage, &decemberUsage); err != nil {
		t.Fatal(err)
	}
	if novemberUsage != november.MaxCredits-1 || decemberUsage != december.MaxCredits {
		t.Fatalf("partial or replayed return moved between business months: November %d, December %d", novemberUsage, decemberUsage)
	}
	another := create("member-december-second")
	if err := confirm(another.ID); !errors.Is(err, billing.ErrMemberFeeLimit) {
		t.Fatalf("old month's refund increased the current period: %v", err)
	}
	if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, another.ID, "owner-confirms-over-member-limit"); err != nil {
		t.Fatalf("workspace owner could not confirm the member's over-limit quote: %v", err)
	}
}

func TestMemberFeeDefaultUsesPublishedRevisionAtConfirmation(t *testing.T) {
	f, request, member := memberFeeConfirmFixture(t)
	ctx := context.Background()
	parameters, err := platformconfigstore.NewService(f.transactions, f.now)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := identity.New(identityinfra.Configure(f.db, identity.Config{
		AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("I", 32)),
		MerchantOrigin: "http://localhost:4300", AdminOrigin: "http://localhost:4301",
		OperatorRef: "synthetic-member-fee-publication", Now: f.now,
	}))
	if err != nil {
		t.Fatal(err)
	}
	const email = "fee-parameter-operator@example.test"
	enrollment, err := auth.ProvisionAdmin(ctx, email, "synthetic-fee-publication-only", []string{identity.PermissionOperationRead, identity.PermissionOperationConfigure})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE admin_users SET email_verified_at=$1 WHERE id=$2`, f.now(), enrollment.UserID); err != nil {
		t.Fatal(err)
	}
	uri, err := url.Parse(enrollment.URI)
	if err != nil {
		t.Fatal(err)
	}
	code, err := totp.GenerateCode(uri.Query().Get("secret"), f.now())
	if err != nil {
		t.Fatal(err)
	}
	operator, _, err := auth.Login(ctx, identity.Admin, email, "synthetic-fee-publication-only", code, "fee-parameter-publication")
	if err != nil {
		t.Fatal(err)
	}
	const key = "member_fee_limit_single"
	draft, err := parameters.SaveOperationParameterDraft(ctx, operator, key, "1", json.RawMessage("0"), "合成成员参数发布")
	if err != nil {
		t.Fatal(err)
	}
	createQuote := func(id string) billing.Quote {
		t.Helper()
		request.ID, request.ConfirmationID = id, ""
		quote, err := f.service.CreateQuote(ctx, f.session, request)
		if err != nil {
			t.Fatal(err)
		}
		return quote
	}
	confirm := func(actor identity.Session, id string) error {
		return f.service.ConfirmQuoteAndSubmit(ctx, actor, f.wid, f.project, id, id+"-confirm")
	}
	original, next := createQuote("member-default-original"), createQuote("member-default-next")
	if err := confirm(member, original.ID); err != nil {
		t.Fatalf("a draft default changed the current limit: %v", err)
	}
	if _, err := parameters.PublishOperationParameter(ctx, operator, draft.Key, draft.Version); err != nil {
		t.Fatal(err)
	}
	before := confirmationMoneySnapshot(t, f)
	if err := confirm(member, next.ID); !errors.Is(err, billing.ErrMemberFeeLimit) {
		t.Fatalf("new confirmation did not use the current published default: %v", err)
	}
	if err := confirm(member, original.ID); err != nil {
		t.Fatalf("published default changed the original confirmation replay: %v", err)
	}
	if after := confirmationMoneySnapshot(t, f); after != before {
		t.Fatal("rejection or replay changed funds or execution")
	}
	var amount, single, version, monthlyVersion int64
	if err := f.db.QueryRow(`SELECT amount,single_limit,single_parameter_version,monthly_parameter_version
	 FROM billing_member_fee_confirmations WHERE workspace_id=$1 AND user_id=$2`, f.wid, member.UserID).
		Scan(&amount, &single, &version, &monthlyVersion); err != nil {
		t.Fatal(err)
	}
	if amount != original.MaxCredits || single != 500 || version != 1 || monthlyVersion != 1 {
		t.Fatalf("incorrect frozen member defaults: amount %d, limit %d, versions %d/%d", amount, single, version, monthlyVersion)
	}
	admin := createMemberFeeActor(t, f, "fee-workspace-admin@example.test", "admin")
	if err := confirm(admin, next.ID); err != nil {
		t.Fatalf("workspace admin could not confirm a quote rejected for a member: %v", err)
	}
}

func memberFeeConfirmFixture(t *testing.T) (admissionFixture, QuoteRequest, identity.Session) {
	t.Helper()
	f, request, _, _ := confirmationFixture(t)
	ctx := context.Background()
	member := createMemberFeeActor(t, f, "monthly-fee-member@example.test", "member")
	if err := f.service.billing.Grant(ctx, f.session, f.wid, "member-fee-wallet", 100); err != nil {
		t.Fatal(err)
	}
	return f, request, member
}

func createMemberFeeActor(t *testing.T, f admissionFixture, email, role string) identity.Session {
	t.Helper()
	memberID := kernel.NewID()
	if _, err := f.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at)
	 SELECT $1,$2,password_hash,$3 FROM merchant_users WHERE id=$4`, memberID, email, f.now(), f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,$3)`, f.wid, memberID, role); err != nil {
		t.Fatal(err)
	}
	member, _, err := f.auth.Login(context.Background(), identity.Merchant, email, "input-admission-fixture-only", "", "member-monthly-fee")
	if err != nil {
		t.Fatal(err)
	}
	return member
}

func setMemberFeeTestLimits(ctx context.Context, f admissionFixture, member string, limit int64) error {
	var revision string
	if err := f.db.QueryRowContext(ctx, `SELECT revision::text FROM workspace_memberships WHERE workspace_id=$1 AND user_id=$2`, f.wid, member).Scan(&revision); err != nil {
		return err
	}
	if err := f.auth.Reauthenticate(ctx, f.session, "input-admission-fixture-only", ""); err != nil {
		return err
	}
	settings, err := NewMemberFeeSettings(f.transactions, f.now)
	if err != nil {
		return err
	}
	_, err = settings.Update(ctx, f.session, billing.MemberFeeLimitCommand{
		WorkspaceID: f.wid, UserID: member, ActionID: kernel.NewID(), ExpectedMemberRevision: revision,
		Single: &limit, Monthly: &limit, Reason: "合成费用授权测试",
	})
	return err
}
