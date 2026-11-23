package assets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"dianying.local/backend/internal/identity"
	"encoding/hex"
	"errors"
	"testing"
	"time"
)

func TestRetryPortPreservesOwnerMetadataAndAtomicAudit(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	raw := []byte("invalid image")
	hash := sha256.Sum256(raw)
	upload, err := f.s.Create(ctx, f.session, f.wid, Input{Name: "bad.png", ContentType: "image/png", ByteSize: int64(len(raw)), SHA256: hex.EncodeToString(hash[:]), RightsBasis: "synthetic"}, "retry-ports")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Put(ctx, f.session, f.wid, upload.ID, bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
	if got, err := f.s.Complete(ctx, f.session, f.wid, upload.ID); err != nil || got.State != "rejected" {
		t.Fatalf("rejection: %+v %v", got, err)
	}
	folder, err := f.s.CreateFolder(ctx, f.session, f.wid, "待处理", "retry-folder")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Organize(ctx, f.session, f.wid, upload.ID, 0, folder.ID, []string{}); err != nil {
		t.Fatal(err)
	}
	memberID := identity.NewID()
	if _, err := f.db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) SELECT $1,'retry-member@example.test',password_hash,email_verified_at FROM merchant_users WHERE id=$2`, memberID, f.session.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO workspace_memberships(workspace_id,user_id,role) VALUES($1,$2,'member')`, f.wid, memberID); err != nil {
		t.Fatal(err)
	}
	member, _, err := f.auth.Login(ctx, identity.Merchant, "retry-member@example.test", "local-upload-fixture-only", "", "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.RetryRejected(ctx, member, f.wid, upload.ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("other member retried upload: %v", err)
	}
	assertRejected := func() {
		t.Helper()
		var uploadState, versionState string
		var audits int
		if err := f.db.QueryRow(`SELECT u.state,v.state,(SELECT count(*) FROM identity_audit WHERE action='asset_retry_requested' AND target_id=u.id) FROM upload_sessions u JOIN file_versions v ON v.id=u.version_id WHERE u.id=$1`, upload.ID).Scan(&uploadState, &versionState, &audits); err != nil || uploadState != "rejected" || versionState != "rejected" || audits != 0 {
			t.Fatalf("retry did not roll back: %s %s %d %v", uploadState, versionState, audits, err)
		}
	}
	assertRejected()
	if _, err := f.db.Exec(`CREATE FUNCTION reject_retry_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action='asset_retry_requested' THEN RAISE EXCEPTION 'retry audit failed'; END IF; RETURN NEW; END $$; CREATE TRIGGER reject_retry_audit BEFORE INSERT ON identity_audit FOR EACH ROW EXECUTE FUNCTION reject_retry_audit()`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.RetryRejected(ctx, f.session, f.wid, upload.ID); err == nil {
		t.Fatal("audit failure accepted")
	}
	assertRejected()
	if _, err := f.db.Exec(`DROP TRIGGER reject_retry_audit ON identity_audit`); err != nil {
		t.Fatal(err)
	}
	got, err := f.s.RetryRejected(ctx, f.session, f.wid, upload.ID)
	if err != nil || got.ID != upload.ID || got.VersionID != upload.VersionID || got.State != "uploaded" || got.OrganizationRevision != "1" || got.FolderID == nil || *got.FolderID != folder.ID {
		t.Fatalf("retry lost identity or metadata: %+v %v", got, err)
	}
}

func TestRetryPortRechecksSessionAfterWorkspaceLockWait(t *testing.T) {
	f := fixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	raw := []byte("invalid image")
	hash := sha256.Sum256(raw)
	upload, err := f.s.Create(ctx, f.session, f.wid, Input{Name: "bad.png", ContentType: "image/png", ByteSize: int64(len(raw)), SHA256: hex.EncodeToString(hash[:]), RightsBasis: "synthetic"}, "retry-wait")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Put(ctx, f.session, f.wid, upload.ID, bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
	if got, err := f.s.Complete(ctx, f.session, f.wid, upload.ID); err != nil || got.State != "rejected" {
		t.Fatalf("initial rejection: %+v %v", got, err)
	}
	lock, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	if _, err := lock.ExecContext(ctx, `SELECT id FROM workspaces WHERE id=$1 FOR UPDATE`, f.wid); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { _, err := f.s.RetryRejected(ctx, f.session, f.wid, upload.ID); done <- err }()
	waiting := false
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		if err := f.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity a JOIN pg_locks l ON l.pid=a.pid WHERE a.wait_event_type='Lock' AND l.relation='workspaces'::regclass AND a.pid<>pg_backend_pid())`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !waiting {
		t.Fatal("retry did not wait for workspace lock")
	}
	if err := f.auth.Logout(ctx, identity.Merchant, f.raw); err != nil {
		t.Fatal(err)
	}
	if err := lock.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("revoked retry accepted: %v", err)
	}
	var state, versionState string
	var audits int
	if err := f.db.QueryRowContext(ctx, `SELECT u.state,v.state,(SELECT count(*) FROM identity_audit WHERE action='asset_retry_requested' AND target_id=u.id) FROM upload_sessions u JOIN file_versions v ON v.id=u.version_id WHERE u.id=$1`, upload.ID).Scan(&state, &versionState, &audits); err != nil || state != "rejected" || versionState != "rejected" || audits != 0 {
		t.Fatalf("revoked retry changed facts: %s %s %d %v", state, versionState, audits, err)
	}
}
