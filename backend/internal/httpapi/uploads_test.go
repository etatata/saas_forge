package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dianying.local/backend/internal/application"

	"dianying.local/backend/internal/assets"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

func TestDevelopmentUploadRoutesKeepIdentityAndConfigurationBoundaries(t *testing.T) {
	router, s := authRouter(t)
	_, raw, e := s.Login(context.Background(), identity.Merchant, "owner@example.test", "a-local-test-passphrase", "", "upload-http")
	if e != nil {
		t.Fatal(e)
	}
	session, e := s.Authenticate(context.Background(), identity.Merchant, raw)
	if e != nil {
		t.Fatal(e)
	}
	w, e := s.WorkspaceService(session).EnsureWorkspace(context.Background(), kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
	if e != nil {
		t.Fatal(e)
	}
	csrf := s.CSRFToken(identity.Merchant)
	call := func(method, path, origin, token string, auth bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		r.Header.Set("Origin", origin)
		r.Header.Set("X-CSRF-Token", token)
		r.AddCookie(&http.Cookie{Name: identity.CSRFName(identity.Merchant), Value: csrf})
		if auth {
			r.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Merchant), Value: raw})
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, r)
		return out
	}
	path := "/api/v1/workspaces/" + w.ID + "/uploads"
	if got := call("POST", path, "https://merchant.test", csrf, false); got.Code != 401 {
		t.Fatal("upload route accepted no merchant session", got.Code)
	}
	if got := call("POST", path, "https://evil.test", csrf, true); got.Code != 403 {
		t.Fatal("upload route crossed origin", got.Code)
	}
	if got := call("POST", path, "https://merchant.test", "", true); got.Code != 403 {
		t.Fatal("upload route bypassed CSRF", got.Code)
	}
	if got := call("POST", path, "https://merchant.test", csrf, true); got.Code != 503 {
		t.Fatal("unconfigured storage was not explicit", got.Code)
	}
	if got := call("GET", path+"/00000000-0000-0000-0000-000000000001", "https://merchant.test", "", true); got.Code != 503 {
		t.Fatal("unconfigured upload read was not explicit", got.Code)
	}
}

type uploadPNGValidator struct{}

func (uploadPNGValidator) Validate(_ context.Context, path, mime string) (assets.Media, error) {
	f, e := os.Open(path)
	if e != nil {
		return assets.Media{}, e
	}
	defer f.Close()
	img, e := png.Decode(f)
	if e != nil {
		return assets.Media{}, assets.ErrMediaInvalid
	}
	return assets.Media{Kind: "image", ContentType: mime, Width: img.Bounds().Dx(), Height: img.Bounds().Dy(), Streams: 1}, nil
}
func TestHTTPUploadStagesValidatesAndRecoversOneVersion(t *testing.T) {
	_, auth, transactions := authRouterWithTransactions(t)
	ctx := context.Background()
	session, raw, e := auth.Login(ctx, identity.Merchant, "owner@example.test", "a-local-test-passphrase", "", "upload-roundtrip")
	if e != nil {
		t.Fatal(e)
	}
	w, e := auth.WorkspaceService(session).EnsureWorkspace(ctx, kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
	if e != nil {
		t.Fatal(e)
	}
	store, e := assets.NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if e != nil {
		t.Fatal(e)
	}
	router := NewRouter(t, BuildOptions{Transactions: transactions, Identity: auth, Assets: assets.New(application.AssetsConfig(auth, transactions, creationstore.NewService(transactions, nil)), store, uploadPNGValidator{}, nil)})
	csrf := auth.CSRFToken(identity.Merchant)
	call := func(method, path string, body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Origin", "https://merchant.test")
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("X-CSRF-Token", csrf)
		req.Header.Set("Idempotency-Key", "http-upload")
		req.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Merchant), Value: raw})
		req.AddCookie(&http.Cookie{Name: identity.CSRFName(identity.Merchant), Value: csrf})
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		return out
	}
	var b bytes.Buffer
	if e = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 12, 8))); e != nil {
		t.Fatal(e)
	}
	sum := sha256.Sum256(b.Bytes())
	input := assets.Input{Name: "http.png", ContentType: "image/png", ByteSize: int64(b.Len()), SHA256: hex.EncodeToString(sum[:]), RightsBasis: "synthetic"}
	payload, _ := json.Marshal(input)
	base := "/api/v1/workspaces/" + w.ID + "/uploads"
	out := call("POST", base, payload)
	if out.Code != 201 {
		t.Fatal("create upload", out.Code, out.Body.String())
	}
	var u assets.Upload
	if e = json.Unmarshal(out.Body.Bytes(), &u); e != nil {
		t.Fatal(e)
	}
	path := base + "/" + u.ID
	if out = call("PUT", path+"/content", b.Bytes()); out.Code != 200 {
		t.Fatal("staging upload", out.Code, out.Body.String())
	}
	out = call("POST", path+"/complete", nil)
	if out.Code != 200 {
		t.Fatal("completion", out.Code, out.Body.String())
	}
	first := append([]byte(nil), out.Body.Bytes()...)
	if e = json.Unmarshal(first, &u); e != nil || u.State != "ready" || u.UsableForGeneration || u.Media == nil || u.Media.Width != 12 {
		t.Fatal("incorrect upload result", u, e)
	}
	out = call("POST", path+"/complete", nil)
	if out.Code != 200 || !bytes.Equal(out.Body.Bytes(), first) {
		t.Fatal("completion recovery changed result", out.Code)
	}
	if out = call("PUT", path+"/content", b.Bytes()); out.Code != 409 {
		t.Fatal("closed upload remained writable", out.Code)
	}
	if out = call("GET", "/api/v1/workspaces/"+w.ID+"/files/"+u.VersionID, nil); out.Code != 404 {
		t.Fatal("upload opened an unapproved raw file route", out.Code)
	}
}
