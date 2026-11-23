package application

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	"github.com/pquerna/otp/totp"
)

func TestAdminDAGRecoveryRefusesExpiredWindowBeforeSweep(t *testing.T) {
	f, graph := failedStoryboardDAGFixture(t, true)
	openRecoveryWaitAt(t, f, graph.Scope.TaskID, 0)
	ctx := context.Background()
	const readPermission = "video_task.read"
	const email = "dag-recovery-expiry@example.test"
	const password = "synthetic-recovery-expiry-only"
	permissions := []string{identity.PermissionMerchantManage, readPermission}
	auth, err := identity.New(identityinfra.Configure(f.db, identity.Config{
		AllowedPermissions: permissions, Key: []byte(strings.Repeat("I", 32)), OperatorRef: "test:recovery",
		MerchantOrigin: f.auth.Origin(identity.Merchant), AdminOrigin: f.auth.Origin(identity.Admin), Now: f.now,
	}))
	if err != nil {
		t.Fatal(err)
	}
	account, err := auth.ProvisionAdmin(ctx, email, password, permissions)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec("UPDATE admin_users SET email_verified_at=$1 WHERE id=$2", f.now(), account.UserID); err != nil {
		t.Fatal(err)
	}
	uri, err := url.Parse(account.URI)
	if err != nil {
		t.Fatal("invalid synthetic enrollment")
	}
	code, err := totp.GenerateCode(uri.Query().Get("secret"), f.now())
	if err != nil {
		t.Fatal("invalid synthetic TOTP")
	}
	session, _, err := auth.Login(ctx, identity.Admin, email, password, code, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	recovery := NewAdminDAGRecovery(identityinfra.Transactions{DB: f.db, Identity: auth}, f.dagRecovery(), readPermission)
	target := DAGRecoveryTarget{WorkspaceID: f.wid, ProjectID: f.project, TaskID: graph.Scope.TaskID}
	offer, err := recovery.Read(ctx, session, target)
	if err != nil || offer != nil {
		t.Fatalf("expired window was offered: %+v %v", offer, err)
	}
	in := DAGRecoveryInput{GraphID: graph.ID, SourceCycle: graph.CurrentCycle, ActionID: kernel.NewID()}
	if _, err := recovery.Recover(ctx, session, target, in); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("expired window was accepted", err)
	}
	var count int
	if err := f.db.QueryRow("SELECT count(*) FROM workflow_dag_recoveries WHERE graph_id=$1", graph.ID).Scan(&count); err != nil || count != 0 {
		t.Fatal("expired recovery created a receipt", count, err)
	}
}
