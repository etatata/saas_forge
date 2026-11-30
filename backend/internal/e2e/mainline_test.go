package e2e

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	adminstore "saasforge.local/backend/internal/admin/store"
	"saasforge.local/backend/internal/ai/provider"
	"saasforge.local/backend/internal/content"
	contentstore "saasforge.local/backend/internal/content/store"
	creditsstore "saasforge.local/backend/internal/credits/store"
	"saasforge.local/backend/internal/filevault/port"
	userapi "saasforge.local/backend/internal/httpapi/user"
	"saasforge.local/backend/internal/identity"
	identityinfra "saasforge.local/backend/internal/identity/infra"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
	notificationstore "saasforge.local/backend/internal/notification/store"
	paymentstore "saasforge.local/backend/internal/payment/store"
	paymentusecase "saasforge.local/backend/internal/payment/usecase"
	platformstore "saasforge.local/backend/internal/platformconfig/store"
	"saasforge.local/backend/internal/platformruntime"
	subscriptionstore "saasforge.local/backend/internal/subscription/store"
	subscriptionusecase "saasforge.local/backend/internal/subscription/usecase"
	"saasforge.local/backend/internal/testutil"
	workspacestore "saasforge.local/backend/internal/workspace/repository"
)

func TestSaaSForgeCurrentMainline(t *testing.T) {
	db := testutil.MigratedDatabase(t)
	ctx := context.Background()
	var schema string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&schema))
	dsn := testutil.ReconnectURL(t, db)
	parsed, err := url.Parse(dsn)
	require.NoError(t, err)
	query := parsed.Query()
	query.Set("search_path", schema)
	parsed.RawQuery = query.Encode()
	pool, err := pgxpool.New(ctx, parsed.String())
	require.NoError(t, err)
	t.Cleanup(func() { pool.Close() })
	require.NoError(t, pool.Ping(ctx))

	redirect := "https://app.example.test/oauth/callback"
	auth, err := identityinfra.NewPgxAuthServiceWithConfig(pool, identityinfra.OAuthConfig{
		AllowedRedirects: map[string]struct{}{redirect: {}},
	}, workspacestore.NewCanonicalStore(pool, identityinfra.WorkspacePreferences{}))
	require.NoError(t, err)

	router := userapi.NewRouter(userapi.Dependencies{
		Identity:        auth,
		Registration:    auth,
		Sessions:        auth,
		OAuthState:      auth,
		OAuthCompletion: auth,
		OAuth:           oauthStub{},
		Payment:         mustPaymentService(t, pool),
	})

	userID := registerUser(t, router, "e2e-owner@example.test")
	var workspaceID string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO workspaces (name, slug) VALUES ('E2E workspace', 'e2e-' || gen_random_uuid()::text)
		RETURNING id::text`).Scan(&workspaceID))
	_, err = pool.Exec(ctx, `INSERT INTO workspace_members (workspace_id, user_id, role) VALUES ($1::uuid, $2::uuid, 'owner')`, workspaceID, userID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO credit_accounts (workspace_id, balance) VALUES ($1::uuid, 12)`, workspaceID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO plans (key, name, kind) VALUES ('e2e-pro', '{"en-US":"E2E Pro"}', 'subscription') ON CONFLICT (key) DO NOTHING`)
	require.NoError(t, err)

	t.Run("registration and OAuth", func(t *testing.T) {
		login := requestJSON(t, router, http.MethodPost, "/api/v1/auth/login", map[string]any{"email": "e2e-owner@example.test", "password": "correct-horse"})
		require.Equal(t, http.StatusOK, login.Code)
		start := requestJSON(t, router, http.MethodGet, "/api/v1/auth/oauth/google/start?redirect_uri="+url.QueryEscape(redirect)+"&code_verifier=verifier", nil)
		require.Equal(t, http.StatusOK, start.Code)
		var state struct{ State string }
		require.NoError(t, json.NewDecoder(start.Body).Decode(&state))
		callback := requestJSON(t, router, http.MethodGet, "/api/v1/auth/oauth/google/callback?state="+url.QueryEscape(state.State)+"&redirect_uri="+url.QueryEscape(redirect)+"&code_verifier=verifier&code=stub-code", nil)
		require.Equal(t, http.StatusOK, callback.Code)
	})

	t.Run("checkout and webhook", func(t *testing.T) {
		checkout := requestJSON(t, router, http.MethodPost, "/api/v1/checkout", map[string]any{
			"workspace_id": workspaceID, "provider": "stripe", "idempotency_key": "e2e-checkout-1", "amount_minor": 1200, "currency": "USD",
		})
		require.Equal(t, http.StatusAccepted, checkout.Code)
		var order struct{ OrderID string }
		require.NoError(t, json.NewDecoder(checkout.Body).Decode(&order))
		payload := []byte(`{"type":"checkout.session.completed"}`)
		payment := paymentstore.New(pool)
		first, err := payment.RecordWebhook(ctx, paymentstore.WebhookInput{Provider: "stripe", EventID: "e2e-event-1", Payload: payload})
		require.NoError(t, err)
		second, err := payment.RecordWebhook(ctx, paymentstore.WebhookInput{Provider: "stripe", EventID: "e2e-event-1", Payload: payload})
		require.NoError(t, err)
		require.True(t, first)
		require.False(t, second)
	})

	t.Run("subscription reconciliation", func(t *testing.T) {
		service, err := subscriptionusecase.NewDurableService(subscriptionstore.New(pool))
		require.NoError(t, err)
		subscription, err := service.Start(ctx, subscriptionusecase.StartInput{WorkspaceID: workspaceID, PlanKey: "e2e-pro", Provider: "stub", ProviderSubscriptionID: "remote-sub-1", Status: "active"})
		require.NoError(t, err)
		updated, changed, err := service.ReconcileFromProvider(ctx, subscription.ID, subscriptionStub{status: "past_due"})
		require.NoError(t, err)
		require.True(t, changed)
		require.Equal(t, "past_due", updated.Status)
	})

	t.Run("credits reservation", func(t *testing.T) {
		credits := creditsstore.New(pool)
		tx, err := pool.Begin(ctx)
		require.NoError(t, err)
		_, err = credits.Reserve(ctx, tx, workspaceID, 5, "e2e-reservation-1", []byte(`{"source":"e2e"}`))
		require.NoError(t, err)
		require.NoError(t, tx.Commit(ctx))
		var balance int64
		require.NoError(t, pool.QueryRow(ctx, `SELECT balance FROM credit_accounts WHERE workspace_id = $1::uuid`, workspaceID).Scan(&balance))
		require.EqualValues(t, 7, balance)
	})

	t.Run("AI submit, polling and callback", func(t *testing.T) {
		payload := []byte(`{"prompt":"hello"}`)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				w.Header().Set("X-Provider-Run-ID", "provider-run-1")
				w.WriteHeader(http.StatusAccepted)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"status":"succeeded","output":"done"}`)
		}))
		defer server.Close()
		adapter := provider.OpenRouterHTTP(server.URL, "e2e-provider-secret", server.Client())
		submitted, err := adapter.Submit(ctx, provider.Input{Capability: "text.generate", Payload: payload})
		require.NoError(t, err)
		require.Equal(t, "provider-run-1", submitted.ProviderRunID)
		polled, err := adapter.Query(ctx, submitted.ProviderRunID)
		require.NoError(t, err)
		require.Equal(t, "succeeded", polled.Status)
		callbackPayload := []byte(`{"id":"provider-event-1"}`)
		mac := hmac.New(sha256.New, []byte("e2e-provider-secret"))
		_, _ = mac.Write(callbackPayload)
		event, err := adapter.VerifyCallback(ctx, provider.Callback{Payload: callbackPayload, Signature: hex.EncodeToString(mac.Sum(nil))})
		require.NoError(t, err)
		require.Equal(t, "provider-event-1", event.EventID)
	})

	t.Run("file upload and content/admin disposition", func(t *testing.T) {
		remote := newStubRemote()
		location, err := remote.Location("e2e-object")
		require.NoError(t, err)
		receipt, err := remote.PutNew(ctx, "e2e-object", []byte("private content"), func(context.Context) error { return nil })
		require.NoError(t, err)
		got, gotReceipt, err := remote.Get(ctx, location.Key)
		require.NoError(t, err)
		require.Equal(t, []byte("private content"), got)
		require.Equal(t, receipt, gotReceipt)

		contentRepo := contentstore.New(pool)
		entry := content.Entry{Slug: "e2e-content", Locale: "zh-CN", Title: "E2E content"}
		require.NoError(t, contentRepo.SaveDraft(ctx, entry, map[string]any{"body": "published"}, map[string]any{"title": entry.Title}))
		require.NoError(t, contentRepo.SubmitReview(ctx, entry.Locale, entry.Slug))
		require.NoError(t, contentRepo.Publish(ctx, entry.Locale, entry.Slug))
		adminRepo := adminstore.New(pool)
		require.NoError(t, adminRepo.AppendAudit(ctx, adminstore.AuditRecord{ActorUserID: userID, WorkspaceID: workspaceID, Action: "content.publish", ResourceType: "content_entry", ResourceID: entry.Slug}))
		require.NoError(t, adminRepo.RecordOperation(ctx, adminstore.OperationRecord{ActorUserID: userID, Action: "content.publish", ResourceType: "content_entry", ResourceID: entry.Slug, Reason: "e2e", IdempotencyKey: "e2e-admin-op-1"}))
		mail := notificationstore.New(pool)
		var messageID string
		require.NoError(t, pool.QueryRow(ctx, `
			INSERT INTO notification_outbox (kind, locale, recipient, payload, sent_at)
			VALUES ('welcome', 'zh-CN', 'e2e-owner@example.test', $1::jsonb, now())
			RETURNING id::text`, []byte(`{"user_id":"`+userID+`"}`)).Scan(&messageID))
		claimed, ok, err := mail.Claim(ctx, "e2e-worker", time.Minute)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, messageID, claimed.ID)
		require.NoError(t, mail.RecordDelivery(ctx, claimed.ID, ""))
	})
}

