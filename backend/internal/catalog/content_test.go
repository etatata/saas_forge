package catalog

import (
	"context"
	"dianying.local/backend/internal/catalog/catalogtest"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"errors"
	"testing"
	"time"
)

// T42: content publishers cannot bypass skill availability, licensing, revisions
// or immutable history. A second publication only changes the current pointer.
func TestContentPublicationGatesAndHistory(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.admin("content@example.test", "content.read", "content.configure", "content.publish", identity.PermissionSkillPublish)
	f.chain(admin, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	ids, err := catalogtest.PublishSkill(ctx, f.db, admin.UserID, "content_skill", "marketing_video")
	if err != nil {
		t.Fatal(err)
	}

	draft := ContentDraft{Title: map[string]string{"zh-CN": "模板"}, Category: "template", SkillID: ids.SkillID, SkillVersionID: ids.VersionID}
	d, err := f.svc.CreateContent(ctx, admin, "sample_template", draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishContent(ctx, admin, d.ID, d.Revision, d.Latest.ID, "首次发布"); !errors.Is(err, ErrPublishBlocked) {
		t.Fatalf("missing license published: %v", err)
	}
	draft.License = ContentLicense{RightsBasis: "synthetic", EvidenceRef: "evidence:content", Purposes: []string{"marketing"}, ValidFrom: f.now.Add(-time.Hour), ValidUntil: f.now.Add(time.Hour)}
	d, err = f.svc.SaveContent(ctx, admin, d.ID, d.Revision, draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE platform_skills SET status='disabled' WHERE id=$1`, ids.SkillID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishContent(ctx, admin, d.ID, d.Revision, d.Latest.ID, "技能停用"); !errors.Is(err, ErrPublishBlocked) {
		t.Fatalf("disabled skill published: %v", err)
	}
	if _, err = f.db.Exec(`UPDATE platform_skills SET status='active' WHERE id=$1`, ids.SkillID); err != nil {
		t.Fatal(err)
	}
	// 用独立模板制造父 head 不一致，保留计数器不得减少的数据库保护。
	broken, err := f.svc.CreateContent(ctx, admin, "head_conflict_template", draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.db.Exec(`UPDATE platform_templates SET latest_version=latest_version+1 WHERE id=$1`, broken.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = f.svc.PublishContent(ctx, admin, broken.ID, broken.Revision, broken.Latest.ID, "父版本冲突"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("head mismatch published: %v", err)
	}

	d, err = f.svc.PublishContent(ctx, admin, d.ID, d.Revision, d.Latest.ID, "首次发布")
	if err != nil {
		t.Fatal(err)
	}
	first := d.Latest.ID
	d, err = f.svc.SetContentListing(ctx, admin, d.ID, d.Revision, false, 4, "暂时下架")
	if err != nil {
		t.Fatal(err)
	}
	if d.Listed || d.PublishedID == nil || *d.PublishedID != first {
		t.Fatalf("unlist rewrote publication: %+v", d)
	}
	if _, err = f.svc.SaveContent(ctx, admin, d.ID, "1", draft); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("stale edit: %v", err)
	}
	draft.Title["zh-CN"] = "新版"
	d, err = f.svc.SaveContent(ctx, admin, d.ID, d.Revision, draft)
	if err != nil {
		t.Fatal(err)
	}
	d, err = f.svc.PublishContent(ctx, admin, d.ID, d.Revision, d.Latest.ID, "新版发布")
	if err != nil {
		t.Fatal(err)
	}
	var old string
	if err = f.db.QueryRow(`SELECT title->>'zh-CN' FROM platform_template_versions WHERE id=$1`, first).Scan(&old); err != nil || old != "模板" {
		t.Fatalf("old version=%s %v", old, err)
	}
	var n int
	if err = f.db.QueryRow(`SELECT count(*) FROM identity_audit WHERE target_id=$1 AND action LIKE 'content.%'`, d.ID).Scan(&n); err != nil || n < 6 {
		t.Fatalf("audit=%d %v", n, err)
	}
	reader := f.admin("content-reader@example.test", "content.read")
	if _, err = f.svc.CreateContent(ctx, reader, "unauthorized_template", draft); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("read-only create: %v", err)
	}
}

// The asset owner determines whether an exact platform file can be used by a
// template; a prior usable result cannot survive a later purpose revocation.
func TestContentPublicationRechecksOwnedPlatformFileUsage(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	admin := f.admin("content-assets@example.test", "content.read", "content.configure", "content.publish", identity.PermissionSkillPublish)
	f.chain(admin, catalogtest.Chain{Capability: "video.image_to_video", CapabilityPublished: true, Route: true, Price: true})
	ids, err := catalogtest.PublishSkill(ctx, f.db, admin.UserID, "asset_content_skill", "marketing_video")
	if err != nil {
		t.Fatal(err)
	}
	file, asset := kernel.NewID(), kernel.NewID()
	if _, err := f.db.Exec(`INSERT INTO system_asset_files(id,provider,storage_key,content_type,sha256,byte_size,media,policy_version,created_at) VALUES($1,'local-development',$2,'image/png',repeat('b',64),4,'{"kind":"image"}','dev-media-v1',$3)`, file, kernel.NewID(), *f.now); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO system_assets(id,name,kind,file_id,rights_basis,evidence_ref,browsable,previewable,generation_purposes,created_by,created_at,updated_at) VALUES($1,'template source','image',$2,'synthetic','synthetic-template-reference',false,false,ARRAY['marketing'],'test:operator',$3,$3)`, asset, file, *f.now); err != nil {
		t.Fatal(err)
	}
	draft := ContentDraft{Title: map[string]string{"zh-CN": "素材模板"}, Category: "template", SkillID: ids.SkillID, SkillVersionID: ids.VersionID, AssetFileIDs: []string{file}, License: ContentLicense{RightsBasis: "synthetic", EvidenceRef: "evidence:content-assets", Purposes: []string{"marketing"}, ValidFrom: f.now.Add(-time.Hour), ValidUntil: f.now.Add(time.Hour)}}
	content, err := f.svc.CreateContent(ctx, admin, "owned_asset_template", draft)
	if err != nil {
		t.Fatal(err)
	}
	published, err := f.svc.PublishContent(ctx, admin, content.ID, content.Revision, content.Latest.ID, "首次素材发布")
	if err != nil || published.PublishedID == nil {
		t.Fatal("active marketing file was rejected", err)
	}
	draft.Title["zh-CN"] = "素材模板新版"
	next, err := f.svc.SaveContent(ctx, admin, content.ID, published.Revision, draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`UPDATE system_assets SET generation_purposes='{}' WHERE id=$1`, asset); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PublishContent(ctx, admin, content.ID, next.Revision, next.Latest.ID, "用途撤销后发布"); !errors.Is(err, ErrPublishBlocked) {
		t.Fatalf("revoked asset purpose remained publishable: %v", err)
	}
	var head string
	if err := f.db.QueryRow(`SELECT published_version_id::text FROM platform_templates WHERE id=$1`, content.ID).Scan(&head); err != nil || head != *published.PublishedID {
		t.Fatal("rejected publication changed the existing head", head, err)
	}
}
