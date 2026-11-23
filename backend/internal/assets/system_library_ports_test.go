package assets

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/identity"
)

const systemMemoryFile = "11111111-1111-1111-1111-111111111111"

type systemMemory struct {
	asset        PlatformSystemAsset
	versions     map[string]facts.SystemAssetVersion
	files        map[string]filevault.PlatformFile
	audits       []json.RawMessage
	auditErr     error
	adminAllowed bool
}

func (m *systemMemory) RegisterPlatformFile(_ context.Context, f filevault.PlatformFile, _ time.Time) (string, error) {
	m.files[systemMemoryFile] = f
	return systemMemoryFile, nil
}
func (m *systemMemory) InsertAsset(_ context.Context, id, file string, in SystemAssetImport, scope SystemAssetScope, operator string, at time.Time) error {
	f := m.files[file]
	m.asset = PlatformSystemAsset{ID: id, Name: in.Name, Kind: in.Kind, FileID: file, ContentType: in.ContentType, SHA256: f.SHA256(), ByteSize: f.ByteSize(), Media: Media{Kind: "audio", ContentType: "audio/wav", Streams: 1}, RightsBasis: in.RightsBasis, EvidenceRef: in.EvidenceRef, Scope: scope, Status: "active", Listed: true, Revision: 1, CreatedBy: operator, CreatedAt: at}
	versionID := identity.NewID()
	m.versions[versionID] = facts.SystemAssetVersion{Version: 1, State: "published"}
	m.asset.LatestVersion = 1
	m.asset.LatestVersionID = &versionID
	m.asset.PublishedVersionID = &versionID
	return nil
}
func (m *systemMemory) ReadAsset(_ context.Context, id string, _ bool) (PlatformSystemAsset, error) {
	if m.asset.ID != id {
		return PlatformSystemAsset{}, identity.ErrNotFound
	}
	return m.asset, nil
}
func (m *systemMemory) Audit(_ context.Context, operator string, target any, action string, details map[string]any) error {
	if m.auditErr != nil {
		return m.auditErr
	}
	raw, err := json.Marshal(map[string]any{"operator": operator, "target": target, "action": action, "details": details})
	if err == nil {
		m.audits = append(m.audits, raw)
	}
	return err
}
func (m *systemMemory) UpdateScope(_ context.Context, _ string, scope SystemAssetScope, _ time.Time) error {
	m.asset.Scope = scope
	return nil
}
func (m *systemMemory) SetListing(_ context.Context, _ string, listed bool, order int, _ time.Time) error {
	m.asset.Listed = listed
	m.asset.SortOrder = order
	m.asset.Revision++
	return nil
}
func (m *systemMemory) ReadActiveHead(_ context.Context, id string) (int, error) {
	if m.asset.ID != id || m.asset.Status != "active" {
		return 0, identity.ErrNotFound
	}
	return m.asset.LatestVersion, nil
}
func (m *systemMemory) InsertVersion(_ context.Context, id, _ string, version int, _ SystemAssetVersionDraft, _, _ json.RawMessage, _ string, _ time.Time) error {
	m.versions[id] = facts.SystemAssetVersion{Version: version, State: "draft"}
	m.asset.LatestVersionID = &id
	return nil
}
func (m *systemMemory) ReadVersion(_ context.Context, asset, id string) (facts.SystemAssetVersion, error) {
	if asset != m.asset.ID {
		return facts.SystemAssetVersion{}, identity.ErrNotFound
	}
	v, ok := m.versions[id]
	if !ok {
		return v, identity.ErrNotFound
	}
	return v, nil
}
func (m *systemMemory) PublishVersion(_ context.Context, id, _ string, _ time.Time) error {
	v := m.versions[id]
	v.State = "published"
	m.versions[id] = v
	return nil
}
func (m *systemMemory) AdvancePublishedHead(_ context.Context, _, id string, version int, _ time.Time) error {
	m.asset.PublishedVersionID = &id
	m.asset.LatestVersion = version
	m.asset.Revision++
	return nil
}
func (m *systemMemory) Archive(_ context.Context, _, reason, operator string, at time.Time) error {
	m.asset.Status = "archived"
	m.asset.ArchivedAt = &at
	m.asset.ArchiveReason = &reason
	m.asset.ArchivedBy = &operator
	return nil
}
func (m *systemMemory) ListAssets(context.Context) ([]PlatformSystemAsset, error) {
	if m.asset.ID == "" {
		return []PlatformSystemAsset{}, nil
	}
	return []PlatformSystemAsset{m.asset}, nil
}
func (m *systemMemory) transaction(_ context.Context, fn func(SystemLibraryStore) error) error {
	asset := m.asset
	versions := map[string]facts.SystemAssetVersion{}
	for k, v := range m.versions {
		versions[k] = v
	}
	files := map[string]filevault.PlatformFile{}
	for k, v := range m.files {
		files[k] = v
	}
	audits := append([]json.RawMessage{}, m.audits...)
	err := fn(m)
	if err != nil {
		m.asset = asset
		m.versions = versions
		m.files = files
		m.audits = audits
	}
	return err
}
func memorySystemLibrary(t *testing.T) (*SystemLibrary, *systemMemory) {
	t.Helper()
	store, err := NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if err != nil {
		t.Fatal(err)
	}
	m := &systemMemory{versions: map[string]facts.SystemAssetVersion{}, files: map[string]filevault.PlatformFile{}, adminAllowed: true}
	lib := NewSystemLibrary(SystemLibraryConfig{Transactions: m.transaction, AdminTransactions: func(ctx context.Context, session identity.Session, permission string, fn func(SystemLibraryStore) error) error {
		if !m.adminAllowed || session.UserID != "admin-actor" || permission != "content.configure" {
			return identity.ErrForbidden
		}
		return m.transaction(ctx, fn)
	}, Store: store, Validator: fixtureValidator{}, Operator: " operator:test ", Now: func() time.Time { return time.Date(2026, 11, 11, 1, 2, 3, 1234, time.UTC) }})
	return lib, m
}
func memorySystemInput() SystemAssetImport {
	return SystemAssetImport{Name: " 合成音乐 ", Kind: "music", ContentType: "audio/wav", RightsBasis: "synthetic", EvidenceRef: " evidence:self ", Scope: SystemAssetScope{Browsable: true, GenerationPurposes: []string{"marketing", "marketing"}}}
}
func TestSystemLibraryImportAndRejectionAuditRemainAtomicWithoutSQL(t *testing.T) {
	ctx := context.Background()
	lib, m := memorySystemLibrary(t)
	in := memorySystemInput()
	invalid := in
	invalid.RightsBasis = "licensed_external"
	if _, err := lib.Import(ctx, invalid, bytes.NewReader(systemWAV())); !errors.Is(err, identity.ErrInvalid) {
		t.Fatalf("invalid rights accepted: %v", err)
	}
	if len(m.files) != 0 || len(m.audits) != 0 {
		t.Fatal("invalid declaration persisted")
	}
	if _, err := lib.Import(ctx, in, bytes.NewReader([]byte("not audio"))); !errors.Is(err, ErrMediaInvalid) {
		t.Fatalf("bad media accepted: %v", err)
	}
	if len(m.files) != 0 || m.asset.ID != "" || len(m.audits) != 1 {
		t.Fatal("rejected media must only write rejection audit")
	}
	m.auditErr = errors.New("audit unavailable")
	if _, err := lib.Import(ctx, in, bytes.NewReader(systemWAV())); !errors.Is(err, m.auditErr) {
		t.Fatalf("audit failure: %v", err)
	}
	if len(m.files) != 0 || m.asset.ID != "" || len(m.audits) != 1 {
		t.Fatal("file or asset committed despite audit failure")
	}
	m.auditErr = nil
	got, err := lib.Import(ctx, in, bytes.NewReader(systemWAV()))
	if err != nil || got.ID == "" || got.Name != "合成音乐" || got.EvidenceRef != "evidence:self" || got.CreatedBy != "operator:test" || got.ByteSize != 64 || len(got.Scope.GenerationPurposes) != 1 || got.Scope.GenerationPurposes[0] != "marketing" || !got.CreatedAt.Equal(lib.now().Truncate(time.Microsecond)) {
		t.Fatalf("normalized import: %+v %v", got, err)
	}
	before := len(m.audits)
	if _, err := lib.UpdateScope(ctx, got.ID, got.Scope); err != nil {
		t.Fatal(err)
	}
	if len(m.audits) != before {
		t.Fatal("unchanged scope added an audit")
	}
}
func TestSystemLibraryVersionPublicationAndArchiveRollbackWithoutSQL(t *testing.T) {
	ctx := context.Background()
	lib, m := memorySystemLibrary(t)
	asset, err := lib.Import(ctx, memorySystemInput(), bytes.NewReader(systemWAV()))
	if err != nil {
		t.Fatal(err)
	}
	originalVersion := *asset.PublishedVersionID
	in := SystemAssetVersionDraft{Name: "新版", Kind: "music", FileID: asset.FileID, Scope: asset.Scope, License: map[string]any{"rightsBasis": "synthetic", "evidenceRef": "evidence:version"}}
	id, err := lib.CreateVersion(ctx, asset.ID, in)
	if err != nil || id == "" || m.versions[id].Version != 2 || m.versions[id].State != "draft" || m.asset.PublishedVersionID == nil || *m.asset.PublishedVersionID != originalVersion {
		t.Fatalf("draft creation: %s %v", id, err)
	}
	m.auditErr = errors.New("publish audit failed")
	if _, err := lib.PublishVersion(ctx, asset.ID, id, "发布"); !errors.Is(err, m.auditErr) {
		t.Fatalf("publication audit error: %v", err)
	}
	if m.versions[id].State != "draft" || m.asset.PublishedVersionID == nil || *m.asset.PublishedVersionID != originalVersion || m.asset.LatestVersion != 1 || m.versions[originalVersion].State != "published" {
		t.Fatal("failed publication changed version or pointer")
	}
	m.auditErr = nil
	published, err := lib.PublishVersion(ctx, asset.ID, id, "发布")
	if err != nil || published.PublishedVersionID == nil || *published.PublishedVersionID != id || published.LatestVersion != 2 || published.Name != asset.Name {
		t.Fatalf("published identity/version: %+v %v", published, err)
	}
	if _, err := lib.PublishVersion(ctx, asset.ID, id, "再次发布"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("published version accepted as draft: %v", err)
	}
	m.auditErr = errors.New("archive audit failed")
	if _, err := lib.Archive(ctx, asset.ID, "过期"); !errors.Is(err, m.auditErr) {
		t.Fatalf("archive audit error: %v", err)
	}
	if m.asset.Status != "active" || m.asset.ArchivedAt != nil {
		t.Fatal("archive committed without audit")
	}
	m.auditErr = nil
	archived, err := lib.Archive(ctx, asset.ID, "  过期  ")
	if err != nil || archived.Status != "archived" || archived.ArchiveReason == nil || *archived.ArchiveReason != "过期" || archived.PublishedVersionID == nil || *archived.PublishedVersionID != id {
		t.Fatalf("archive history: %+v %v", archived, err)
	}
	if _, err := lib.SetListing(ctx, asset.ID, true, 1, "恢复展示"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("archived identity remained mutable: %v", err)
	}
}
func TestSystemLibraryAdminBindingRechecksCurrentPermission(t *testing.T) {
	ctx := context.Background()
	base, m := memorySystemLibrary(t)
	bound := base.ForAdmin(identity.Session{UserID: "admin-actor"}, "content.configure")
	m.adminAllowed = false
	if _, err := bound.Import(ctx, memorySystemInput(), bytes.NewReader(systemWAV())); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("revoked permission accepted: %v", err)
	}
	if m.asset.ID != "" || len(m.files) != 0 || len(m.audits) != 0 {
		t.Fatal("revoked operator changed state")
	}
	m.adminAllowed = true
	if _, err := bound.Import(ctx, memorySystemInput(), bytes.NewReader(systemWAV())); err != nil {
		t.Fatal(err)
	}
	var audit struct{ Operator string }
	if err := json.Unmarshal(m.audits[0], &audit); err != nil || audit.Operator != "admin-actor" || base.operator != "operator:test" {
		t.Fatalf("admin audit attribution: %s %v", m.audits[0], err)
	}
	operatorOnly := NewSystemLibrary(SystemLibraryConfig{Transactions: m.transaction, Operator: "operator:test"})
	if _, err := operatorOnly.ForAdmin(identity.Session{UserID: "admin-actor"}, "content.configure").List(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("admin path fell back to operator transaction: %v", err)
	}
}
