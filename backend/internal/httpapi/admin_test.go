package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/application"

	"dianying.local/backend/internal/accesspolicy"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/catalog"
	catalogstore "dianying.local/backend/internal/catalog/store"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/testutil"
	"github.com/pquerna/otp/totp"
	"golang.org/x/crypto/bcrypt"
)

const adminTestPassword = "a-local-test-passphrase"

type mailbox struct{ messages []identity.Message }

func (m *mailbox) Send(_ context.Context, message identity.Message) error {
	m.messages = append(m.messages, message)
	return nil
}

type adminHarness struct {
	t            *testing.T
	router       http.Handler
	svc          *identity.Service
	transactions identityinfra.Transactions
	db           *sql.DB
	now          *time.Time
	mail         *mailbox
}

type consoleAdmin struct {
	session identity.Session
	token   string
	secret  string
}

func newAdminHarness(t *testing.T) *adminHarness {
	t.Helper()
	db := testutil.MigratedDatabase(t)
	now := time.Now().UTC().Truncate(time.Second)
	mail := &mailbox{}
	svc, err := identity.New(identityinfra.Configure(db, identity.Config{AllowedPermissions: accesspolicy.All(), Key: []byte(strings.Repeat("K", 32)), OperatorRef: "test:operator", MerchantOrigin: "https://merchant.test", AdminOrigin: "https://admin.test", Sender: mail, Now: func() time.Time { return now }}))
	if err != nil {
		t.Fatal(err)
	}
	transactions := identityinfra.Transactions{DB: db, Identity: svc}

	store, err := assets.NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if err != nil {
		t.Fatal(err)
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte(adminTestPassword), 12)
	if _, err := db.Exec("INSERT INTO merchant_users(id,email,password_hash,email_verified_at) VALUES ($1,'owner@example.test',$2,$3)", identity.NewID(), string(hash), now); err != nil {
		t.Fatal(err)
	}
	catalogService, err := catalogstore.NewService(transactions, catalog.Config{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	return &adminHarness{t: t, router: NewRouter(t, BuildOptions{Transactions: transactions, Identity: svc, Assets: assets.New(application.AssetsConfig(svc, transactions, creationstore.NewService(transactions, nil)), store, uploadPNGValidator{}, nil), Catalog: catalogService}), svc: svc, transactions: transactions, db: db, now: &now, mail: mail}
}

func (h *adminHarness) admin(email string, permissions ...string) consoleAdmin {
	h.t.Helper()
	ctx := context.Background()
	e, err := h.svc.ProvisionAdmin(ctx, email, adminTestPassword, permissions)
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.db.Exec("UPDATE admin_users SET email_verified_at=$1 WHERE id=$2", *h.now, e.UserID); err != nil {
		h.t.Fatal(err)
	}
	u, _ := url.Parse(e.URI)
	secret := u.Query().Get("secret")
	code, _ := totp.GenerateCode(secret, *h.now)
	session, token, err := h.svc.Login(ctx, identity.Admin, email, adminTestPassword, code, "http")
	if err != nil {
		h.t.Fatal(err)
	}
	return consoleAdmin{session, token, secret}
}

func (h *adminHarness) stepUp(a consoleAdmin) {
	h.t.Helper()
	*h.now = h.now.Add(30 * time.Second)
	code, _ := totp.GenerateCode(a.secret, *h.now)
	if err := h.svc.Reauthenticate(context.Background(), a.session, adminTestPassword, code); err != nil {
		h.t.Fatal(err)
	}
}

func (h *adminHarness) merchant() (string, identity.Workspace) {
	h.t.Helper()
	ctx := context.Background()
	_, token, err := h.svc.Login(ctx, identity.Merchant, "owner@example.test", adminTestPassword, "", "http")
	if err != nil {
		h.t.Fatal(err)
	}
	session, _ := h.svc.Authenticate(ctx, identity.Merchant, token)
	w, err := h.svc.WorkspaceService(session).EnsureWorkspace(ctx, kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
	if err != nil {
		h.t.Fatal(err)
	}
	return token, w
}

func (h *adminHarness) call(domain identity.Domain, method, path, token string, body []byte, headers ...string) *httptest.ResponseRecorder {
	h.t.Helper()
	origin := h.svc.Origin(domain)
	csrf := h.svc.CSRFToken(domain)
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Origin", origin)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrf)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	req.AddCookie(&http.Cookie{Name: identity.CSRFName(domain), Value: csrf})
	if token != "" {
		req.AddCookie(&http.Cookie{Name: identity.CookieName(domain), Value: token})
	}
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	return body.Code
}

func TestAdminConsoleEndpointsEnforceDomainPermissionAndReauth(t *testing.T) {
	h := newAdminHarness(t)
	merchantToken, w := h.merchant()
	reader := h.admin("reader@example.test", "merchant.read")
	manager := h.admin("manager@example.test", "admin.manage", "merchant.read", "merchant.manage")
	if got := h.call(identity.Admin, "GET", "/api/v1/admin/merchant-users", "", nil); got.Code != 401 {
		t.Fatal("anonymous request reached admin query", got.Code)
	}
	if got := h.call(identity.Admin, "GET", "/api/v1/admin/merchant-users", merchantToken, nil); got.Code != 401 {
		t.Fatal("merchant token entered admin query", got.Code)
	}
	req := httptest.NewRequest("GET", "/api/v1/admin/workspaces", nil)
	req.Header.Set("Origin", "https://merchant.test")
	req.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Merchant), Value: merchantToken})
	out := httptest.NewRecorder()
	h.router.ServeHTTP(out, req)
	if out.Code != 403 || errorCode(t, out) != "ORIGIN_REJECTED" {
		t.Fatal("merchant origin reached admin endpoint", out.Code)
	}
	list := h.call(identity.Admin, "GET", "/api/v1/admin/merchant-users", reader.token, nil)
	if list.Code != 200 || !strings.Contains(list.Body.String(), "o***@example.test") || strings.Contains(list.Body.String(), "owner@example.test") {
		t.Fatal("merchant list was not masked", list.Code, list.Body.String())
	}
	var page struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &page); err != nil || len(page.Items) != 1 {
		t.Fatal(err, list.Body.String())
	}
	uid := page.Items[0].ID
	detail := h.call(identity.Admin, "GET", "/api/v1/admin/workspaces/"+w.ID, reader.token, nil)
	if detail.Code != 200 || strings.Contains(detail.Body.String(), "owner@example.test") {
		t.Fatal("workspace detail was not masked", detail.Code, detail.Body.String())
	}
	if got := h.call(identity.Admin, "GET", "/api/v1/admin/admins", reader.token, nil); got.Code != 403 || errorCode(t, got) != "FORBIDDEN" {
		t.Fatal("merchant.read listed admins", got.Code)
	}
	h.stepUp(reader)
	reason := []byte(`{"reason":"违规内容"}`)
	if got := h.call(identity.Admin, "POST", "/api/v1/admin/merchant-users/"+uid+"/disable", reader.token, reason); got.Code != 403 || errorCode(t, got) != "FORBIDDEN" {
		t.Fatal("merchant.read disabled a merchant", got.Code, got.Body.String())
	}
	if got := h.call(identity.Admin, "POST", "/api/v1/admin/merchant-users/"+uid+"/disable", manager.token, reason); got.Code != 403 || errorCode(t, got) != "REAUTHENTICATION_REQUIRED" {
		t.Fatal("disable without step-up", got.Code, got.Body.String())
	}
	h.stepUp(manager)
	if got := h.call(identity.Admin, "POST", "/api/v1/admin/merchant-users/"+uid+"/disable", manager.token, reason); got.Code != 200 || !strings.Contains(got.Body.String(), `"status":"disabled"`) {
		t.Fatal("disable failed", got.Code, got.Body.String())
	}
	if got := h.call(identity.Merchant, "GET", "/api/v1/auth/session", merchantToken, nil); got.Code != 401 {
		t.Fatal("disabled merchant kept its session", got.Code)
	}
	if got := h.call(identity.Admin, "POST", "/api/v1/admin/admins/"+manager.session.UserID+"/disable", manager.token, reason); got.Code != 403 || errorCode(t, got) != "ADMIN_SELF_CHANGE_FORBIDDEN" {
		t.Fatal("admin disabled itself", got.Code, got.Body.String())
	}
	if got := h.call(identity.Admin, "POST", "/api/v1/admin/admins/"+reader.session.UserID+"/permissions", manager.token, []byte(`{"permissions":["merchant.read","cost.read"],"reason":"越权"}`)); got.Code != 403 || errorCode(t, got) != "FORBIDDEN" {
		t.Fatal("admin granted a permission it lacks", got.Code, got.Body.String())
	}
	if got := h.call(identity.Admin, "POST", "/api/v1/admin/merchant-users/"+uid+"/restore", manager.token, []byte(`{"reason":"申诉通过"}`)); got.Code != 200 {
		t.Fatal("restore failed", got.Code, got.Body.String())
	}
	if got := h.call(identity.Merchant, "GET", "/api/v1/auth/session", merchantToken, nil); got.Code != 401 {
		t.Fatal("restore revived the merchant session", got.Code)
	}
}

