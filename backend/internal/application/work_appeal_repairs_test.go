package application

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
)

func TestWorkAppealRepairDelegationPreparesOnceAndSurvivesReplay(t *testing.T) {
	f, _, admin, version, defect := marketingRepairFixture(t)
	ctx := context.Background()
	file := WorkReviewFile{FileID: defect.Input.FileID, FileVersionID: defect.Input.FileVersionID, SHA256: defect.Input.FileSHA256}
	appeal, err := f.service.OpenWorkAppeal(ctx, f.session, f.wid, f.project, version.ID, WorkAppealInput{WorkReviewFile: file, ActionID: identity.NewID(), ReasonCode: "PRODUCT_MISMATCH"})
	if err != nil {
		t.Fatal(err)
	}
	before := marketingRepairFinancialSnapshot(t, f)
	registrar := NewWorkAppealRepairs(f.transactions, f.auth, nil, "synthetic-quality-v1")
	input := WorkAppealRepairInput{AppealID: appeal.ID, QualityEventID: defect.ID, File: file, ActionID: identity.NewID()}
	unrelated, err := f.service.OpenWorkAppeal(ctx, f.session, f.wid, f.project, version.ID, WorkAppealInput{WorkReviewFile: file, ActionID: identity.NewID(), ReasonCode: "PRICE_MISMATCH"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := registrar.Register(ctx, admin, f.wid, version.ID, WorkAppealRepairInput{AppealID: unrelated.ID, QualityEventID: defect.ID, File: file, ActionID: input.ActionID}); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("used a different reason to dispose of the appeal", err)
	}
	bad := input
	bad.File.SHA256 = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if _, err := registrar.Register(ctx, admin, f.wid, version.ID, bad); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("allowed authorization for wrong file", err)
	}
	registered, err := registrar.Register(ctx, admin, f.wid, version.ID, input)
	if err != nil || registered.Status != "registered" || registered.RepairID != "" {
		t.Fatal(registered, err)
	}
	if next, err := registrar.Register(ctx, admin, f.wid, version.ID, input); err != nil || next != registered {
		t.Fatal("registration replay changed receipt", next, err)
	}
	competing := input
	competing.ActionID = identity.NewID()
	if _, err := registrar.Register(ctx, admin, f.wid, version.ID, competing); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("parallel authorization allowed", err)
	}
	var repairs int
	if err := f.db.QueryRow(`SELECT count(*) FROM ops_platform_repair_requests`).Scan(&repairs); err != nil || repairs != 0 {
		t.Fatal("registration prepared repair", repairs, err)
	}
	executor := NewWorkAppealRepairs(f.transactions, f.auth, NewMarketingRepairs(f.transactions, f.service, "synthetic-quality-v1"), "synthetic-quality-v1")
	if _, err := f.db.Exec(`CREATE FUNCTION fail_appeal_repair_receipt() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'SYNTHETIC_RECEIPT_FAILURE'; END $$;
 CREATE TRIGGER fail_appeal_repair_receipt BEFORE INSERT ON ops_work_appeal_repair_receipts
 FOR EACH ROW EXECUTE FUNCTION fail_appeal_repair_receipt()`); err != nil {
		t.Fatal(err)
	}
	if _, err := executor.Execute(ctx, f.wid, registered.ID); err == nil || !strings.Contains(err.Error(), "SYNTHETIC_RECEIPT_FAILURE") {
		t.Fatal("receipt failure did not roll back preparation", err)
	}
	if err := f.db.QueryRow(`SELECT count(*) FROM ops_platform_repair_requests`).Scan(&repairs); err != nil || repairs != 0 {
		t.Fatal("failed receipt left a repair", repairs, err)
	}
	if _, err := f.db.Exec(`DROP TRIGGER fail_appeal_repair_receipt ON ops_work_appeal_repair_receipts`); err != nil {
		t.Fatal(err)
	}
	prepared, err := executor.Execute(ctx, f.wid, registered.ID)
	if err != nil || prepared.Status != "prepared" || prepared.RepairID == "" {
		t.Fatal(prepared, err)
	}
	if replay, err := executor.Execute(ctx, f.wid, registered.ID); err != nil || replay != prepared {
		t.Fatal("execution replay changed receipt", replay, err)
	}
	if got, err := registrar.Read(ctx, admin, f.wid, version.ID, registered.ID); err != nil || got != prepared {
		t.Fatal("disposition is not observable", got, err)
	}
	if after := marketingRepairFinancialSnapshot(t, f); !reflect.DeepEqual(before, after) {
		t.Fatal("responsibility changed Credits or native budget", before, after)
	}
}