func mustPaymentService(t *testing.T, pool *pgxpool.Pool) *paymentusecase.DurableService {
	t.Helper()
	service, err := paymentusecase.NewDurableService(paymentstore.New(pool))
	require.NoError(t, err)
	return service
}

func registerUser(t *testing.T, router http.Handler, email string) string {
	t.Helper()
	response := requestJSON(t, router, http.MethodPost, "/api/v1/auth/register", map[string]any{"email": email, "password": "correct-horse"})
	require.Equal(t, http.StatusCreated, response.Code)
	var body struct{ ID string }
	require.NoError(t, json.NewDecoder(response.Body).Decode(&body))
	require.NotEmpty(t, body.ID)
	return body.ID
}

func requestJSON(t *testing.T, handler http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(raw)
	}
	request := httptest.NewRequest(method, path, reader)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

type oauthStub struct{}

func (oauthStub) Exchange(context.Context, string, string, string, string) (identityusecase.ProviderIdentity, error) {
	return identityusecase.ProviderIdentity{Subject: "e2e-google-subject", Email: "e2e-oauth@example.test"}, nil
}

type subscriptionStub struct{ status string }

func (s subscriptionStub) FetchSubscription(context.Context, string) (string, error) {
	return s.status, nil
}

type stubRemote struct {
	mu      sync.Mutex
	objects map[string][]byte
}

