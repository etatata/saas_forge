package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"dianying.local/backend/internal/application"

	"dianying.local/backend/internal/assets"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

func TestProfileVersionAndProjectSnapshotRoutesKeepOldFacts(t *testing.T) {
	_, auth, transactions := authRouterWithTransactions(t)
	session, token, err := auth.Login(context.Background(), identity.Merchant, "owner@example.test", "a-local-test-passphrase", "", "profile-http")
	if err != nil {
		t.Fatal(err)
	}
	space, err := auth.WorkspaceService(session).EnsureWorkspace(context.Background(), kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
	if err != nil {
		t.Fatal(err)
	}
	store, err := assets.NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if err != nil {
		t.Fatal(err)
	}
	service := assets.New(application.AssetsConfig(auth, transactions, creationstore.NewService(transactions, nil)), store, uploadPNGValidator{}, nil)
	router := NewRouter(t, BuildOptions{Transactions: transactions, Identity: auth, Assets: service})
	csrf := auth.CSRFToken(identity.Merchant)
	call := func(method, path string, body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Origin", "https://merchant.test")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		req.Header.Set("Idempotency-Key", identity.NewID())
		req.AddCookie(&http.Cookie{Name: identity.CSRFName(identity.Merchant), Value: csrf})
		req.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Merchant), Value: token})
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		return out
	}
	base := "/api/v1/workspaces/" + space.ID
	created := call("POST", base+"/asset-profiles", []byte(`{"kind":"product","name":"测试咖啡"}`))
	if created.Code != 201 {
		t.Fatal(created.Code, created.Body.String())
	}
	var profile assets.Profile
	if json.Unmarshal(created.Body.Bytes(), &profile) != nil {
		t.Fatal("invalid profile")
	}
	version := call("POST", base+"/asset-profiles/"+profile.ID+"/versions", []byte(`{"expectedRevision":"0","files":[],"data":{"name":"测试咖啡","price":"10","currency":"CNY"}}`))
	if version.Code != 201 {
		t.Fatal(version.Code, version.Body.String())
	}
	var v1 assets.ProfileVersion
	_ = json.Unmarshal(version.Body.Bytes(), &v1)
	project, err := service.CreateProfileProject(context.Background(), session, space.ID, "测试项目", "profile-http-project")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := call("POST", base+"/asset-snapshots", []byte(`{"projectRef":"`+project.ID+`","expectedProjectRevision":"0","previousSnapshotId":"","confirmChanges":true,"profileId":"`+profile.ID+`","profileVersionId":"`+v1.ID+`"}`))
	if snapshot.Code != 201 {
		t.Fatal(snapshot.Code, snapshot.Body.String())
	}
	var snap assets.ProfileSnapshot
	_ = json.Unmarshal(snapshot.Body.Bytes(), &snap)
	version = call("POST", base+"/asset-profiles/"+profile.ID+"/versions", []byte(`{"expectedRevision":"1","files":[],"data":{"name":"测试咖啡","price":"12","currency":"CNY"}}`))
	if version.Code != 201 {
		t.Fatal(version.Code, version.Body.String())
	}
	var v2 assets.ProfileVersion
	_ = json.Unmarshal(version.Body.Bytes(), &v2)
	old := call("GET", base+"/asset-snapshots/"+snap.ID, nil)
	if old.Code != 200 {
		t.Fatal(old.Code, old.Body.String())
	}
	var oldSnap assets.ProfileSnapshot
	_ = json.Unmarshal(old.Body.Bytes(), &oldSnap)
	if oldSnap.ProfileVersionID != v1.ID {
		t.Fatal("old snapshot changed after profile update")
	}
	if v2.Revision != "2" || v1.Revision != "1" {
		t.Fatal("profile revision did not advance")
	}
	if got := call("GET", base+"/asset-profiles?kind=product", nil); got.Code != 200 {
		t.Fatal("profile list unavailable", got.Code, got.Body.String())
	}
	if got := call("GET", base+"/asset-profiles/"+profile.ID, nil); got.Code != 200 {
		t.Fatal("profile detail unavailable", got.Code)
	}
	if got := call("GET", base+"/projects/"+project.ID+"/profile-diff?profileId="+profile.ID+"&versionId="+v2.ID, nil); got.Code != 200 {
		t.Fatal("profile difference unavailable", got.Code, got.Body.String())
	}
	stale := call("POST", base+"/asset-profiles/"+profile.ID+"/versions", []byte(`{"expectedRevision":"1","files":[],"data":{"name":"测试咖啡","price":"13","currency":"CNY"}}`))
	if stale.Code != 409 {
		t.Fatal("stale profile revision", stale.Code, stale.Body.String())
	}
	long := strings.Repeat("长", 8000)
	body, _ := json.Marshal(map[string]any{"expectedRevision": "2", "files": []any{}, "data": map[string]string{"name": "测试咖啡", "description": long, "sellingPoints": long, "features": long}})
	if got := call("POST", base+"/asset-profiles/"+profile.ID+"/versions", body); got.Code != 201 {
		t.Fatal("contract-sized profile rejected", got.Code, got.Body.String())
	}
}
