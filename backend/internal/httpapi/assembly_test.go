package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/apiserver"
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/creation"
	creationstore "dianying.local/backend/internal/creation/store"
	"dianying.local/backend/internal/filevault"
	filevaultstore "dianying.local/backend/internal/filevault/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

// Rebinding an injected service in the router would silently replace its
// authorization capability with a different one supplied to the router.
func TestRouterPreservesExplicitAssetAuthorizationCapability(t *testing.T) {
	_, auth, transactions := authRouterWithTransactions(t)
	session, token, err := auth.Login(context.Background(), identity.Merchant, "owner@example.test", "a-local-test-passphrase", "", "assembly-preserves-capability")
	if err != nil {
		t.Fatal(err)
	}
	space, err := auth.WorkspaceService(session).EnsureWorkspace(context.Background(), kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
	if err != nil {
		t.Fatal(err)
	}
	objects, err := assets.NewLocalStore(t.TempDir() + "/private")
	if err != nil {
		t.Fatal(err)
	}
	service := assets.New(assets.Config{Transactions: func(context.Context, identity.Session, string, func(assets.Store) error) error {
		return kernel.ErrForbidden
	}}, objects, uploadPNGValidator{}, nil)
	dependencies, err := apiserver.BuildMerchantDependencies(apiserver.BuildOptions{Identity: auth, Transactions: transactions, Assets: service})
	if err != nil {
		t.Fatal(err)
	}
	router := validateContractResponses(t, apiserver.NewMerchantRouter(dependencies), "merchant")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/workspaces/"+space.ID+"/asset-profiles?kind=product", nil)
	req.Header.Set("Origin", "https://merchant.test")
	req.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Merchant), Value: token})
	out := httptest.NewRecorder()
	router.ServeHTTP(out, req)
	if out.Code != http.StatusForbidden {
		t.Fatalf("router replaced explicit authorization capability: status=%d body=%s", out.Code, out.Body.String())
	}
}

func TestAssembledCreationWithoutAssetsKeepsTextDocumentsAndRejectsReferences(t *testing.T) {
	_, auth, transactions := authRouterWithTransactions(t)
	ctx := context.Background()
	session, token, err := auth.Login(ctx, identity.Merchant, "owner@example.test", "a-local-test-passphrase", "", "assembly-no-assets")
	if err != nil {
		t.Fatal(err)
	}
	space, err := auth.WorkspaceService(session).EnsureWorkspace(ctx, kernel.Actor{Domain: session.IdentityDomain, UserID: session.UserID})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 17, 1, 2, 3, 0, time.UTC)
	dependencies, err := apiserver.BuildMerchantDependencies(apiserver.BuildOptions{Identity: auth, Transactions: transactions, DraftKey: []byte(strings.Repeat("D", 32)), Clock: func() time.Time { return at }})
	if err != nil {
		t.Fatal(err)
	}
	var project string
	version := kernel.NewID()
	err = transactions.WithWorkspaceTx(ctx, session, space.ID, func(tx *sql.Tx) error {
		var err error
		project, _, err = dependencies.Creation.CreateProject(ctx, creationstore.New(tx, creationstore.References{}), space.ID, session.UserID, "无素材的文本文档", "assembly-text-project")
		if err != nil {
			return err
		}
		// Ready metadata is sufficient for the reference-fact check. The missing
		// assets/license capability must still reject its use in a document.
		return filevaultstore.NewGeneratedStore(tx).InsertGenerated(ctx, filevault.GeneratedRecord{GeneratedIdentity: filevault.GeneratedIdentity{WorkspaceID: space.ID, CreatorID: session.UserID, FileID: kernel.NewID(), VersionID: version}, StorageKey: version, SHA256: strings.Repeat("a", 64), ByteSize: 1, Media: filevault.Media{Kind: "image", ContentType: "image/png", Width: 1, Height: 1, Streams: 1}, CreatedAt: at})
	})
	if err != nil {
		t.Fatal(err)
	}
	router := validateContractResponses(t, apiserver.NewMerchantRouter(dependencies), "merchant")
	path := "/api/v1/workspaces/" + space.ID + "/projects/" + project + "/storyboard/document"
	csrf := auth.CSRFToken(identity.Merchant)
	call := func(method, path string, body any) *httptest.ResponseRecorder {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://merchant.test")
		req.Header.Set("X-CSRF-Token", csrf)
		req.AddCookie(&http.Cookie{Name: identity.CookieName(identity.Merchant), Value: token})
		req.AddCookie(&http.Cookie{Name: identity.CSRFName(identity.Merchant), Value: csrf})
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		return out
	}
	content := creation.StoryboardContent{LicenseRegion: "CN", SchemaVersion: 1, Script: "商品展示", DurationMs: "3000", AspectRatio: "9:16", Resolution: "720p", Characters: []creation.StoryboardCharacter{}, AudioTracks: []creation.StoryboardAudio{}, Shots: []creation.StoryboardShot{{ID: "opening", Title: "开场", StartMs: "0", EndMs: "3000", Dialogue: "新品", CharacterIDs: []string{}}}}
	out := call("PUT", path, creation.DocumentWrite{ExpectedRevision: "0", ExpectedProjectRevision: "0", Content: content})
	if out.Code != 200 {
		t.Fatalf("text document unexpectedly requires asset runtime: %d %s", out.Code, out.Body.String())
	}
	var document creation.StoryboardDocument
	if err := json.Unmarshal(out.Body.Bytes(), &document); err != nil || !document.UpdatedAt.Equal(at) {
		t.Fatalf("creation did not retain the assembly clock: %+v %v", document, err)
	}
	if out = call("POST", path+"/confirm", creation.DocumentConfirmation{ExpectedRevision: "1", ExpectedProjectRevision: "0"}); out.Code != 200 {
		t.Fatalf("text confirmation failed: %d %s", out.Code, out.Body.String())
	}
	content.Shots[0].KeyframeVersionID = &version
	if out = call("PUT", path, creation.DocumentWrite{ExpectedRevision: "1", ExpectedProjectRevision: "0", Content: content}); out.Code != 503 {
		t.Fatalf("asset reference bypassed unavailable license capability: %d %s", out.Code, out.Body.String())
	}
	if out = call("GET", path, nil); out.Code != 200 {
		t.Fatal(out.Code, out.Body.String())
	}
	if err := json.Unmarshal(out.Body.Bytes(), &document); err != nil || document.Revision != "1" || !document.Confirmed || document.Content.Shots[0].KeyframeVersionID != nil {
		t.Fatalf("failed reference edit changed the confirmed document: %+v %v", document, err)
	}
}