func newStubRemote() *stubRemote       { return &stubRemote{objects: map[string][]byte{}} }
func (s *stubRemote) Provider() string { return "stub-r2" }
func (s *stubRemote) Location(key string) (port.Location, error) {
	return port.Location{Provider: "r2", BackendID: "e2e", Bucket: "private", Region: "auto", Key: key}, nil
}
func (s *stubRemote) PutNew(ctx context.Context, key string, raw []byte, guards ...port.WriteGuard) (port.Receipt, error) {
	for _, guard := range guards {
		if err := guard(ctx); err != nil {
			return port.Receipt{}, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.objects[key]; exists {
		return port.Receipt{}, errors.New("object exists")
	}
	s.objects[key] = append([]byte(nil), raw...)
	return port.Receipt{SHA256: sha256Hex(raw), Size: int64(len(raw))}, nil
}
func (s *stubRemote) Get(_ context.Context, key string) ([]byte, port.Receipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, ok := s.objects[key]
	if !ok {
		return nil, port.Receipt{}, errors.New("object missing")
	}
	return append([]byte(nil), raw...), port.Receipt{SHA256: sha256Hex(raw), Size: int64(len(raw))}, nil
}
func (s *stubRemote) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objects, key)
	return nil
}
func (s *stubRemote) Probe(context.Context) error { return nil }

func sha256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

