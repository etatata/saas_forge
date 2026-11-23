package httpapi

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"

	"dianying.local/backend/internal/assets"
	systemlibrarystore "dianying.local/backend/internal/assets/store/systemlibrary"
	"dianying.local/backend/internal/identity"
)

func TestSystemLibraryAdminTransactionsRejectRevocationAndLockWait(t *testing.T) {
	for _, mode := range []string{"before operation", "after lock wait"} {
		t.Run(mode, func(t *testing.T) {
			h, _, lib := systemAssetHarness(t)
			admin := h.admin("library-admin@example.test", "content.configure")
			asset := systemImage(t, lib, "受控资料", assets.SystemAssetScope{Browsable: true, Previewable: true, GenerationPurposes: []string{"marketing"}})
			bound := lib.ForAdmin(admin.session, "content.configure")
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			if _, err := bound.List(ctx); err != nil {
				t.Fatal(err)
			}
			lock, err := h.db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Rollback()
			if _, err := lock.ExecContext(ctx, `UPDATE admin_users SET permissions='[]'::jsonb WHERE id=$1`, admin.session.UserID); err != nil {
				t.Fatal(err)
			}
			if mode == "before operation" {
				if err := lock.Commit(); err != nil {
					t.Fatal(err)
				}
			}
			done := make(chan error, 1)
			go func() { _, err := bound.Archive(ctx, asset.ID, "安全停用"); done <- err }()
			if mode == "after lock wait" {
				waiting := false
				for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
					if err := h.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity a JOIN pg_locks l ON l.pid=a.pid WHERE a.wait_event_type='Lock' AND l.relation='admin_users'::regclass AND a.pid<>pg_backend_pid())`).Scan(&waiting); err != nil {
						t.Fatal(err)
					}
					if waiting {
						break
					}
					time.Sleep(5 * time.Millisecond)
				}
				if !waiting {
					t.Fatal("admin operation did not wait for authorization lock")
				}
				if err := lock.Commit(); err != nil {
					t.Fatal(err)
				}
			}
			if err := <-done; !errors.Is(err, identity.ErrForbidden) {
				t.Fatalf("revoked admin changed library: %v", err)
			}
			var status string
			var auditCount int
			if err := h.db.QueryRow(`SELECT status,(SELECT count(*) FROM identity_audit WHERE action='system_asset.archive' AND target_id=$1) FROM system_assets WHERE id=$1`, asset.ID).Scan(&status, &auditCount); err != nil || status != "active" || auditCount != 0 {
				t.Fatalf("revoked transaction persisted: %s %d %v", status, auditCount, err)
			}
		})
	}
}

type gatedSystemValidator struct {
	entered chan struct{}
	release chan struct{}
}

func (v gatedSystemValidator) Validate(ctx context.Context, path, mime string) (assets.Media, error) {
	close(v.entered)
	select {
	case <-v.release:
		return (uploadPNGValidator{}).Validate(ctx, path, mime)
	case <-ctx.Done():
		return assets.Media{}, ctx.Err()
	}
}

func TestSystemLibraryAdminImportRechecksPermissionAfterMediaValidation(t *testing.T) {
	h, _, lib := systemAssetHarness(t)
	admin := h.admin("import-admin@example.test", "content.configure")
	store, err := assets.NewLocalStore(t.TempDir() + "/private")
	if err != nil {
		t.Fatal(err)
	}
	validator := gatedSystemValidator{entered: make(chan struct{}), release: make(chan struct{})}
	lib = assets.NewSystemLibrary(assets.SystemLibraryConfig{AdminTransactions: systemlibrarystore.AdminTransactions(h.transactions), Store: store, Validator: validator}).ForAdmin(admin.session, "content.configure")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	input, raw := systemLibraryImport(t)
	done := make(chan error, 1)
	go func() { _, err := lib.Import(ctx, input, bytes.NewReader(raw)); done <- err }()
	select {
	case <-validator.entered:
	case <-ctx.Done():
		t.Fatal("import did not reach media validation")
	}
	if _, err := h.db.ExecContext(ctx, `UPDATE admin_users SET permissions='[]'::jsonb WHERE id=$1`, admin.session.UserID); err != nil {
		t.Fatal(err)
	}
	close(validator.release)
	if err := <-done; !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("revoked admin import persisted: %v", err)
	}
	var count int
	if err := h.db.QueryRow(`SELECT (SELECT count(*) FROM system_assets)+(SELECT count(*) FROM system_asset_files)+(SELECT count(*) FROM system_asset_versions)+(SELECT count(*) FROM identity_audit WHERE action='system_asset.import')`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("revoked import left file, asset, version or audit: %d %v", count, err)
	}
}

func systemLibraryImport(t *testing.T) (assets.SystemAssetImport, []byte) {
	t.Helper()
	var raw bytes.Buffer
	if err := png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 6, 6))); err != nil {
		t.Fatal(err)
	}
	return assets.SystemAssetImport{Name: "合成图片", Kind: "image", ContentType: "image/png", RightsBasis: "synthetic", EvidenceRef: "test:library", Scope: assets.SystemAssetScope{Browsable: true, Previewable: true, GenerationPurposes: []string{"marketing"}}}, raw.Bytes()
}

func TestSystemLibraryAdminAuditFailuresRollbackAllFacts(t *testing.T) {
	h, _, lib := systemAssetHarness(t)
	admin := h.admin("audit-admin@example.test", "content.configure", "content.publish")
	asset := systemImage(t, lib, "初始版本", assets.SystemAssetScope{Browsable: true, Previewable: true, GenerationPurposes: []string{"marketing"}})
	draftAsset := systemImage(t, lib, "草稿回滚", asset.Scope)
	version := assets.SystemAssetVersionDraft{Name: "新版", Kind: "image", FileID: asset.FileID, Scope: asset.Scope, License: map[string]any{"rightsBasis": "synthetic", "evidenceRef": "test:version"}}
	draftID, err := lib.ForAdmin(admin.session, "content.configure").CreateVersion(context.Background(), asset.ID, version)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Exec(`CREATE FUNCTION reject_library_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action LIKE 'system_asset.%' THEN RAISE EXCEPTION 'test library audit unavailable'; END IF; RETURN NEW; END $$; CREATE TRIGGER reject_library_audit BEFORE INSERT ON identity_audit FOR EACH ROW EXECUTE FUNCTION reject_library_audit()`); err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		t.Helper()
		var state string
		if err := h.db.QueryRow(`SELECT jsonb_build_object('assets',(SELECT jsonb_agg(to_jsonb(a) ORDER BY id) FROM system_assets a),'versions',(SELECT jsonb_agg(to_jsonb(v) ORDER BY id) FROM system_asset_versions v),'files',(SELECT jsonb_agg(to_jsonb(f) ORDER BY id) FROM system_asset_files f),'audits',(SELECT jsonb_agg(to_jsonb(a) ORDER BY id) FROM identity_audit a))::text`).Scan(&state); err != nil {
			t.Fatal(err)
		}
		return state
	}
	before := snapshot()
	ctx := context.Background()
	configure := lib.ForAdmin(admin.session, "content.configure")
	publish := lib.ForAdmin(admin.session, "content.publish")
	input, raw := systemLibraryImport(t)
	for _, operation := range []struct {
		name string
		run  func() error
	}{
		{"import", func() error { _, err := configure.Import(ctx, input, bytes.NewReader(raw)); return err }},
		{"draft", func() error { _, err := configure.CreateVersion(ctx, draftAsset.ID, version); return err }},
		{"publish", func() error { _, err := publish.PublishVersion(ctx, asset.ID, draftID, "发布"); return err }},
		{"scope", func() error {
			_, err := configure.UpdateScope(ctx, asset.ID, assets.SystemAssetScope{Browsable: true})
			return err
		}},
		{"listing", func() error { _, err := publish.SetListing(ctx, asset.ID, false, 2, "普通下架"); return err }},
		{"archive", func() error { _, err := publish.Archive(ctx, asset.ID, "安全停用"); return err }},
	} {
		t.Run(operation.name, func(t *testing.T) {
			if err := operation.run(); err == nil || !strings.Contains(err.Error(), "test library audit unavailable") {
				t.Fatalf("expected audit failure: %v", err)
			}
			if after := snapshot(); after != before {
				t.Fatal("audit failure changed asset, version, file or audit facts")
			}
		})
	}
}
