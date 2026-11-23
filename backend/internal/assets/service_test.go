package assets

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dianying.local/backend/internal/assets/facts"

	assetmerchant "dianying.local/backend/internal/assets/store/merchant"

	"dianying.local/backend/internal/accesspolicy"
	"dianying.local/backend/internal/catalog"
	catalogstore "dianying.local/backend/internal/catalog/store"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/database"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/testutil"
	"golang.org/x/crypto/bcrypt"
)

// Decoder integration is tested separately with the actual isolated Docker adapter.
// This real PNG decoder keeps transaction tests independent of Docker scheduling.
type fixtureValidator struct{}

func (fixtureValidator) Validate(_ context.Context, path, mime string) (Media, error) {
	f, e := os.Open(path)
	if e != nil {
		return Media{}, e
	}
	defer f.Close()
	if mime == "audio/wav" {
		header := make([]byte, 4)
		if _, e := io.ReadFull(f, header); e != nil || string(header) != "RIFF" {
			return Media{}, ErrMediaInvalid
		}
		return Media{Kind: "audio", ContentType: "audio/wav", DurationSeconds: 1, Streams: 1}, nil
	}
	img, e := png.Decode(f)
	if e != nil || mime != "image/png" {
		return Media{}, ErrMediaInvalid
	}
	return Media{Kind: "image", ContentType: "image/png", Width: img.Bounds().Dx(), Height: img.Bounds().Dy(), Streams: 1}, nil
}

type uploadFixture struct {
	creation     *creation.Service
	catalog      *catalog.Service
	s            *Service
	auth         *identity.Service
	transactions identityinfra.Transactions
	db           *sql.DB
	session      identity.Session
	wid          string
	clock        *atomic.Int64
	raw          string
}