var _ port.Remote = (*stubRemote)(nil)
var _ identityusecase.OAuthExchangePort = oauthStub{}
var _ subscriptionusecase.SubscriptionProvider = subscriptionStub{}

func TestAdminLocaleBrowser(t *testing.T) { testLocaleBrowser(t, "admin") }
func TestUserLocaleBrowser(t *testing.T)  { testLocaleBrowser(t, "user") }

func TestProjectStorageBrowser(t *testing.T)       { testLocaleBrowser(t, "storage") }
func TestProjectFileTransfersBrowser(t *testing.T) { testLocaleBrowser(t, "transfers") }

func testLocaleBrowser(t *testing.T, surface string) {
	db := testutil.MigratedDatabase(t)
	ctx := context.Background()
	var schema string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&schema))
	dsn, err := url.Parse(testutil.ReconnectURL(t, db))
	require.NoError(t, err)
	query := dsn.Query()
	query.Set("search_path", schema)
	dsn.RawQuery = query.Encode()

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	_, browserPort, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	t.Setenv("ADMIN_ORIGIN", "http://admin.localhost:"+browserPort)
	t.Setenv("USER_ORIGIN", "http://localhost:"+browserPort)
	t.Setenv("ADMIN_AUTH_KEY", base64.StdEncoding.EncodeToString(randomBytes(t, 32)))
	t.Setenv("APP_ENV", "test")
	t.Setenv("DATABASE_URL", dsn.String())
	mailbox := make(chan string, 8)
	mail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var delivery struct{ Text string }
		if json.NewDecoder(r.Body).Decode(&delivery) != nil {
			w.WriteHeader(400)
			return
		}
		fields := strings.Fields(delivery.Text)
		if len(fields) == 0 || !strings.HasPrefix(fields[len(fields)-1], os.Getenv("ADMIN_ORIGIN")+"/admin/zh-CN/") {
			w.WriteHeader(400)
			return
		}
		mailbox <- fields[len(fields)-1]
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"local-delivery"}`))
	}))
	t.Cleanup(mail.Close)
	t.Setenv("RESEND_API_KEY", base64.RawURLEncoding.EncodeToString(randomBytes(t, 24)))
	t.Setenv("RESEND_FROM_EMAIL", "fixture@example.test")
	t.Setenv("RESEND_ENDPOINT", mail.URL)
	t.Setenv("ADMIN_OPERATOR_REF", "locale-browser-fixture")
	if surface == "user" {
		configureWorkspaceOAuthFixture(t)
	}
	config, err := platformruntime.LoadConfig("admin-api")
	require.NoError(t, err)
	app, err := platformruntime.NewRuntime(ctx, config)
	require.NoError(t, err)
	t.Cleanup(app.Close)
	admin := httptest.NewServer(platformruntime.NewRouterWithRuntime("admin-api", app))
	t.Cleanup(admin.Close)
	req, err := http.NewRequest(http.MethodGet, admin.URL+"/api/v1/admin/auth/session", nil)
	require.NoError(t, err)
	req.Header.Set("Origin", os.Getenv("ADMIN_ORIGIN"))
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	resp.Body.Close()
	require.Equal(t, http.StatusUnauthorized, resp.StatusCode, "anonymous request to mounted session endpoint")
	user := httptest.NewServer(platformruntime.NewRouterWithRuntime("user-api", app))
	t.Cleanup(user.Close)
	password := base64.RawURLEncoding.EncodeToString(randomBytes(t, 24))
	fields := map[string]string{"surface": surface, "port": browserPort, "adminOrigin": os.Getenv("ADMIN_ORIGIN"), "adminBackend": admin.URL, "userBackend": user.URL, "scratch": t.TempDir(), "password": password}
	if surface == "admin" || surface == "storage" {
		auth := app.Modules.AdminAuth
		nextLink := func(path string) *url.URL {
			n, err := auth.ProcessMailBatch(ctx)
			require.NoError(t, err)
			require.Equal(t, 1, n)
			select {
			case raw := <-mailbox:
				link, err := url.Parse(raw)
				require.True(t, err == nil && link.Path == "/admin/zh-CN/"+path && link.Query().Get("token") != "", "expected localized test mail")
				return link
			case <-time.After(3 * time.Second):
				t.Fatal("local mail sink did not receive message")
			}
			return nil
		}
		const manager = "manager@example.test"
		_, err = auth.ProvisionAdmin(ctx, manager, password, []string{"user.read", "admin.manage"})
		require.NoError(t, err)
		require.NoError(t, auth.ConsumeEmail(ctx, identity.Admin, "verify_email", nextLink("verify-email").Query().Get("token"), ""))
		// A pre-upgrade account has no MFA enrollment. Invite it via the operator
		// workflow, then have the browser consume the delivered activation link.
		const invited = "invited@example.test"
		permissions := `["user.read"]`
		if surface == "storage" {
			permissions = `["user.read","platform-config.read","platform-config.configure"]`
		}
		_, err = db.ExecContext(ctx, `INSERT INTO admin_users(email,permissions) VALUES ($1,$2::jsonb)`, invited, permissions)
		require.NoError(t, err)
		require.NoError(t, auth.InviteLegacyAdmin(ctx, invited))
		activate := nextLink("activate").String()
		require.NoError(t, auth.RequestEmail(ctx, identity.Admin, manager, "reset_password"))
		reset := nextLink("reset-password")
		_, err = auth.ProvisionAdmin(ctx, "verify@example.test", password, []string{"user.read"})
		require.NoError(t, err)
		verify := nextLink("verify-email")

		fields["verify"] = verify.String()
		fields["reset"] = reset.String()
		fields["activate"] = activate
		fields["email"] = invited
	}
	// The user fixture is an existing verified account. Both session cookies
	// must be issued by their own production login handlers during the test.
	const userEmail = "member@example.test"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "INSERT INTO users(email,password_hash,email_verified_at) VALUES ($1,$2,now())", userEmail, string(hash))
	require.NoError(t, err)

	fields["userEmail"] = userEmail
	if surface == "storage" || surface == "transfers" {
		mgr := app.Modules.PlatformConfig.(*platformstore.PostgresManager)
		origin := os.Getenv("USER_ORIGIN")
		buckets := map[string]port.ProjectStore{}
		var origins []string
		for _, bucket := range []string{"project-a", "project-b"} {
			remote := testutil.NewBrowserObjectStore(t, origin)
			buckets[bucket] = remote
			address, e := remote.SignGet(ctx, "browser/csp-test", time.Minute)
			require.NoError(t, e)
			u, e := url.Parse(address.URL)
			require.NoError(t, e)
			origins = append(origins, u.Scheme+"://"+u.Host)
		}
		fields["storageOrigins"] = strings.Join(origins, ",")
		require.NoError(t, mgr.ConfigureStorage(func(cfg port.ProjectConfig) (port.ProjectStore, error) {
			remote, ok := buckets[cfg.Bucket]
			if !ok {
				return nil, errors.New("unknown browser fixture bucket")
			}
			return remote, nil
		}, randomBytes(t, 32)))
		config := map[string]any{"provider": "s3", "bucket": "project-a", "region": "us-east-1", "endpoint": "https://s3.us-east-1.amazonaws.com", "access_key": "browser-fixture", "secret_key": base64.StdEncoding.EncodeToString(randomBytes(t, 32))}
		draft, e := mgr.SaveDraft(ctx, "storage", config, "", "browser baseline", "draft-a")
		require.NoError(t, e)
		_, e = mgr.ProbeStorage(ctx, draft.Revision, 0, "", "browser baseline", "probe-a")
		require.NoError(t, e)
		_, e = mgr.Publish(ctx, "storage", draft.Revision, 0, "", "browser baseline", "publish-a")
		require.NoError(t, e)
		var wid string
		require.NoError(t, db.QueryRowContext(ctx, `INSERT INTO workspaces(name,slug) VALUES ('Test files',gen_random_uuid()::text) RETURNING id`).Scan(&wid))
		_, err = db.ExecContext(ctx, `INSERT INTO workspace_members(workspace_id,user_id,role) SELECT $1,id,'owner' FROM users WHERE email=$2`, wid, userEmail)
		require.NoError(t, err)
		fields["workspace"] = wid
		var other string
		require.NoError(t, db.QueryRowContext(ctx, `INSERT INTO workspaces(name,slug) VALUES ('Other workspace',gen_random_uuid()::text) RETURNING id`).Scan(&other))
		fields["nonMemberWorkspace"] = other
		workCtx, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			ticker := time.NewTicker(300 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-workCtx.Done():
					return
				case <-ticker.C:
					_ = app.WorkerHandlers.Files(workCtx)
				}
			}
		}()
		t.Cleanup(func() { stop(); <-done })
	}
	if surface == "user" {
		fields["magicToken"], err = app.Modules.Identity.RequestMagicLink(userEmail, time.Now())
		require.NoError(t, err)
		for _, name := range []string{"memberWorkspace", "secondWorkspace", "otherWorkspace"} {
			var id string
			require.NoError(t, db.QueryRowContext(ctx, "INSERT INTO workspaces(name,slug) VALUES ($1, gen_random_uuid()::text) RETURNING id", name).Scan(&id))
			fields[name] = id
		}
		_, err = db.ExecContext(ctx, `INSERT INTO workspace_members(workspace_id,user_id,role) SELECT w.id,u.id,'owner' FROM workspaces w,users u WHERE w.id IN ($1,$2) AND u.email=$3`, fields["memberWorkspace"], fields["secondWorkspace"], userEmail)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `UPDATE users SET default_workspace_id=$1 WHERE email=$2`, fields["otherWorkspace"], userEmail)
		require.NoError(t, err)
	}
	params, err := json.Marshal(fields)
	require.NoError(t, err)
	require.NoError(t, listener.Close())
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	child := exec.CommandContext(ctx, "node", "scripts/browser/admin-auth-live.mjs")
	child.Dir = root
	child.Stdin = bytes.NewReader(params)
	child.Stdout = os.Stdout
	child.Stderr = os.Stderr
	require.NoError(t, child.Run())
	if surface == "user" {
		var selected string
		require.NoError(t, db.QueryRowContext(ctx, `SELECT default_workspace_id::text FROM users WHERE email=$1`, userEmail).Scan(&selected))
		require.Equal(t, fields["secondWorkspace"], selected)
		var owners int
		require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM users u JOIN workspace_members m ON m.user_id=u.id WHERE u.email=$1 AND u.default_workspace_id=m.workspace_id AND m.role='owner'`, "oauth-workspace@example.test").Scan(&owners))
		require.Equal(t, 1, owners)
	}
}

