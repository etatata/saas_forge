package apiserver

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring/permissions"
	monitoringreadmodel "dianying.local/backend/internal/monitoring/readmodel"
	"dianying.local/backend/internal/testutil"
	"github.com/pquerna/otp/totp"
)

func TestAIEvidenceAdminReadRechecksRealSessionAndIndependentPermissions(t *testing.T) {
	ctx := context.Background()
	db := testutil.MigratedDatabase(t)
	now := time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)
	auth, err := identity.New(identityinfra.Configure(db, identity.Config{AllowedPermissions: permissions.All(), Key: []byte(strings.Repeat("E", 32)), OperatorRef: "test:evidence",
		MerchantOrigin: "https://merchant.test", AdminOrigin: "https://admin.test", Now: func() time.Time { return now }}))
	if err != nil {
		t.Fatal(err)
	}
	password := "synthetic-evidence-test-passphrase"
	enrollment, err := auth.ProvisionAdmin(ctx, "evidence@example.test", password, permissions.All())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE admin_users SET email_verified_at=$1 WHERE id=$2`, now, enrollment.UserID); err != nil {
		t.Fatal(err)
	}
	enrollmentURL, err := url.Parse(enrollment.URI)
	if err != nil {
		t.Fatal("invalid synthetic enrollment URI")
	}
	code, err := totp.GenerateCode(enrollmentURL.Query().Get("secret"), now)
	if err != nil {
		t.Fatal("synthetic MFA generation failed")
	}
	session, _, err := auth.Login(ctx, identity.Admin, "evidence@example.test", password, code, "synthetic-evidence-client")
	if err != nil {
		t.Fatal(err)
	}
	transactions := identityinfra.Transactions{DB: db, Identity: auth}
	service := monitoringreadmodel.AdminCalls(transactions, session, identityinfra.AdminAudit)
	workspaceID, attemptID := kernel.NewID(), kernel.NewID()
	if _, err := service.ListEvidence(ctx, workspaceID, attemptID, 0, 20); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatal("authorized read did not reach resource lookup", err)
	}
	if _, err := db.Exec(`UPDATE admin_users SET permissions='["video_task.read","ai_payload.read","cost.read","task_monitor.export"]'::jsonb WHERE id=$1`, session.UserID); err != nil {
		t.Fatal(err)
	}
	page, err := service.ListEvidence(ctx, workspaceID, attemptID, 0, 20)
	if !errors.Is(err, kernel.ErrForbidden) || len(page.Items) != 0 {
		t.Fatal("task/body/cost/export permissions granted call metadata or stale session survived revocation", err)
	}
	session.IdentityDomain = identity.Merchant
	if _, err := monitoringreadmodel.AdminCalls(transactions, session, identityinfra.AdminAudit).ListEvidence(ctx, workspaceID, attemptID, 0, 20); !errors.Is(err, kernel.ErrForbidden) {
		t.Fatal("merchant identity acquired diagnostics", err)
	}
}
