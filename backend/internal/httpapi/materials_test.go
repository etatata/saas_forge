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
	"path/filepath"
	"testing"

	"dianying.local/backend/internal/application"

	"dianying.local/backend/internal/assets"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

func TestMaterialRoutesRetainFailedItemsAndBindPreviewToExactVersion(t *testing.T) {
	_, auth, transactions := authRouterWithTransactions(t)
	ctx := context.Background()
	session, token, err := auth.Login(ctx, identity.Merchant, "owner@example.test", "a-local-test-passphrase", "", "materials-http")
	if err != nil {
		t.Fatal(err)
	}
	space, err := auth.WorkspaceService(session).EnsureWorkspace(ctx, kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
	if err != nil {
		t.Fatal(err)
	}
	local, err := assets.NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if err != nil {
		t.Fatal(err)
	}
	service := assets.New(application.AssetsConfig(auth, transactions, creationstore.NewService(transactions, nil)), local, uploadPNGValidator{}, nil)
	router := NewRouter(t, BuildOptions{Transactions: transactions, Identity: auth, Assets: service})
	csrf := auth.CSRFToken(identity.Merchant)
	call := func(method, path string, body []byte, authenticated bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Origin", "https://merchant.test")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		req.Header.Set("Idempotency-Key", "materials-"+method+path)
		req.AddCookie(&http.Cookie{Name: identity.CSRFName(identity.Merchant), Value: csrf})
		if authenticated {
			req.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Merchant), Value: token})
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		return out
	}
	base := "/api/v1/workspaces/" + space.ID
	if got := call("GET", base+"/assets?limit=10", nil, true); got.Code != 200 {
		t.Fatalf("material list unavailable: %d %s", got.Code, got.Body.String())
	}
	var data bytes.Buffer
	if err = png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 18, 12))); err != nil {
		t.Fatal(err)
	}
	upload := func(raw []byte, key string) assets.Upload {
		sum := sha256.Sum256(raw)
		u, err := service.Create(ctx, session, space.ID, assets.Input{Name: key + ".png", ContentType: "image/png", ByteSize: int64(len(raw)), SHA256: hex.EncodeToString(sum[:]), RightsBasis: "synthetic"}, key)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = service.Put(ctx, session, space.ID, u.ID, bytes.NewReader(raw)); err != nil {
			t.Fatal(err)
		}
		if _, err = service.Complete(ctx, session, space.ID, u.ID); err != nil {
			t.Fatal(err)
		}
		return u
	}
	good := upload(data.Bytes(), "valid")
	bad := upload([]byte("disguised invalid media"), "invalid")
	firstPage := call("GET", base+"/assets?limit=1", nil, true)
	var limited struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		NextCursor *string `json:"nextCursor"`
	}
	if json.Unmarshal(firstPage.Body.Bytes(), &limited) != nil || len(limited.Items) != 1 || limited.NextCursor == nil {
		t.Fatal("material list silently truncated results", firstPage.Body.String())
	}
	firstID := limited.Items[0].ID
	secondPage := call("GET", base+"/assets?limit=1&cursor="+*limited.NextCursor, nil, true)
	if json.Unmarshal(secondPage.Body.Bytes(), &limited) != nil || len(limited.Items) != 1 || limited.Items[0].ID == firstID || limited.NextCursor != nil {
		t.Fatal("material cursor did not return the remaining item", secondPage.Body.String())
	}
	list := call("GET", base+"/assets?kind=image", nil, true)
	var page struct {
		Items []struct {
			ID    string `json:"id"`
			State string `json:"state"`
		} `json:"items"`
	}
	if err = json.Unmarshal(list.Body.Bytes(), &page); err != nil || len(page.Items) != 2 {
		t.Fatal("partial failure lost successful or rejected item", list.Code, list.Body.String(), err)
	}
	if got := call("POST", base+"/uploads/"+bad.ID+"/purpose", []byte(`{"purpose":"marketing"}`), true); got.Code != 409 {
		t.Fatal("rejected asset accepted for use", got.Code)
	}
	folder := call("POST", base+"/asset-folders", []byte(`{"name":"上新活动"}`), true)
	var created struct {
		ID string `json:"id"`
	}
	if folder.Code != 201 || json.Unmarshal(folder.Body.Bytes(), &created) != nil || created.ID == "" {
		t.Fatal("folder unavailable", folder.Code, folder.Body.String())
	}
	body, _ := json.Marshal(map[string]any{"expectedRevision": "0", "folderId": created.ID, "tags": []string{"促销"}})
	if got := call("PATCH", base+"/uploads/"+good.ID+"/organization", body, true); got.Code != 200 {
		t.Fatal("organization unavailable", got.Code, got.Body.String())
	}
	if got := call("PATCH", base+"/uploads/"+good.ID+"/organization", body, true); got.Code != 409 {
		t.Fatal("stale organization revision overwritten", got.Code)
	}
	current := call("GET", base+"/uploads/"+good.ID, nil, true)
	var organization struct {
		Name     string  `json:"name"`
		Revision string  `json:"organizationRevision"`
		Folder   *string `json:"folderId"`
	}
	if json.Unmarshal(current.Body.Bytes(), &organization) != nil || organization.Revision != "1" || organization.Name != "valid.png" || organization.Folder == nil || *organization.Folder != created.ID {
		t.Fatal("current material did not expose editable organization", current.Body.String())
	}
	body, _ = json.Marshal(map[string]any{"expectedRevision": organization.Revision, "folderId": created.ID, "tags": []string{"促销", "新品"}})
	updated := call("PATCH", base+"/uploads/"+good.ID+"/organization", body, true)
	if updated.Code != 200 || json.Unmarshal(updated.Body.Bytes(), &organization) != nil || organization.Revision != "2" {
		t.Fatal("second organization edit could not use current revision", updated.Code, updated.Body.String())
	}
	filtered := call("GET", base+"/assets?folderId="+created.ID+"&tag=促销&state=ready", nil, true)
	if json.Unmarshal(filtered.Body.Bytes(), &page) != nil || len(page.Items) != 1 || page.Items[0].ID != good.ID {
		t.Fatal("folder/tag/state filters did not agree", filtered.Body.String())
	}
	preview := base + "/uploads/" + good.ID + "/preview?versionId=" + good.VersionID
	if got := call("GET", preview, nil, false); got.Code != 401 {
		t.Fatal("unauthenticated preview allowed", got.Code)
	}
	if got := call("GET", preview, nil, true); got.Code != 200 || !bytes.Equal(got.Body.Bytes(), data.Bytes()) || got.Header().Get("Cache-Control") != "no-store" || got.Header().Get("Content-Type") != "image/png" {
		t.Fatal("private preview did not return exact bytes", got.Code)
	}
	if got := call("GET", base+"/uploads/"+good.ID+"/preview?versionId="+bad.VersionID, nil, true); got.Code != 409 {
		t.Fatal("preview silently changed requested version", got.Code)
	}
	if got := call("GET", base+"/uploads/"+bad.ID+"/preview?versionId="+bad.VersionID, nil, true); got.Code != 409 {
		t.Fatal("invalid media previewed", got.Code)
	}
	if got := call("POST", base+"/uploads/"+good.ID+"/purpose", []byte(`{"purpose":"marketing"}`), true); got.Code != 200 {
		t.Fatal("ready purpose selection failed", got.Code, got.Body.String())
	}
}
