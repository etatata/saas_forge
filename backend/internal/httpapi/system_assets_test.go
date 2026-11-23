package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/application"

	"dianying.local/backend/internal/accesspolicy"

	"dianying.local/backend/internal/assets"
	assetsstore "dianying.local/backend/internal/assets/store"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/testutil"
	"golang.org/x/crypto/bcrypt"
)

func systemAssetHarness(t *testing.T) (*adminHarness, *assets.Service, *assets.SystemLibrary) {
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
	for _, email := range []string{"owner@example.test", "outsider@example.test"} {
		if _, err := db.Exec("INSERT INTO merchant_users(id,email,password_hash,email_verified_at) VALUES ($1,$2,$3,$4)", identity.NewID(), email, string(hash), now); err != nil {
			t.Fatal(err)
		}
	}
	service := assets.New(application.AssetsConfig(svc, transactions, creationstore.NewService(transactions, nil)), store, uploadPNGValidator{}, nil)
	h := &adminHarness{t: t, router: NewRouter(t, BuildOptions{Transactions: transactions, Identity: svc, Assets: service}), svc: svc, transactions: transactions, db: db, now: &now, mail: mail}
	return h, service, assetsstore.NewSystemLibrary(db, store, uploadPNGValidator{}, "test:operator", nil, transactions)
}

