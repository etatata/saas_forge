package e2e

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	adminstore "saasforge.local/backend/internal/admin/store"
	"saasforge.local/backend/internal/ai/provider"
	"saasforge.local/backend/internal/content"
	contentstore "saasforge.local/backend/internal/content/store"
	creditsstore "saasforge.local/backend/internal/credits/store"
	"saasforge.local/backend/internal/filevault/port"
	userapi "saasforge.local/backend/internal/httpapi/user"
	identityinfra "saasforge.local/backend/internal/identity/infra"
	identityusecase "saasforge.local/backend/internal/identity/usecase"
	notificationstore "saasforge.local/backend/internal/notification/store"
	paymentstore "saasforge.local/backend/internal/payment/store"
	paymentusecase "saasforge.local/backend/internal/payment/usecase"
	subscriptionstore "saasforge.local/backend/internal/subscription/store"
	subscriptionusecase "saasforge.local/backend/internal/subscription/usecase"
	"saasforge.local/backend/internal/testutil"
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
	})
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
