package assets

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"dianying.local/backend/internal/assets/facts"
	"dianying.local/backend/internal/identity"
)

type memoryValidator struct{}

func (memoryValidator) Validate(context.Context, string, string) (Media, error) { return Media{}, nil }

type profileMemory struct {
	Store
	revision    int64
	versions    []ProfileVersion
	receiptHash string
	receipt     []byte
	audit       []string
	failAudit   bool
}

func (m *profileMemory) LockProfile(_ context.Context, wid, id string, kind, name *string, revision *int64) error {
	*kind = "product"
	*name = "原商品"
	*revision = m.revision
	return nil
}
func (m *profileMemory) FindReceipt(_ context.Context, wid, user, operation, key string, hash *string, data *[]byte) error {
	if m.receipt == nil {
		return facts.ErrAbsent
	}
	*hash = m.receiptHash
	*data = m.receipt
	return nil
}
func (m *profileMemory) InsertReceipt(_ context.Context, wid, user, operation, key, hash string, data []byte) (int64, error) {
	m.receiptHash = hash
	m.receipt = append([]byte{}, data...)
	return 1, nil
}
func (m *profileMemory) InsertProfileVersion(_ context.Context, id, wid, profile string, revision int64, data []byte) (int64, error) {
	m.versions = append(m.versions, ProfileVersion{ID: id, Data: append([]byte{}, data...)})
	return 1, nil
}
func (m *profileMemory) AdvanceProfile(_ context.Context, revision int64, name, wid, profile string) (int64, error) {
	m.revision = revision
	return 1, nil
}

var errProfileAudit = errors.New("profile audit failed")

func (m *profileMemory) AppendAudit(_ context.Context, id, user, wid, target, action string) (int64, error) {
	if m.failAudit {
		return 0, errProfileAudit
	}
	m.audit = append(m.audit, action)
	return 1, nil
}

func TestProfileVersionPortsKeepRevisionReceiptAndAuditAtomic(t *testing.T) {
	ctx := context.Background()
	memory := &profileMemory{}
	transactions := func(ctx context.Context, session identity.Session, wid string, fn func(Store) error) error {
		staged := *memory
		staged.versions = append([]ProfileVersion{}, memory.versions...)
		staged.audit = append([]string{}, memory.audit...)
		if err := fn(&staged); err != nil {
			return err
		}
		*memory = staged
		return nil
	}
	objects, err := NewLocalStore(filepath.Join(t.TempDir(), "private"))
	if err != nil {
		t.Fatal(err)
	}
	service := New(Config{Transactions: transactions}, objects, memoryValidator{}, nil)
	input := ProfileVersionInput{ExpectedRevision: "0", Data: json.RawMessage(`{"name":"新商品","price":"12.50","currency":"CNY"}`), Files: []ProfileFile{}}
	profile := "11111111-1111-4111-8111-111111111111"
	session := identity.Session{UserID: "writer"}
	memory.failAudit = true
	if _, err := service.SaveProfileVersion(ctx, session, "workspace", profile, input, "save"); !errors.Is(err, errProfileAudit) {
		t.Fatalf("audit failure: %v", err)
	}
	if memory.revision != 0 || len(memory.versions) != 0 || memory.receipt != nil || len(memory.audit) != 0 {
		t.Fatal("failed write escaped transaction")
	}
	memory.failAudit = false
	saved, err := service.SaveProfileVersion(ctx, session, "workspace", profile, input, "save")
	if err != nil || saved.Revision != "1" || saved.SchemaVersion != 2 {
		t.Fatalf("save: %+v %v", saved, err)
	}
	replay, err := service.SaveProfileVersion(ctx, session, "workspace", profile, input, "save")
	if err != nil || replay.ID != saved.ID || len(memory.versions) != 1 || len(memory.audit) != 1 || memory.revision != 1 {
		t.Fatalf("replay rewrote immutable version: %+v %v", replay, err)
	}
	input.Data = json.RawMessage(`{"name":"不同商品"}`)
	if _, err := service.SaveProfileVersion(ctx, session, "workspace", profile, input, "save"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("key reuse accepted: %v", err)
	}
	if _, err := service.SaveProfileVersion(ctx, session, "workspace", profile, input, "other"); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("stale revision accepted: %v", err)
	}
	if len(memory.versions) != 1 || len(memory.audit) != 1 || memory.revision != 1 {
		t.Fatal("conflict changed saved facts")
	}
}

type licenseMemory struct {
	Store
	parents  map[string][]LicenseSubject
	licenses map[string][]License
}

func (m licenseMemory) LicenseSubjectExists(_ context.Context, wid, kind, id string) (bool, error) {
	return true, nil
}
func (m licenseMemory) LicenseParents(_ context.Context, wid, kind, id string) ([]LicenseSubject, error) {
	return m.parents[id], nil
}
func (m licenseMemory) SubjectLicenses(_ context.Context, wid, kind, id string, limit int) ([]License, error) {
	return m.licenses[id], nil
}
func TestLicensePortsEvaluateAllSourcesAndNullableEvidenceInDomain(t *testing.T) {
	now := time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC)
	rights, scope := "self_owned", "workspace"
	valid := License{ID: "license", Status: "active", RightsBasis: &rights, Scope: &scope, EvidenceRef: "fixture-evidence", Purpose: "marketing", Region: "CN", StartsAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour)}
	memory := licenseMemory{parents: map[string][]LicenseSubject{"derived": {{SubjectType: "file", SubjectID: "first"}, {SubjectType: "file", SubjectID: "second"}}}, licenses: map[string][]License{"first": {valid}, "second": {valid}}}
	item, err := evaluateLicense(context.Background(), memory, "workspace", "file", "derived", "marketing", "CN", now)
	if err != nil || item.Result != "valid" {
		t.Fatalf("valid sources: %+v %v", item, err)
	}
	revoked := valid
	revoked.Status = "revoked"
	memory.licenses["second"] = []License{revoked}
	item, err = evaluateLicense(context.Background(), memory, "workspace", "file", "derived", "marketing", "CN", now)
	if err != nil || item.Result != "revoked" || len(item.Via) != 1 || item.Via[0].SubjectID != "second" {
		t.Fatalf("second source escaped gate: %+v %v", item, err)
	}
	incomplete := valid
	incomplete.RightsBasis = nil
	memory.licenses["second"] = []License{incomplete}
	item, err = evaluateLicense(context.Background(), memory, "workspace", "file", "derived", "marketing", "CN", now)
	if err != nil || item.Result != "incomplete" {
		t.Fatalf("null evidence became valid: %+v %v", item, err)
	}
	delete(memory.licenses, "second")
	if err = RequireRecordedPreviewLicense(context.Background(), memory, "workspace", "new-preview", "CN", now); err != nil {
		t.Fatalf("published preview with no license of its own: %v", err)
	}
	var blocked *LicenseBlockedError
	if err = RequireRecordedPreviewLicense(context.Background(), memory, "workspace", "derived", "CN", now); !errors.As(err, &blocked) || blocked.Items[0].Result != "missing" || len(blocked.Items[0].Via) != 1 {
		t.Fatalf("private preview allowed an unlicensed recorded source: %v", err)
	}
}
