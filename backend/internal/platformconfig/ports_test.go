package platformconfig

import (
	"context"
	"dianying.local/backend/internal/identity"
	perms "dianying.local/backend/internal/platformconfig/permissions"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"testing"
	"time"
)

type parameterMemory struct {
	Store
	rows         map[string]OperationParameter
	auditFailure bool
	audits       []string
}

func (m *parameterMemory) AcquireParameterLock(context.Context) error { return nil }
func (m *parameterMemory) ReadPublishedParameters(ctx context.Context) ([]OperationParameter, error) {
	keys := map[string]bool{}
	for _, row := range m.rows {
		keys[row.Key] = true
	}
	names := []string{}
	for key := range keys {
		names = append(names, key)
	}
	sort.Strings(names)
	out := []OperationParameter{}
	for _, key := range names {
		row, err := m.ReadCurrent(ctx, key)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, nil
}
func (m *parameterMemory) ReadCurrent(_ context.Context, key string) (OperationParameter, error) {
	var out OperationParameter
	max := 0
	for _, row := range m.rows {
		n, _ := strconv.Atoi(row.Version)
		if row.Key == key && row.State == "published" && n > max {
			out, max = row, n
		}
	}
	if max == 0 {
		return out, identity.ErrNotFound
	}
	return out, nil
}
func (m *parameterMemory) ReadVersion(_ context.Context, key string, version int, published bool) (OperationParameter, error) {
	row, ok := m.rows[key+":"+strconv.Itoa(version)]
	if !ok || (published && row.State != "published") {
		return OperationParameter{}, identity.ErrNotFound
	}
	return row, nil
}
func (m *parameterMemory) NextVersion(_ context.Context, key string) (int, error) {
	max := 0
	for _, row := range m.rows {
		n, _ := strconv.Atoi(row.Version)
		if row.Key == key && n > max {
			max = n
		}
	}
	return max + 1, nil
}
func (m *parameterMemory) InsertDraft(_ context.Context, _ string, row OperationParameter) error {
	m.rows[row.Key+":"+row.Version] = row
	return nil
}
func (m *parameterMemory) PublishVersion(_ context.Context, key string, version int, actor string, at time.Time) (string, error) {
	id := key + ":" + strconv.Itoa(version)
	row := m.rows[id]
	row.State = "published"
	row.PublishedBy = &actor
	row.PublishedAt = &at
	m.rows[id] = row
	return id, nil
}
func (m *parameterMemory) Audit(_ context.Context, _, _, action string, _ map[string]any) error {
	if m.auditFailure {
		return errors.New("audit unavailable")
	}
	m.audits = append(m.audits, action)
	return nil
}
func memoryParameterService(t *testing.T) (*Service, *parameterMemory) {
	t.Helper()
	m := &parameterMemory{rows: map[string]OperationParameter{}}
	for key, value := range map[string]string{"minimum_margin_ratio": "0.30", "member_fee_limit_single": "500", "user_inactive_timeout_hours": "72", "user_inactive_reminder_hours": "24"} {
		m.rows[key+":1"] = OperationParameter{Key: key, Version: "1", BaseVersion: "0", State: "published", Value: json.RawMessage(value)}
	}
	service, err := New(func(ctx context.Context, session identity.Session, permission string, fn func(Store, string) error) error {
		if session.IdentityDomain != identity.Admin || (permission == perms.FinanceConfigure && session.UserID != "finance") {
			return identity.ErrForbidden
		}
		before := map[string]OperationParameter{}
		for id, row := range m.rows {
			row.Value = append(json.RawMessage(nil), row.Value...)
			before[id] = row
		}
		audits := append([]string(nil), m.audits...)
		err := fn(m, session.UserID)
		if err != nil {
			m.rows = before
			m.audits = audits
		}
		return err
	}, func() time.Time { return time.Date(2026, 11, 11, 1, 0, 0, 0, time.UTC) })
	if err != nil {
		t.Fatal(err)
	}
	return service, m
}
func TestParameterDomainPermissionsPublicationAndRollbackWithoutSQL(t *testing.T) {
	s, m := memoryParameterService(t)
	ctx := context.Background()
	ops := identity.Session{IdentityDomain: identity.Admin, UserID: "ops"}
	finance := identity.Session{IdentityDomain: identity.Admin, UserID: "finance"}
	if _, err := s.SaveOperationParameterDraft(ctx, ops, "minimum_margin_ratio", "1", []byte(`0.25`), "调整"); !errors.Is(err, identity.ErrForbidden) {
		t.Fatal("finance permission bypass", err)
	}
	draft, err := s.SaveOperationParameterDraft(ctx, finance, "minimum_margin_ratio", "1", []byte(`0.25`), "调整")
	if err != nil || draft.Version != "2" {
		t.Fatal(draft, err)
	}
	before, err := s.Snapshot(ctx, m)
	if err != nil || string(before["minimum_margin_ratio"].Value) != "0.30" {
		t.Fatal(before, err)
	}
	if _, err := s.PublishOperationParameter(ctx, finance, draft.Key, draft.Version); err != nil {
		t.Fatal(err)
	}
	rollback, err := s.RollbackOperationParameter(ctx, finance, draft.Key, "1", "2", "恢复")
	if err != nil || rollback.Version != "3" || string(rollback.Value) != "0.30" {
		t.Fatal(rollback, err)
	}
	if _, err := s.PublishOperationParameter(ctx, finance, rollback.Key, rollback.Version); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveOperationParameterDraft(ctx, finance, draft.Key, "2", []byte(`0.2`), "旧修订"); !errors.Is(err, identity.ErrConflict) {
		t.Fatal("stale publication", err)
	}
	if string(before["minimum_margin_ratio"].Value) != "0.30" || before["minimum_margin_ratio"].Version != "1" {
		t.Fatal("old snapshot changed")
	}
	if len(m.audits) != 4 {
		t.Fatal("missing lifecycle audit", m.audits)
	}
}
func TestParameterDomainRejectsInvalidCrossParameterPublicationAndAuditFailure(t *testing.T) {
	s, m := memoryParameterService(t)
	ctx := context.Background()
	ops := identity.Session{IdentityDomain: identity.Admin, UserID: "ops"}
	draft, err := s.SaveOperationParameterDraft(ctx, ops, "user_inactive_reminder_hours", "1", []byte(`80`), "晚提醒")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PublishOperationParameter(ctx, ops, draft.Key, draft.Version); !errors.Is(err, identity.ErrInvalid) {
		t.Fatal("reminder exceeds timeout", err)
	}
	current, _ := m.ReadCurrent(ctx, draft.Key)
	if current.Version != "1" {
		t.Fatal("invalid draft became current")
	}
	m.auditFailure = true
	if _, err := s.SaveOperationParameterDraft(ctx, ops, "member_fee_limit_single", "1", []byte(`450`), "审计故障"); err == nil {
		t.Fatal("audit failure accepted")
	}
	if _, err := m.ReadVersion(ctx, "member_fee_limit_single", 2, false); !errors.Is(err, identity.ErrNotFound) {
		t.Fatal("audit failure left draft", err)
	}
	snapshot, err := s.Snapshot(ctx, m)
	if err != nil {
		t.Fatal(err)
	}
	row := m.rows["member_fee_limit_single:1"]
	row.Value[0] = '9'
	if string(snapshot["member_fee_limit_single"].Value) != "500" {
		t.Fatal("snapshot aliases source")
	}
}
