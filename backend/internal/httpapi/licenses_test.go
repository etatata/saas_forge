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
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/application"

	"dianying.local/backend/internal/assets"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

func TestCharacterLicenseAndProjectCheckRoutes(t *testing.T) {
	_, auth, transactions := authRouterWithTransactions(t)
	ctx := context.Background()
	session, token, err := auth.Login(ctx, identity.Merchant, "owner@example.test", "a-local-test-passphrase", "", "license-http")
	if err != nil {
		t.Fatal(err)
	}
	space, err := auth.WorkspaceService(session).EnsureWorkspace(ctx, kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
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
	call := func(method, path, body string, headers ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Origin", "https://merchant.test")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", csrf)
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		req.AddCookie(&http.Cookie{Name: identity.CSRFName(identity.Merchant), Value: csrf})
		req.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Merchant), Value: token})
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		return out
	}
	ready := func(key string, shade uint8) string {
		img := image.NewRGBA(image.Rect(0, 0, 12, 12))
		img.Pix[0] = shade
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b.Bytes())
		u, err := service.Create(ctx, session, space.ID, assets.Input{Name: key + ".png", ContentType: "image/png", ByteSize: int64(b.Len()), SHA256: hex.EncodeToString(sum[:]), RightsBasis: "synthetic"}, key)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.Put(ctx, session, space.ID, u.ID, bytes.NewReader(b.Bytes())); err != nil {
			t.Fatal(err)
		}
		if _, err := service.Complete(ctx, session, space.ID, u.ID); err != nil {
			t.Fatal(err)
		}
		return u.VersionID
	}
	base := "/api/v1/workspaces/" + space.ID
	portrait := ready("portrait", 1)
	created := call("POST", base+"/characters", `{"name":"店员小岚","imageFileVersionId":"`+portrait+`","voiceFileVersionId":null}`, "Idempotency-Key", "character-1")
	if created.Code != 201 {
		t.Fatal(created.Code, created.Body.String())
	}
	var character assets.Character
	_ = json.Unmarshal(created.Body.Bytes(), &character)
	if replay := call("POST", base+"/characters", `{"name":"店员小岚","imageFileVersionId":"`+portrait+`","voiceFileVersionId":null}`, "Idempotency-Key", "character-1"); replay.Code != 201 || !strings.Contains(replay.Body.String(), character.ID) {
		t.Fatal(replay.Code, replay.Body.String())
	}
	if stale := call("POST", base+"/characters/"+character.ID+"/versions", `{"expectedRevision":"2","name":"小岚","imageFileVersionId":"`+portrait+`","voiceFileVersionId":null}`); stale.Code != 409 {
		t.Fatal(stale.Code, stale.Body.String())
	}
	preview := call("GET", base+"/characters/"+character.ID+"/files/"+portrait+"/preview", "")
	if preview.Code != 200 || preview.Header().Get("Cache-Control") != "no-store" || preview.Header().Get("Content-Type") != "image/png" {
		t.Fatal(preview.Code, preview.Header())
	}
	now := time.Now().UTC()
	license := func(subjectType, subject string) string {
		return `{"subjectType":"` + subjectType + `","subjectId":"` + subject + `","rightsBasis":"self_owned","purpose":"marketing","scope":"workspace","region":"CN","startsAt":"` + now.Add(-time.Hour).Format(time.RFC3339) + `","expiresAt":"` + now.Add(time.Hour).Format(time.RFC3339) + `","evidenceRef":"合同-001"}`
	}
	if invalid := call("POST", base+"/asset-licenses", strings.Replace(license("character", character.ID), `"marketing"`, `"generation"`, 1)); invalid.Code != 400 {
		t.Fatal(invalid.Code, invalid.Body.String())
	}
	granted := call("POST", base+"/asset-licenses", license("character", character.ID), "Idempotency-Key", "license-1")
	if granted.Code != 201 || !strings.Contains(granted.Body.String(), `"state":"valid"`) {
		t.Fatal(granted.Code, granted.Body.String())
	}
	var lic assets.License
	_ = json.Unmarshal(granted.Body.Bytes(), &lic)
	detail := call("GET", base+"/characters/"+character.ID, "")
	if detail.Code != 200 || !strings.Contains(detail.Body.String(), lic.ID) {
		t.Fatal(detail.Code, detail.Body.String())
	}
	if list := call("GET", base+"/characters?q=小岚", ""); list.Code != 200 || !strings.Contains(list.Body.String(), character.ID) {
		t.Fatal(list.Code, list.Body.String())
	}

	project, err := service.CreateProfileProject(ctx, session, space.ID, "春季活动", "license-http-project")
	if err != nil {
		t.Fatal(err)
	}
	pbase := base + "/projects/" + project.ID
	unlicensed := ready("unlicensed", 2)
	blocked := call("POST", pbase+"/license-requirements", `{"subjectType":"file","subjectId":"`+unlicensed+`","purpose":"marketing","region":"CN"}`)
	if blocked.Code != 409 || !strings.Contains(blocked.Body.String(), `"code":"LICENSE_BLOCKED"`) || !strings.Contains(blocked.Body.String(), `"result":"missing"`) {
		t.Fatal(blocked.Code, blocked.Body.String())
	}
	added := call("POST", pbase+"/license-requirements", `{"subjectType":"character","subjectId":"`+character.ID+`","purpose":"marketing","region":"CN"}`)
	if added.Code != 200 || !strings.Contains(added.Body.String(), `"state":"none"`) {
		t.Fatal(added.Code, added.Body.String())
	}
	checked := call("POST", pbase+"/license-checks", `{"expectedProjectRevision":"0"}`)
	if checked.Code != 201 || !strings.Contains(checked.Body.String(), `"passed":true`) {
		t.Fatal(checked.Code, checked.Body.String())
	}
	var check assets.ProjectLicenseCheck
	_ = json.Unmarshal(checked.Body.Bytes(), &check)
	if stale := call("POST", pbase+"/license-checks/"+check.ID+"/confirm", `{"expectedProjectRevision":"1"}`); stale.Code != 409 {
		t.Fatal(stale.Code, stale.Body.String())
	}
	if confirmed := call("POST", pbase+"/license-checks/"+check.ID+"/confirm", `{"expectedProjectRevision":"0"}`); confirmed.Code != 200 || !strings.Contains(confirmed.Body.String(), `"confirmedAt":"`) {
		t.Fatal(confirmed.Code, confirmed.Body.String())
	}
	if status := call("GET", pbase+"/licenses", ""); status.Code != 200 || !strings.Contains(status.Body.String(), `"state":"confirmed"`) {
		t.Fatal(status.Code, status.Body.String())
	}
	if revoked := call("POST", base+"/asset-licenses/"+lic.ID+"/revoke", ""); revoked.Code != 204 {
		t.Fatal(revoked.Code, revoked.Body.String())
	}
	if again := call("POST", pbase+"/license-checks", `{"expectedProjectRevision":"0"}`); again.Code != 201 || !strings.Contains(again.Body.String(), `"result":"revoked"`) {
		t.Fatal(again.Code, again.Body.String())
	}
	if removed := call("POST", pbase+"/license-requirements/remove", `{"subjectType":"character","subjectId":"`+character.ID+`","purpose":"marketing","region":"CN"}`); removed.Code != 200 || !strings.Contains(removed.Body.String(), `"state":"stale"`) {
		t.Fatal(removed.Code, removed.Body.String())
	}
	if project := call("GET", pbase, ""); project.Code != 200 || !strings.Contains(project.Body.String(), `"requiredConfirmations":["licenses"]`) {
		t.Fatal(project.Code, project.Body.String())
	}

	req := httptest.NewRequest("POST", base+"/asset-licenses", strings.NewReader(license("character", character.ID)))
	req.Header.Set("Origin", "https://merchant.test")
	req.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Merchant), Value: token})
	missingCSRF := httptest.NewRecorder()
	router.ServeHTTP(missingCSRF, req)
	if missingCSRF.Code != 403 || !strings.Contains(missingCSRF.Body.String(), "CSRF") {
		t.Fatal(missingCSRF.Code, missingCSRF.Body.String())
	}
	anonymous := httptest.NewRecorder()
	anonymousReq := httptest.NewRequest("GET", base+"/characters", nil)
	anonymousReq.Header.Set("Origin", "https://merchant.test")
	router.ServeHTTP(anonymous, anonymousReq)
	if anonymous.Code != 401 {
		t.Fatal(anonymous.Code, anonymous.Body.String())
	}
}