func configureWorkspaceOAuthFixture(t *testing.T) {
	t.Helper()
	callback := os.Getenv("USER_ORIGIN") + "/en-US/oauth/callback"
	clientID := "workspace-browser-fixture"
	code := base64.RawURLEncoding.EncodeToString(randomBytes(t, 24))
	var mu sync.Mutex
	challenge := ""
	mux := http.NewServeMux()
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("redirect_uri") != callback || q.Get("client_id") != clientID || q.Get("state") == "" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
			http.Error(w, "invalid test authorization request", 400)
			return
		}
		mu.Lock()
		challenge = q.Get("code_challenge")
		mu.Unlock()
		http.Redirect(w, r, callback+"?"+url.Values{"code": {code}, "state": {q.Get("state")}}.Encode(), http.StatusFound)
	})
	mux.HandleFunc("/exchange", func(w http.ResponseWriter, r *http.Request) {
		var input map[string]string
		if json.NewDecoder(r.Body).Decode(&input) != nil {
			w.WriteHeader(400)
			return
		}
		digest := sha256.Sum256([]byte(input["code_verifier"]))
		mu.Lock()
		defer mu.Unlock()
		if r.Method != "POST" || input["code"] != code || input["redirect_uri"] != callback || challenge != base64.RawURLEncoding.EncodeToString(digest[:]) {
			http.Error(w, "invalid test code exchange", 401)
			return
		}
		challenge = ""
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(identityusecase.ProviderIdentity{Subject: "browser-test-subject", Email: "oauth-workspace@example.test"})
	})
	provider := httptest.NewServer(mux)
	t.Cleanup(provider.Close)
	t.Setenv("OAUTH_REDIRECT_ALLOWLIST", callback)
	t.Setenv("GOOGLE_OAUTH_AUTHORIZATION_URL", provider.URL+"/authorize")
	t.Setenv("GOOGLE_OAUTH_CLIENT_ID", clientID)
	t.Setenv("GOOGLE_OAUTH_EXCHANGE_URL", provider.URL+"/exchange")
}

func randomBytes(t *testing.T, n int) []byte {
	t.Helper()
	b := make([]byte, n)
	_, err := rand.Read(b)
	require.NoError(t, err)
	return b
}