func systemImage(t *testing.T, lib *assets.SystemLibrary, name string, scope assets.SystemAssetScope) assets.PlatformSystemAsset {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 6, 6))
	img.Pix[0] = uint8(len(name))
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	a, err := lib.Import(context.Background(), assets.SystemAssetImport{Name: name, Kind: "image", ContentType: "image/png", RightsBasis: "synthetic", EvidenceRef: "自制合成", Scope: scope}, bytes.NewReader(b.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestSystemAssetRoutesEnforceSwitchScopesAndArchive(t *testing.T) {
	t.Setenv("SYSTEM_ASSETS_ENABLED", "")
	h, service, lib := systemAssetHarness(t)
	ctx := context.Background()
	token, space := h.merchant()
	session, _ := h.svc.Authenticate(ctx, identity.Merchant, token)
	project, err := service.CreateProfileProject(ctx, session, space.ID, "春季活动", "spring")
	if err != nil {
		t.Fatal(err)
	}
	all := assets.SystemAssetScope{Browsable: true, Previewable: true, GenerationPurposes: []string{"marketing"}}
	window := systemImage(t, lib, "暖调窗景", all)
	backup := systemImage(t, lib, "木质桌面", all)
	previewOnly := systemImage(t, lib, "店招示意", assets.SystemAssetScope{Browsable: true, Previewable: true})
	usableOnly := systemImage(t, lib, "门头远景", assets.SystemAssetScope{Browsable: true, GenerationPurposes: []string{"marketing"}})
	base := "/api/v1/workspaces/" + space.ID
	selection := []byte(`{"projectId":"` + project.ID + `","purpose":"marketing"}`)

	closed := h.call(identity.Merchant, "GET", base+"/system-assets", token, nil)
	var page struct {
		Open  bool                 `json:"open"`
		Items []assets.SystemAsset `json:"items"`
	}
	if err := json.Unmarshal(closed.Body.Bytes(), &page); closed.Code != 200 || err != nil || page.Open || len(page.Items) != 0 {
		t.Fatal("closed list", closed.Code, closed.Body.String())
	}
	if w := h.call(identity.Merchant, "GET", base+"/system-assets/"+window.ID+"/preview", token, nil); w.Code != 403 || errorCode(t, w) != "SYSTEM_ASSETS_CLOSED" {
		t.Fatal("closed preview", w.Code, w.Body.String())
	}
	if w := h.call(identity.Merchant, "POST", base+"/system-assets/"+window.ID+"/selections", token, selection); w.Code != 403 || errorCode(t, w) != "SYSTEM_ASSETS_CLOSED" {
		t.Fatal("closed selection", w.Code, w.Body.String())
	}

	t.Setenv("SYSTEM_ASSETS_ENABLED", "true")
	open := h.call(identity.Merchant, "GET", base+"/system-assets?kind=image&q=%E7%AA%97", token, nil)
	if err := json.Unmarshal(open.Body.Bytes(), &page); open.Code != 200 || err != nil || !page.Open || len(page.Items) != 1 || page.Items[0].ID != window.ID {
		t.Fatal("open list", open.Code, open.Body.String())
	}
	if strings.Contains(open.Body.String(), "自制合成") || strings.Contains(open.Body.String(), "storage") {
		t.Fatal("merchant list exposed platform evidence or storage keys", open.Body.String())
	}
	preview := h.call(identity.Merchant, "GET", base+"/system-assets/"+window.ID+"/preview", token, nil)
	if preview.Code != 200 || preview.Header().Get("Content-Type") != "image/png" || preview.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("preview", preview.Code, preview.Header())
	}
	if w := h.call(identity.Merchant, "GET", base+"/system-assets/"+usableOnly.ID+"/preview", token, nil); w.Code != 403 || errorCode(t, w) != "SYSTEM_ASSET_NOT_PREVIEWABLE" {
		t.Fatal("preview without preview scope", w.Code, w.Body.String())
	}
	if w := h.call(identity.Merchant, "POST", base+"/system-assets/"+previewOnly.ID+"/selections", token, selection); w.Code != 403 || errorCode(t, w) != "SYSTEM_ASSET_NOT_USABLE" {
		t.Fatal("public preview granted original use", w.Code, w.Body.String())
	}
	first := h.call(identity.Merchant, "POST", base+"/system-assets/"+window.ID+"/selections", token, selection)
	if first.Code != 201 || !strings.Contains(first.Body.String(), window.FileID) {
		t.Fatal("selection", first.Code, first.Body.String())
	}
	if again := h.call(identity.Merchant, "POST", base+"/system-assets/"+window.ID+"/selections", token, selection); again.Code != 200 {
		t.Fatal("repeated selection", again.Code, again.Body.String())
	}

	_, outsiderToken, err := h.svc.Login(ctx, identity.Merchant, "outsider@example.test", adminTestPassword, "", "http")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{base + "/system-assets", base + "/system-assets/" + window.ID + "/preview", base + "/projects/" + project.ID + "/system-assets"} {
		if w := h.call(identity.Merchant, "GET", path, outsiderToken, nil); w.Code != 404 {
			t.Fatal("non-member reached", path, w.Code)
		}
	}
	if w := h.call(identity.Merchant, "POST", base+"/system-assets/"+window.ID+"/selections", outsiderToken, selection); w.Code != 404 {
		t.Fatal("non-member selected", w.Code)
	}
	admin := h.admin("ops@example.test", "merchant.read")
	if w := h.call(identity.Admin, "GET", base+"/system-assets", admin.token, nil); w.Code != 403 || errorCode(t, w) != "ORIGIN_REJECTED" {
		t.Fatal("admin host reached merchant system assets", w.Code, w.Body.String())
	}
	req := httptest.NewRequest("GET", base+"/system-assets/"+window.ID+"/preview", nil)
	req.Header.Set("Origin", "https://merchant.test")
	req.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Admin), Value: admin.token})
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	if w.Code != 401 {
		t.Fatal("admin session reached merchant preview", w.Code)
	}

	if _, err := lib.Archive(ctx, window.ID, "复核下架"); err != nil {
		t.Fatal(err)
	}
	if w := h.call(identity.Merchant, "GET", base+"/system-assets/"+window.ID+"/preview", token, nil); w.Code != 409 || errorCode(t, w) != "SYSTEM_ASSET_ARCHIVED" {
		t.Fatal("old preview address after archive", w.Code, w.Body.String())
	}
	if w := h.call(identity.Merchant, "POST", base+"/system-assets/"+window.ID+"/selections", token, selection); w.Code != 409 || errorCode(t, w) != "SYSTEM_ASSET_ARCHIVED" {
		t.Fatal("selection after archive", w.Code, w.Body.String())
	}
	refs := h.call(identity.Merchant, "GET", base+"/projects/"+project.ID+"/system-assets", token, nil)
	var read assets.ProjectSystemAssets
	if err := json.Unmarshal(refs.Body.Bytes(), &read); refs.Code != 200 || err != nil || len(read.Items) != 1 || read.Items[0].State != "archived" || len(read.Items[0].Alternatives) != 2 {
		t.Fatal("project read after archive", refs.Code, refs.Body.String())
	}
	for _, alt := range read.Items[0].Alternatives {
		if alt.ID != backup.ID && alt.ID != usableOnly.ID {
			t.Fatal("alternative is not a usable image", alt)
		}
	}
	licenses := h.call(identity.Merchant, "POST", base+"/projects/"+project.ID+"/license-checks", token, []byte(`{"expectedProjectRevision":"0"}`))
	if licenses.Code != 201 || !strings.Contains(licenses.Body.String(), `"result":"archived"`) || !strings.Contains(licenses.Body.String(), `"passed":false`) {
		t.Fatal("license check with an archived system asset", licenses.Code, licenses.Body.String())
	}

	for _, legacy := range []struct{ method, path string }{
		{"POST", base + "/system-assets/" + window.ID + "/archive"},
		{"POST", base + "/system-assets/" + window.ID + "/check"},
	} {
		if w := h.call(identity.Merchant, legacy.method, legacy.path, token, []byte(`{}`)); w.Code != 404 {
			t.Fatal("legacy workspace system asset route still served", legacy.path, w.Code)
		}
	}
	if w := h.call(identity.Merchant, "POST", base+"/system-assets", token, []byte(`{"versionId":"`+window.FileID+`","kind":"music","previewable":true}`)); w.Code != 405 {
		t.Fatal("merchant can still create system assets", w.Code, w.Body.String())
	}
}