func TestWorkAppealRepairDelegationTerminatesInvalidAuthority(t *testing.T) {
	for _, tc := range []struct{ cause, want string }{{"operator revoked", "rejected"}, {"workspace restricted", "rejected"}, {"deadline reached before commit", "expired"}} {
		t.Run(tc.cause, func(t *testing.T) {
			f, _, admin, version, defect := marketingRepairFixture(t)
			ctx := context.Background()
			file := WorkReviewFile{FileID: defect.Input.FileID, FileVersionID: defect.Input.FileVersionID, SHA256: defect.Input.FileSHA256}
			appeal, err := f.service.OpenWorkAppeal(ctx, f.session, f.wid, f.project, version.ID, WorkAppealInput{WorkReviewFile: file, ActionID: identity.NewID(), ReasonCode: "PRODUCT_MISMATCH"})
			if err != nil {
				t.Fatal(err)
			}
			registrar := NewWorkAppealRepairs(f.transactions, f.auth, nil, "synthetic-quality-v1")
			registered, err := registrar.Register(ctx, admin, f.wid, version.ID, WorkAppealRepairInput{
				AppealID: appeal.ID, QualityEventID: defect.ID, File: file, ActionID: identity.NewID(),
			})
			if err != nil {
				t.Fatal(err)
			}
			auth := f.auth
			switch tc.cause {
			case "operator revoked":
				if _, err := f.db.Exec(`UPDATE admin_users SET permissions='[]',security_version=security_version+1 WHERE id=$1`, admin.UserID); err != nil {
					t.Fatal(err)
				}
			case "workspace restricted":
				if _, err := f.db.Exec(`UPDATE workspaces SET restricted_at=$1,restriction_reason='synthetic restriction',restricted_by=$2 WHERE id=$3`, f.now(), admin.UserID, f.wid); err != nil {
					t.Fatal(err)
				}
			case "deadline reached before commit":
				check := 0
				clock := func() time.Time {
					check++
					if check <= 2 {
						return f.now()
					}
					return registered.AuthorizedUntil
				}
				auth, err = identity.New(identityinfra.Configure(f.db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("I", 32)), OperatorRef: "test:expired-work-appeal", MerchantOrigin: "http://localhost:4300", AdminOrigin: "http://localhost:4301", Now: clock}))
				if err != nil {
					t.Fatal(err)
				}
			}
			executor := NewWorkAppealRepairs(f.transactions, auth, NewMarketingRepairs(f.transactions, f.service, "synthetic-quality-v1"), "synthetic-quality-v1")
			got, err := executor.Execute(ctx, f.wid, registered.ID)
			if err != nil || got.Status != tc.want || got.RepairID != "" {
				t.Fatal(got, err)
			}
			if replay, err := executor.Execute(ctx, f.wid, registered.ID); err != nil || replay != got {
				t.Fatal("terminal disposition changed on replay", replay, err)
			}
			var repairs int
			if err := f.db.QueryRow(`SELECT count(*) FROM ops_platform_repair_requests`).Scan(&repairs); err != nil || repairs != 0 {
				t.Fatal("invalid authorization prepared a repair", repairs, err)
			}
		})
	}
}