func fixture(t *testing.T, sources ...fs.FS) uploadFixture {
	t.Helper()
	ctx := context.Background()
	if len(sources) > 1 {
		t.Fatal("one migration source expected")
	}
	var db *sql.DB
	if len(sources) == 0 {
		db = testutil.MigratedDatabase(t)
	} else {
		db = testutil.Database(t)
		if e := database.Migrate(ctx, db, sources[0]); e != nil {
			t.Fatal(e)
		}
	}
	clock := &atomic.Int64{}
	clock.Store(time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC).Unix())
	now := func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	auth, e := identity.New(identityinfra.Configure(db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("K", 32)), MerchantOrigin: "http://localhost:4300", AdminOrigin: "http://localhost:4301", Now: now}))
	if e != nil {
		t.Fatal(e)
	}
	transactions := identityinfra.Transactions{DB: db, Identity: auth}

	hash, e := bcrypt.GenerateFromPassword([]byte("local-upload-fixture-only"), 12)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec("INSERT INTO merchant_users(id,email,password_hash,email_verified_at) VALUES($1,'upload@example.test',$2,$3)", identity.NewID(), string(hash), now()); e != nil {
		t.Fatal(e)
	}
	session, raw, e := auth.Login(ctx, identity.Merchant, "upload@example.test", "local-upload-fixture-only", "", "fixture")
	if e != nil {
		t.Fatal(e)
	}
	w, e := auth.WorkspaceService(session).EnsureWorkspace(ctx, kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
	if e != nil {
		t.Fatal(e)
	}
	store, e := NewLocalStore(filepath.Join(t.TempDir(), "assets"))
	if e != nil {
		t.Fatal(e)
	}
	creative := creationstore.NewService(transactions, now)
	catalogService, err := catalogstore.NewService(transactions, catalog.Config{Now: now})
	if err != nil {
		t.Fatal(err)
	}
	return uploadFixture{s: New(assetConfig(auth, transactions, creative), store, fixtureValidator{}, now), auth: auth, transactions: transactions, db: db, session: session, wid: w.ID, clock: clock, raw: raw, creation: creative, catalog: catalogService}
}
func pngInput(t *testing.T) ([]byte, Input) {
	t.Helper()
	var buf bytes.Buffer
	if e := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 32, 16))); e != nil {
		t.Fatal(e)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, Input{Name: "测试.png", ContentType: "image/png", ByteSize: int64(len(raw)), SHA256: hex.EncodeToString(sum[:]), RightsBasis: "synthetic"}
}
func (tfx uploadFixture) create(t *testing.T) (Upload, []byte) {
	t.Helper()
	raw, input := pngInput(t)
	u, e := tfx.s.Create(context.Background(), tfx.session, tfx.wid, input, "intent")
	if e != nil {
		t.Fatal("upload session unavailable", e)
	}
	return u, raw
}
func TestUploadCompletionPublishesOneImmutableVersion(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	u, raw := f.create(t)
	_, input := pngInput(t)
	again, e := f.s.Create(ctx, f.session, f.wid, input, "intent")
	if e != nil || again.ID != u.ID {
		t.Fatal("lost create response duplicated intent", e)
	}
	input.Name = "different.png"
	if _, e = f.s.Create(ctx, f.session, f.wid, input, "intent"); !errors.Is(e, identity.ErrConflict) {
		t.Fatal("same key accepted changed input", e)
	}
	if _, e = f.s.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader(raw)); e != nil {
		t.Fatal(e)
	}
	ready, e := f.s.Complete(ctx, f.session, f.wid, u.ID)
	if e != nil || ready.State != "ready" || ready.UsableForGeneration || ready.SHA256 == nil || ready.Media == nil || ready.Media.Width != 32 {
		t.Fatal("validation did not publish fixed development version", ready, e)
	}
	replay, e := f.s.Complete(ctx, f.session, f.wid, u.ID)
	a, _ := json.Marshal(ready)
	b, _ := json.Marshal(replay)
	if e != nil || !bytes.Equal(a, b) {
		t.Fatal("completion replay changed receipt", string(a), string(b), e)
	}
	var versions, replicas int
	if e = f.db.QueryRow("SELECT count(*) FROM file_versions WHERE workspace_id=$1", f.wid).Scan(&versions); e != nil {
		t.Fatal(e)
	}
	if e = f.db.QueryRow("SELECT count(*) FROM file_replicas WHERE workspace_id=$1 AND state='ready'", f.wid).Scan(&replicas); e != nil || versions != 1 || replicas != 1 {
		t.Fatal("completion duplicated version or replica", versions, replicas, e)
	}
	if _, e = f.s.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader(raw)); !errors.Is(e, identity.ErrConflict) {
		t.Fatal("closed staging endpoint remained writable", e)
	}
}

func TestPurposeSelectionRejectsUnreadyAsset(t *testing.T) {
	f := fixture(t)
	u, _ := f.create(t)
	if err := f.s.SelectPurpose(context.Background(), f.session, f.wid, u.ID, "marketing"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("unready asset accepted for purpose selection: %v", err)
	}
}

func TestRejectedUploadCanRetryWithoutChangingUploadIdentity(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	bad := []byte("<svg onload='invalid'/>")
	sum := sha256.Sum256(bad)
	u, err := f.s.Create(ctx, f.session, f.wid, Input{Name: "bad.png", ContentType: "image/png", ByteSize: int64(len(bad)), SHA256: hex.EncodeToString(sum[:]), RightsBasis: "synthetic"}, "retry-input")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader(bad)); err != nil {
		t.Fatal(err)
	}
	if got, err := f.s.Complete(ctx, f.session, f.wid, u.ID); err != nil || got.State != "rejected" {
		t.Fatalf("invalid media was not rejected: %v", err)
	}
	retried, err := f.s.RetryRejected(ctx, f.session, f.wid, u.ID)
	if err != nil || retried.ID != u.ID || retried.State != "uploaded" {
		t.Fatalf("retry did not preserve upload identity: %#v %v", retried, err)
	}
	again, err := f.s.Complete(ctx, f.session, f.wid, u.ID)
	if err != nil || again.State != "rejected" || again.ID != u.ID {
		t.Fatalf("retry did not preserve rejected session: %#v %v", again, err)
	}
}