func TestWorkspaceRestrictionBlocksNewUploadSessionsUntilLifted(t *testing.T) {
	h := newAdminHarness(t)
	merchantToken, w := h.merchant()
	manager := h.admin("manager@example.test", "merchant.read", "merchant.manage")
	h.stepUp(manager)
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b.Bytes())
	payload, _ := json.Marshal(assets.Input{Name: "a.png", ContentType: "image/png", ByteSize: int64(b.Len()), SHA256: hex.EncodeToString(sum[:]), RightsBasis: "synthetic"})
	uploads := "/api/v1/workspaces/" + w.ID + "/uploads"
	if got := h.call(identity.Admin, "POST", "/api/v1/admin/workspaces/"+w.ID+"/restrict", manager.token, []byte(`{"reason":"疑似欺诈"}`)); got.Code != 200 || !strings.Contains(got.Body.String(), "疑似欺诈") {
		t.Fatal("restrict failed", got.Code, got.Body.String())
	}
	if got := h.call(identity.Merchant, "POST", uploads, merchantToken, payload, "Idempotency-Key", "restricted-upload"); got.Code != 403 || errorCode(t, got) != "WORKSPACE_RESTRICTED" {
		t.Fatal("restricted workspace created an upload session", got.Code, got.Body.String())
	}
	if got := h.call(identity.Merchant, "GET", "/api/v1/workspaces/"+w.ID, merchantToken, nil); got.Code != 200 || !strings.Contains(got.Body.String(), `"restricted":true`) {
		t.Fatal("merchant workspace read lacks restriction", got.Code, got.Body.String())
	}
	if got := h.call(identity.Merchant, "GET", "/api/v1/workspaces/"+w.ID+"/assets", merchantToken, nil); got.Code != 200 {
		t.Fatal("restricted workspace could not read existing content", got.Code)
	}
	if got := h.call(identity.Admin, "POST", "/api/v1/admin/workspaces/"+w.ID+"/unrestrict", manager.token, []byte(`{"reason":"核实无误"}`)); got.Code != 200 {
		t.Fatal("unrestrict failed", got.Code, got.Body.String())
	}
	if got := h.call(identity.Merchant, "POST", uploads, merchantToken, payload, "Idempotency-Key", "restored-upload"); got.Code != 201 {
		t.Fatal("unrestricted workspace still blocked", got.Code, got.Body.String())
	}
	if got := h.call(identity.Merchant, "GET", "/api/v1/workspaces", merchantToken, nil); got.Code != 200 || !strings.Contains(got.Body.String(), `"restricted":false`) {
		t.Fatal("workspace list lacks restriction flag", got.Body.String())
	}
}

