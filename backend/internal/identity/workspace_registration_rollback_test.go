package identity

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestWorkspaceInvitationFailuresRollbackAllRegistrationFacts(t *testing.T) {
	for _, operation := range []string{"accept", "register"} {
		for _, failure := range []string{"audit", "receipt"} {
			t.Run(operation+"/"+failure, func(t *testing.T) {
				s, owner, w, _ := teamOwner(t)
				db := fixtureDB(t, s)
				ctx := context.Background()
				email := "atomic-invite@example.test"
				var recipient Session
				if operation == "accept" {
					recipient = teamActor(t, s, email)
				}
				mail := &captureSender{}
				s.cfg.Sender = mail
				if _, err := s.IssueWorkspaceInvite(ctx, owner, w.ID, email, "member", "atomic-issue"); err != nil {
					t.Fatal(err)
				}
				if _, err := s.ProcessMailBatch(ctx); err != nil {
					t.Fatal(err)
				}
				token := emailToken(t, mail)
				trigger := `CREATE FUNCTION fail_invitation_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.accepted_at IS NOT NULL THEN RAISE EXCEPTION 'test invitation receipt failed'; END IF; RETURN NEW; END $$; CREATE TRIGGER fail_invitation_commit BEFORE UPDATE ON registration_invitations FOR EACH ROW EXECUTE FUNCTION fail_invitation_commit()`
				if failure == "audit" {
					action := "workspace_invitation_accepted"
					if operation == "register" {
						action = "merchant_registered"
					}
					trigger = `CREATE FUNCTION fail_invitation_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action='` + action + `' THEN RAISE EXCEPTION 'test invitation audit failed'; END IF; RETURN NEW; END $$; CREATE TRIGGER fail_invitation_commit BEFORE INSERT ON identity_audit FOR EACH ROW EXECUTE FUNCTION fail_invitation_commit()`
				}
				if _, err := db.Exec(trigger); err != nil {
					t.Fatal(err)
				}
				snapshot := func() string {
					t.Helper()
					var result string
					// Rate-limit budgets deliberately commit before registration. Only
					// facts owned by the invitation transaction belong in this snapshot.
					if err := db.QueryRow(`SELECT jsonb_build_object(
					 'users',(SELECT jsonb_agg(to_jsonb(u) ORDER BY id) FROM merchant_users u),
					 'spaces',(SELECT jsonb_agg(to_jsonb(w) ORDER BY id) FROM workspaces w),
					 'members',(SELECT jsonb_agg(to_jsonb(m) ORDER BY workspace_id,user_id) FROM workspace_memberships m),
					 'member_versions',(SELECT jsonb_agg(to_jsonb(v) ORDER BY workspace_id,user_id) FROM workspace_membership_versions v),
					 'invitations',(SELECT jsonb_agg(to_jsonb(i) ORDER BY id) FROM registration_invitations i),
					 'eligibility',(SELECT jsonb_agg(to_jsonb(e) ORDER BY id) FROM onboarding_eligibility_events e),
					 'audit',(SELECT jsonb_agg(to_jsonb(a) ORDER BY id) FROM identity_audit a))::text`).Scan(&result); err != nil {
						t.Fatal(err)
					}
					return result
				}
				before := snapshot()
				var err error
				if operation == "accept" {
					_, err = s.AcceptWorkspaceInvite(ctx, recipient, token, "atomic-accept")
				} else {
					_, err = s.RegisterInvited(ctx, email, fixturePassword, token, "atomic-register", "atomic-client")
				}
				var pgerr *pgconn.PgError
				if !errors.As(err, &pgerr) || pgerr.Code != "P0001" || !strings.Contains(pgerr.Message, "test invitation "+failure+" failed") {
					t.Fatalf("did not reach injected %s failure: %v", failure, err)
				}
				if snapshot() != before {
					t.Fatal("invitation failure changed account/default space/membership/revision/receipt/eligibility/audit facts")
				}
				table := "registration_invitations"
				if failure == "audit" {
					table = "identity_audit"
				}
				if _, err := db.Exec("DROP TRIGGER fail_invitation_commit ON " + table + "; DROP FUNCTION fail_invitation_commit()"); err != nil {
					t.Fatal(err)
				}
				if operation == "accept" {
					first, err := s.AcceptWorkspaceInvite(ctx, recipient, token, "atomic-accept")
					if err != nil {
						t.Fatal(err)
					}
					replay, err := s.AcceptWorkspaceInvite(ctx, recipient, token, "atomic-accept")
					if err != nil || first != replay || first.WorkspaceID != w.ID {
						t.Fatal("accept retry lost original receipt", err)
					}
				} else {
					first, err := s.RegisterInvited(ctx, email, fixturePassword, token, "atomic-register", "atomic-client")
					if err != nil {
						t.Fatal(err)
					}
					replay, err := s.RegisterInvited(ctx, email, fixturePassword, token, "atomic-register", "atomic-client")
					if err != nil || first != replay || first.WorkspaceID != w.ID || first.EligibilityEventID == "" {
						t.Fatal("registration retry lost original receipt", err)
					}
				}
			})
		}
	}
}