func TestAssetListFiltersByTagAndRetainsProcessingFailureStates(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	u, raw := f.create(t)
	if _, err := f.s.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.Complete(ctx, f.session, f.wid, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.s.AddTag(ctx, f.session, f.wid, u.ID, "catalog"); err != nil {
		t.Fatal(err)
	}
	_, input := pngInput(t)
	pending, err := f.s.Create(ctx, f.session, f.wid, input, "intent-2")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.AddTag(ctx, f.session, f.wid, pending.ID, "catalog"); err != nil {
		t.Fatal(err)
	}
	items, err := f.s.List(ctx, f.session, f.wid, AssetFilter{Tag: "catalog"})
	if err != nil || len(items) != 2 {
		t.Fatalf("tag filter dropped processing item: %d %v", len(items), err)
	}
	ready, err := f.s.List(ctx, f.session, f.wid, AssetFilter{Tag: "catalog", State: "ready"})
	if err != nil || len(ready) != 1 || ready[0].State != "ready" {
		t.Fatalf("state filter returned wrong items: %#v %v", ready, err)
	}
}

func TestUploadRejectsWrongBytesAndDoesNotBecomeReady(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	u, raw := f.create(t)
	if _, e := f.s.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader([]byte("wrong"))); !errors.Is(e, identity.ErrInvalid) {
		t.Fatal("wrong digest or size accepted", e)
	}
	got, e := f.s.Get(ctx, f.session, f.wid, u.ID)
	if e != nil || got.State != "awaiting_upload" {
		t.Fatal("failed body changed session", got, e)
	}
	bad := []byte("<svg onload='alert(1)'></svg>")
	sum := sha256.Sum256(bad)
	input := Input{Name: "disguised.png", ContentType: "image/png", ByteSize: int64(len(bad)), SHA256: hex.EncodeToString(sum[:]), RightsBasis: "synthetic"}
	other, e := f.s.Create(ctx, f.session, f.wid, input, "bad")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.Put(ctx, f.session, f.wid, other.ID, bytes.NewReader(bad)); e != nil {
		t.Fatal(e)
	}
	rejected, e := f.s.Complete(ctx, f.session, f.wid, other.ID)
	if e != nil || rejected.State != "rejected" || rejected.FailureCode == nil {
		t.Fatal("malformed media reached ready", rejected, e)
	}
	f.clock.Add(31 * 60)
	if _, e = f.s.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader(raw)); !errors.Is(e, identity.ErrConflict) {
		t.Fatal("expired session accepted content", e)
	}
}
func TestUploadScopeAndCurrentMemberAreRechecked(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	u, raw := f.create(t)
	other, e := f.auth.WorkspaceService(f.session).CreateWorkspace(ctx, kernel.Actor{Domain: f.session.IdentityDomain, UserID: f.session.UserID}, "other", "other-space")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.Get(ctx, f.session, other.WorkspaceID, u.ID); !errors.Is(e, identity.ErrNotFound) {
		t.Fatal("session lookup crossed workspace", e)
	}
	if _, e = f.s.Put(ctx, identity.Session{UserID: f.session.UserID, IdentityDomain: identity.Admin}, f.wid, u.ID, bytes.NewReader(raw)); !errors.Is(e, identity.ErrForbidden) {
		t.Fatal("admin domain used upload session", e)
	}
	if _, e = f.db.Exec("UPDATE merchant_users SET default_workspace_id=NULL WHERE id=$1", f.session.UserID); e != nil {
		t.Fatal(e)
	}
	if _, e = f.db.Exec("DELETE FROM workspace_memberships WHERE workspace_id=$1 AND user_id=$2", f.wid, f.session.UserID); e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.Get(ctx, f.session, f.wid, u.ID); !errors.Is(e, identity.ErrNotFound) {
		t.Fatal("removed actor read upload", e)
	}
}

