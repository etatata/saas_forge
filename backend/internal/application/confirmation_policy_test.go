package application

import (
	"context"
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"errors"
	"strings"
	"testing"
)

func TestConfirmationPolicyRejectionsKeepTaskAndFinancialState(t *testing.T) {
	for _, scenario := range []string{"restricted", "license", "membership_removed"} {
		t.Run(scenario, func(t *testing.T) {
			f, req, admitted, _ := confirmationFixture(t)
			ctx := context.Background()
			if err := f.service.billing.Grant(ctx, f.session, f.wid, "policy-grant", 100); err != nil {
				t.Fatal(err)
			}
			reason := "WORKSPACE_RESTRICTED"
			switch scenario {
			case "restricted":
				if _, err := f.db.Exec(`UPDATE workspaces SET restricted_at=$1,restriction_reason='synthetic restriction',restricted_by=(SELECT id FROM admin_users ORDER BY id LIMIT 1) WHERE id=$2`, f.now(), f.wid); err != nil {
					t.Fatal(err)
				}
			case "license":
				reason = "LICENSE_BLOCKED"
				// A missing/unconfirmed legacy dependency must fail closed before execution.
				if _, err := f.db.Exec(`INSERT INTO project_license_requirements(workspace_id,project_id,subject_type,subject_id,purpose,region,created_by,created_at) VALUES($1,$2,'file',$3,'marketing','CN',$4,$5)`, f.wid, f.project, kernel.NewID(), f.session.UserID, f.now()); err != nil {
					t.Fatal(err)
				}
			case "membership_removed":
				uid := kernel.NewID()
				if _, err := f.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) SELECT $1,'removed-member@example.test',password_hash,$2 FROM merchant_users WHERE id=$3`, uid, f.now(), f.session.UserID); err != nil {
					t.Fatal(err)
				}
				if _, err := f.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'member')`, f.wid, uid); err != nil {
					t.Fatal(err)
				}
				if err := setMemberFeeTestLimits(ctx, f, uid, 0); err != nil {
					t.Fatal(err)
				}
				session, _, err := f.auth.Login(ctx, identity.Merchant, "removed-member@example.test", "input-admission-fixture-only", "", "removed-member")
				if err != nil {
					t.Fatal(err)
				}
				f.session = session
				f.service.transactions = &rejectionHookOwner{parent: f.transactions, beforeSecond: func() error {
					_, err := f.db.Exec(`DELETE FROM workspace_memberships WHERE workspace_id=$1 AND user_id=$2`, f.wid, uid)
					return err
				}}
			}
			err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "policy-denial")
			switch scenario {
			case "restricted":
				if !errors.Is(err, identity.ErrWorkspaceRestricted) {
					t.Fatal(err)
				}
			case "license":
				if !errors.Is(err, assets.ErrLicenseCheckRequired) {
					t.Fatal(err)
				}
			case "membership_removed":
				if !errors.Is(err, kernel.ErrNotFound) {
					t.Fatalf("removed member recorded rejection: %v", err)
				}
			}
			var status string
			var rejected, reservations, runs int
			if err := f.db.QueryRow(`SELECT status,(SELECT count(*) FROM creation_task_events WHERE kind='confirmation_rejected'),(SELECT count(*) FROM billing_reservations),(SELECT count(*) FROM workflow_runs) FROM creation_video_tasks WHERE id=$1`, admitted.VideoTaskID).Scan(&status, &rejected, &reservations, &runs); err != nil {
				t.Fatal(err)
			}
			want := 1
			if scenario == "membership_removed" {
				want = 0
			}
			if status != "awaiting_confirmation" || rejected != want || reservations != 0 || runs != 0 {
				t.Fatalf("denial changed business state: %s/%d/%d/%d", status, rejected, reservations, runs)
			}
			if scenario != "membership_removed" {
				if err := f.service.ConfirmQuoteAndSubmit(ctx, f.session, f.wid, f.project, req.ID, "policy-denial"); err == nil {
					t.Fatal("denial retry confirmed")
				}
				var storedReason, payload string
				var privateShape bool
				if err := f.db.QueryRow(`SELECT reason_code,to_jsonb(e)::text,(run_id IS NULL AND action_digest ~ '^[0-9a-f]{64}$') FROM creation_task_events e WHERE kind='confirmation_rejected'`).Scan(&storedReason, &payload, &privateShape); err != nil || storedReason != reason || !privateShape {
					t.Fatal("rejection metadata wrong or duplicated", err)
				}
				for _, value := range []string{"policy-denial", f.session.Email, "合成报价输入", "input-admission-fixture-only"} {
					if strings.Contains(payload, value) {
						t.Fatal("event stored raw request or account content")
					}
				}
			}
		})
	}
}