func TestConsoleProvisionedAdminActivatesOverHTTP(t *testing.T) {
	h := newAdminHarness(t)
	manager := h.admin("manager@example.test", "admin.manage", "merchant.read")
	if got := h.call(identity.Admin, "POST", "/api/v1/admin/admins", manager.token, []byte(`{"email":"new@example.test","permissions":["merchant.read"],"reason":"入职"}`)); got.Code != 403 || errorCode(t, got) != "REAUTHENTICATION_REQUIRED" {
		t.Fatal("provision without step-up", got.Code, got.Body.String())
	}
	h.stepUp(manager)
	created := h.call(identity.Admin, "POST", "/api/v1/admin/admins", manager.token, []byte(`{"email":"new@example.test","permissions":["merchant.read"],"reason":"入职"}`))
	if created.Code != 201 || !strings.Contains(created.Body.String(), `"status":"pending"`) {
		t.Fatal("provision failed", created.Code, created.Body.String())
	}
	if _, err := h.svc.ProcessMailBatch(context.Background()); err != nil {
		t.Fatal(err)
	}
	token := ""
	for _, m := range h.mail.messages {
		if m.To == "new@example.test" {
			words := strings.Fields(m.Text)
			u, _ := url.Parse(words[len(words)-1])
			if u.Path == "/admin/activate" {
				token = u.Query().Get("token")
			}
		}
	}
	if token == "" {
		t.Fatal("activation link missing")
	}
	start := h.call(identity.Admin, "POST", "/api/v1/admin/auth/activation/start", "", []byte(`{"token":"`+token+`"}`))
	var enrollment struct {
		Email, Secret, OtpauthURI string
	}
	if err := json.Unmarshal(start.Body.Bytes(), &enrollment); start.Code != 200 || err != nil || enrollment.Secret == "" || !strings.HasPrefix(enrollment.OtpauthURI, "otpauth://") {
		t.Fatal("activation start", start.Code, err)
	}
	code, _ := totp.GenerateCode(enrollment.Secret, *h.now)
	complete := h.call(identity.Admin, "POST", "/api/v1/admin/auth/activation/complete", "", []byte(`{"token":"`+token+`","newPassword":"a-chosen-admin-passphrase","code":"`+code+`"}`))
	if complete.Code != 204 {
		t.Fatal("activation complete", complete.Code, complete.Body.String())
	}
	if again := h.call(identity.Admin, "POST", "/api/v1/admin/auth/activation/complete", "", []byte(`{"token":"`+token+`","newPassword":"a-chosen-admin-passphrase","code":"`+code+`"}`)); again.Code != 400 {
		t.Fatal("activation replay", again.Code)
	}
	*h.now = h.now.Add(30 * time.Second)
	code, _ = totp.GenerateCode(enrollment.Secret, *h.now)
	login := h.call(identity.Admin, "POST", "/api/v1/admin/auth/login", "", []byte(`{"email":"new@example.test","password":"a-chosen-admin-passphrase","code":"`+code+`"}`))
	if login.Code != 200 || !strings.Contains(login.Body.String(), `"permissions":["merchant.read"]`) {
		t.Fatal("activated admin login", login.Code, login.Body.String())
	}
}