type blockingValidator struct {
	first   atomic.Bool
	entered chan struct{}
	release chan struct{}
}

func (v *blockingValidator) Validate(ctx context.Context, path, mime string) (Media, error) {
	if !v.first.Swap(true) {
		close(v.entered)
		<-v.release
	}
	return (fixtureValidator{}).Validate(ctx, path, mime)
}
func TestUploadLeaseFencesLateCompletionAndFreezesBeforeValidation(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	u, raw := f.create(t)
	if _, e := f.s.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader(raw)); e != nil {
		t.Fatal(e)
	}
	v := &blockingValidator{entered: make(chan struct{}), release: make(chan struct{})}
	f.s.validator = v
	var oldErr error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _, oldErr = f.s.Complete(ctx, f.session, f.wid, u.ID) }()
	<-v.entered
	if _, e := f.s.Complete(ctx, f.session, f.wid, u.ID); !errors.Is(e, identity.ErrConflict) {
		t.Fatal("active validation was duplicated", e)
	}
	f.clock.Add(91)
	ready, e := f.s.Complete(ctx, f.session, f.wid, u.ID)
	if e != nil || ready.State != "ready" {
		t.Fatal("expired validation could not recover", ready, e)
	}
	close(v.release)
	wg.Wait()
	if !errors.Is(oldErr, identity.ErrConflict) {
		t.Fatal("late validator published after losing lease", oldErr)
	}
	var key string
	if e = f.db.QueryRow("SELECT staging_key FROM upload_sessions WHERE id=$1", u.ID).Scan(&key); e != nil {
		t.Fatal(e)
	}
	path, e := f.s.store.Path(key)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, []byte("rewritten staging"), 0600); e != nil {
		t.Fatal(e)
	}
	var finalKey string
	if e = f.db.QueryRow("SELECT storage_key FROM file_replicas WHERE version_id=$1", u.VersionID).Scan(&finalKey); e != nil {
		t.Fatal(e)
	}
	path, e = f.s.store.Path(finalKey)
	if e != nil {
		t.Fatal(e)
	}
	data, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(data, raw) {
		t.Fatal("published final bytes changed with staging", e)
	}
}
func TestUploadAuditFailureCanRecoverWithoutDuplicatingVersion(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	u, raw := f.create(t)
	if _, e := f.s.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader(raw)); e != nil {
		t.Fatal(e)
	}
	if _, e := f.db.Exec("ALTER TABLE identity_audit ADD CONSTRAINT fixture_asset_audit_failure CHECK(action<>'asset_validated')"); e != nil {
		t.Fatal(e)
	}
	if _, e := f.s.Complete(ctx, f.session, f.wid, u.ID); e == nil {
		t.Fatal("publication ignored failed audit")
	}
	var state string
	if e := f.db.QueryRow("SELECT state FROM file_versions WHERE id=$1", u.VersionID).Scan(&state); e != nil || state == "ready" {
		t.Fatal("failed audit left ready version", state, e)
	}
	if _, e := f.db.Exec("ALTER TABLE identity_audit DROP CONSTRAINT fixture_asset_audit_failure"); e != nil {
		t.Fatal(e)
	}
	f.clock.Add(91)
	got, e := f.s.Complete(ctx, f.session, f.wid, u.ID)
	if e != nil || got.State != "ready" {
		t.Fatal("retry after rollback could not recover", got, e)
	}
}
func TestPublishedFileMetadataCannotBeChangedOrReboundAcrossWorkspaces(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	u, raw := f.create(t)
	if _, e := f.s.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader(raw)); e != nil {
		t.Fatal(e)
	}
	if _, e := f.s.Complete(ctx, f.session, f.wid, u.ID); e != nil {
		t.Fatal(e)
	}
	if _, e := f.db.Exec("UPDATE file_versions SET sha256=repeat('0',64) WHERE id=$1", u.VersionID); e == nil {
		t.Fatal("ready version metadata was mutable")
	}
	if _, e := f.db.Exec("UPDATE file_replicas SET storage_key=$1 WHERE version_id=$2", identity.NewID(), u.VersionID); e == nil {
		t.Fatal("ready replica could be rebound to another object")
	}
	other, e := f.auth.WorkspaceService(f.session).CreateWorkspace(ctx, kernel.Actor{Domain: f.session.IdentityDomain, UserID: f.session.UserID}, "other", "other")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.db.Exec("INSERT INTO file_versions(id,workspace_id,file_id,state,policy_version,created_at) VALUES($1,$2,$3,'pending','dev-media-v1',now())", identity.NewID(), other.WorkspaceID, u.FileID); e == nil {
		t.Fatal("file version crossed workspace foreign key")
	}
}
func TestUploadRevocationDuringValidationPreventsPublication(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	u, raw := f.create(t)
	if _, e := f.s.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader(raw)); e != nil {
		t.Fatal(e)
	}
	v := &blockingValidator{entered: make(chan struct{}), release: make(chan struct{})}
	f.s.validator = v
	done := make(chan error, 1)
	go func() { _, e := f.s.Complete(ctx, f.session, f.wid, u.ID); done <- e }()
	<-v.entered
	if _, e := f.db.Exec("UPDATE merchant_users SET default_workspace_id=NULL WHERE id=$1", f.session.UserID); e != nil {
		t.Fatal(e)
	}
	if _, e := f.db.Exec("DELETE FROM workspace_memberships WHERE workspace_id=$1 AND user_id=$2", f.wid, f.session.UserID); e != nil {
		t.Fatal(e)
	}
	close(v.release)
	if e := <-done; !errors.Is(e, identity.ErrNotFound) {
		t.Fatal("revoked member published validation", e)
	}
	var ready int
	if e := f.db.QueryRow("SELECT count(*) FROM file_versions WHERE state='ready'").Scan(&ready); e != nil || ready != 0 {
		t.Fatal("revocation left a ready version", ready, e)
	}
}
func TestUploadPublicationRechecksSessionAfterWaitingForWorkspaceLock(t *testing.T) {
	for _, mode := range []string{"logout", "expiry"} {
		t.Run(mode, func(t *testing.T) {
			f := fixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			u, raw := f.create(t)
			if _, e := f.s.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader(raw)); e != nil {
				t.Fatal(e)
			}
			v := &blockingValidator{entered: make(chan struct{}), release: make(chan struct{})}
			f.s.validator = v
			done := make(chan error, 1)
			go func() { _, e := f.s.Complete(ctx, f.session, f.wid, u.ID); done <- e }()
			<-v.entered
			lock, e := f.db.BeginTx(ctx, nil)
			if e != nil {
				t.Fatal(e)
			}
			defer lock.Rollback()
			if _, e = lock.ExecContext(ctx, "SELECT id FROM workspaces WHERE id=$1 FOR UPDATE", f.wid); e != nil {
				t.Fatal(e)
			}
			if mode == "expiry" {
				if _, e = f.db.ExecContext(ctx, "UPDATE merchant_sessions SET expires_at=$1 WHERE user_id=$2", time.Unix(f.clock.Load()+1, 0), f.session.UserID); e != nil {
					t.Fatal(e)
				}
			}
			close(v.release)
			waiting := false
			for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
				if e = f.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity a JOIN pg_locks l ON l.pid=a.pid WHERE a.wait_event_type='Lock' AND l.relation='workspaces'::regclass AND a.pid<>pg_backend_pid())`).Scan(&waiting); e != nil {
					t.Fatal(e)
				}
				if waiting {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			if !waiting {
				t.Fatal("publication did not reach workspace lock wait")
			}
			if mode == "logout" {
				if e = f.auth.Logout(ctx, identity.Merchant, f.raw); e != nil {
					t.Fatal(e)
				}
			} else {
				f.clock.Add(2)
			}
			if e = lock.Commit(); e != nil {
				t.Fatal(e)
			}
			if e = <-done; !errors.Is(e, identity.ErrUnauthenticated) {
				t.Fatal("stale session published after lock wait", mode, e)
			}
			var count int
			if e = f.db.QueryRow("SELECT count(*) FROM file_versions WHERE state='ready'").Scan(&count); e != nil || count != 0 {
				t.Fatal("stale session left ready file", count, e)
			}
		})
	}
}

type unavailableValidator struct{}

func (unavailableValidator) Validate(context.Context, string, string) (Media, error) {
	return Media{}, ErrUnavailable
}
func TestChangedStagingDigestIsRejectedBeforePublication(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	u, raw := f.create(t)
	if _, e := f.s.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader(raw)); e != nil {
		t.Fatal(e)
	}
	var key string
	if e := f.db.QueryRow("SELECT staging_key FROM upload_sessions WHERE id=$1", u.ID).Scan(&key); e != nil {
		t.Fatal(e)
	}
	path, e := f.s.store.Path(key)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(path, bytes.Repeat([]byte("x"), len(raw)), 0600); e != nil {
		t.Fatal(e)
	}
	got, e := f.s.Complete(ctx, f.session, f.wid, u.ID)
	if e != nil || got.State != "rejected" || got.FailureCode == nil || *got.FailureCode != "DIGEST_MISMATCH" {
		t.Fatal("changed staging became ready", got, e)
	}
}
func TestUnavailableValidationRemainsRecoverableWithoutFakeReady(t *testing.T) {
	f := fixture(t)
	ctx := context.Background()
	u, raw := f.create(t)
	if _, e := f.s.Put(ctx, f.session, f.wid, u.ID, bytes.NewReader(raw)); e != nil {
		t.Fatal(e)
	}
	f.s.validator = unavailableValidator{}
	if _, e := f.s.Complete(ctx, f.session, f.wid, u.ID); !errors.Is(e, ErrUnavailable) {
		t.Fatal("missing validation was not explicit", e)
	}
	pending, e := f.s.Get(ctx, f.session, f.wid, u.ID)
	if e != nil || pending.State != "uploaded" || pending.FailureCode == nil || *pending.FailureCode != "VALIDATION_UNAVAILABLE" {
		t.Fatal("missing validation looked ready", pending, e)
	}
	f.s.validator = fixtureValidator{}
	ready, e := f.s.Complete(ctx, f.session, f.wid, u.ID)
	if e != nil || ready.State != "ready" || ready.VersionID != u.VersionID {
		t.Fatal("explicit validation retry changed version or failed", ready, e)
	}
}

func assetConfig(auth *identity.Service, transactions assetmerchant.TxRunner, creative *creation.Service) Config {
	if auth == nil {
		return Config{}
	}
	config := assetmerchant.Config(transactions, auth.Origin(identity.Merchant), func(tx *sql.Tx) facts.Projects {
		if creative == nil {
			return nil
		}
		return creationstore.Projects(tx, creative)
	})
	within := config.Transactions
	if within != nil {
		config.Transactions = func(ctx context.Context, session identity.Session, wid string, fn func(Store) error) error {
			return transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
				var projects facts.Projects
				if creative != nil {
					projects = creationstore.Projects(tx, creative)
				}
				return fn(assetQuoteFixtureStore{assetmerchant.New(tx, projects)})
			})
		}
	}
	return config
}

// Asset-only fixtures have no creation/billing quote consumer. Real quote
// assembly is exercised by the application and HTTP database suites.
type assetQuoteFixtureStore struct{ *assetmerchant.Store }

func (assetQuoteFixtureStore) ReviewProjectQuotes(context.Context, string, string, int64, time.Time) (facts.QuoteReview, error) {
	return facts.QuoteReview{Status: "unavailable", Scopes: []facts.QuoteReviewScope{}}, nil
}
