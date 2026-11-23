package catalog

import (
	"context"
	"dianying.local/backend/internal/platformconfig"
	platformconfigstore "dianying.local/backend/internal/platformconfig/store"
	"encoding/json"
	"errors"
	"testing"

	"dianying.local/backend/internal/identity"
)

func TestOperationParametersSeedDraftPublishAndFinanceBoundary(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	operator := f.admin("ops@example.test", identity.PermissionOperationRead, identity.PermissionOperationConfigure)
	finance := f.admin("finance@example.test", identity.PermissionOperationRead, identity.PermissionOperationConfigure, identity.PermissionFinanceConfigure)
	items, err := f.parameters.ListOperationParameters(ctx, operator)
	if err != nil || len(items) != 8 {
		t.Fatalf("seed parameters: %d %v", len(items), err)
	}
	var margin platformconfig.OperationParameter
	for _, item := range items {
		if item.Key == "minimum_margin_ratio" {
			margin = item
		}
	}
	if margin.Version != "1" || margin.State != "published" || string(margin.Value) != "0.30" {
		t.Fatalf("seed margin: %#v", margin)
	}
	if _, err := f.parameters.SaveOperationParameterDraft(ctx, operator, "minimum_margin_ratio", "1", json.RawMessage(`0.25`), "调整毛利"); !errors.Is(err, identity.ErrForbidden) {
		t.Fatalf("non-finance changed margin: %v", err)
	}
	draft, err := f.parameters.SaveOperationParameterDraft(ctx, finance, "minimum_margin_ratio", "1", json.RawMessage(`0.25`), "调整毛利")
	if err != nil || draft.State != "draft" || draft.Version != "2" {
		t.Fatalf("draft: %#v %v", draft, err)
	}
	items, err = f.parameters.ListOperationParameters(ctx, operator)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Key == "minimum_margin_ratio" && (item.Version != "1" || item.State != "published" || string(item.Value) != "0.30") {
			t.Fatalf("draft became current: %#v", item)
		}
	}
	published, err := f.parameters.PublishOperationParameter(ctx, finance, "minimum_margin_ratio", draft.Version)
	if err != nil || published.State != "published" || string(published.Value) != "0.25" {
		t.Fatalf("publish: %#v %v", published, err)
	}
	items, err = f.parameters.ListOperationParameters(ctx, operator)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Key == "minimum_margin_ratio" && (item.Version != "2" || string(item.Value) != "0.25") {
			t.Fatalf("new current value: %#v", item)
		}
	}
	rollback, err := f.parameters.RollbackOperationParameter(ctx, finance, "minimum_margin_ratio", "1", "2", "恢复默认毛利")
	if err != nil || rollback.State != "draft" || rollback.Version != "3" || string(rollback.Value) != "0.30" {
		t.Fatalf("rollback draft: %#v %v", rollback, err)
	}
	if _, err := f.parameters.PublishOperationParameter(ctx, finance, "minimum_margin_ratio", rollback.Version); err != nil {
		t.Fatalf("publish rollback: %v", err)
	}
	items, err = f.parameters.ListOperationParameters(ctx, operator)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Key == "minimum_margin_ratio" && (item.Version != "3" || string(item.Value) != "0.30") {
			t.Fatalf("rollback current value: %#v", item)
		}
	}
}

func TestOperationParameterRejectsInvalidValuesAndKeepsCurrentVersion(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	finance := f.admin("finance-invalid@example.test", identity.PermissionOperationRead, identity.PermissionOperationConfigure, identity.PermissionFinanceConfigure)
	for key, value := range map[string]string{"minimum_margin_ratio": "1.2", "retry_multiplier": "0", "member_fee_limit_single": "-1", "marketing_regeneration": "{}"} {
		if _, err := f.parameters.SaveOperationParameterDraft(ctx, finance, key, "1", json.RawMessage(value), "invalid"); !errors.Is(err, identity.ErrInvalid) {
			t.Errorf("%s accepted invalid value: %v", key, err)
		}
	}
	items, err := f.parameters.ListOperationParameters(ctx, finance)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Key == "minimum_margin_ratio" && item.Version != "1" {
			t.Fatalf("invalid write changed current: %#v", item)
		}
	}
}

func TestOperationParametersDeploymentSeedsWithoutAdmin(t *testing.T) {
	f := newFixture(t)
	var count int
	if err := f.db.QueryRow(`SELECT count(*) FROM platform_operation_parameter_versions WHERE state='published'`).Scan(&count); err != nil || count != 8 {
		t.Fatalf("migration seeds without admin: %d %v", count, err)
	}
}

func TestOperationParameterStalePublicationAndConcurrentDrafts(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	op := f.admin("params-concurrent@example.test", identity.PermissionOperationRead, identity.PermissionOperationConfigure)
	a, err := f.parameters.SaveOperationParameterDraft(ctx, op, "member_fee_limit_single", "1", json.RawMessage(`400`), "first")
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.parameters.SaveOperationParameterDraft(ctx, op, "member_fee_limit_single", "1", json.RawMessage(`300`), "second")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.parameters.PublishOperationParameter(ctx, op, b.Key, b.Version); err != nil {
		t.Fatal(err)
	}
	if _, err = f.parameters.PublishOperationParameter(ctx, op, a.Key, a.Version); !errors.Is(err, identity.ErrConflict) {
		t.Fatalf("stale publish: %v", err)
	}
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			_, err := f.parameters.SaveOperationParameterDraft(ctx, op, "member_fee_limit_monthly", "1", json.RawMessage(`4000`), "concurrent")
			results <- err
		}()
	}
	for i := 0; i < 2; i++ {
		if err := <-results; err != nil {
			t.Fatalf("concurrent save: %v", err)
		}
	}
}

func TestOperationParameterRejectsJSONTypesAndInvalidReminder(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	op := f.admin("params-values@example.test", identity.PermissionOperationRead, identity.PermissionOperationConfigure, identity.PermissionFinanceConfigure)
	for _, raw := range []string{`"1.3"`, `null`, `true`} {
		if _, err := f.parameters.SaveOperationParameterDraft(ctx, op, "retry_multiplier", "1", json.RawMessage(raw), "bad type"); !errors.Is(err, identity.ErrInvalid) {
			t.Errorf("accepted %s: %v", raw, err)
		}
	}
	if _, err := f.parameters.SaveOperationParameterDraft(ctx, op, "marketing_regeneration", "1", json.RawMessage(`{"script":null,"storyboard":2,"storyboardImage":1,"voicePreview":1,"shotVideo":0}`), "null count"); !errors.Is(err, identity.ErrInvalid) {
		t.Errorf("accepted null regeneration: %v", err)
	}
	d, err := f.parameters.SaveOperationParameterDraft(ctx, op, "user_inactive_reminder_hours", "1", json.RawMessage(`80`), "too late reminder")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.parameters.PublishOperationParameter(ctx, op, d.Key, d.Version); !errors.Is(err, identity.ErrInvalid) {
		t.Errorf("accepted reminder >= timeout: %v", err)
	}
}

func TestOperationParameterSnapshotAuditAndFailureRollback(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	op := f.admin("params-audit@example.test", identity.PermissionOperationRead, identity.PermissionOperationConfigure)
	tx, err := f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	before, err := f.parameters.Snapshot(ctx, platformconfigstore.New(tx))
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	d, err := f.parameters.SaveOperationParameterDraft(ctx, op, "member_fee_limit_single", "1", json.RawMessage(`450`), "adjust limit")
	if err != nil {
		t.Fatal(err)
	}
	history, err := f.parameters.ListOperationParameterVersions(ctx, op, d.Key)
	if err != nil || len(history) != 2 || history[0].State != "draft" {
		t.Fatalf("draft history: %#v %v", history, err)
	}
	if _, err = f.parameters.PublishOperationParameter(ctx, op, d.Key, d.Version); err != nil {
		t.Fatal(err)
	}
	tx, err = f.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	after, err := f.parameters.Snapshot(ctx, platformconfigstore.New(tx))
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if string(before[d.Key].Value) != "500" || string(after[d.Key].Value) != "450" || before[d.Key].Version != "1" || after[d.Key].Version != "2" {
		t.Fatalf("snapshots changed: %#v %#v", before[d.Key], after[d.Key])
	}
	var detail []byte
	if err = f.db.QueryRow(`SELECT details FROM identity_audit WHERE action='operation_parameter_published' AND actor_id=$1`, op.UserID).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(detail, &fields); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"fromVersion", "version", "previousValue", "value", "reason", "effectiveAt"} {
		if _, ok := fields[k]; !ok {
			t.Errorf("missing audit %s", k)
		}
	}
	if _, err = f.db.Exec(`CREATE FUNCTION reject_parameter_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action='operation_parameter_published' THEN RAISE EXCEPTION 'audit unavailable'; END IF;RETURN NEW;END $$;CREATE TRIGGER reject_parameter_audit BEFORE INSERT ON identity_audit FOR EACH ROW EXECUTE FUNCTION reject_parameter_audit()`); err != nil {
		t.Fatal(err)
	}
	d, err = f.parameters.SaveOperationParameterDraft(ctx, op, d.Key, "2", json.RawMessage(`350`), "audit failure")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.parameters.PublishOperationParameter(ctx, op, d.Key, d.Version); err == nil {
		t.Fatal("audit failure allowed publish")
	}
	history, err = f.parameters.ListOperationParameterVersions(ctx, op, d.Key)
	if err != nil || history[0].State != "draft" {
		t.Fatalf("audit failure changed draft: %#v %v", history, err)
	}
}

func TestOperationParameterRejectsFractionalCountsExactly(t *testing.T) {
	for _, raw := range []string{`1.00000000000000001`, `-0.0000000000000000001`, `1e-12`} {
		if err := platformconfig.ValidateParameter("member_fee_limit_single", json.RawMessage(raw)); !errors.Is(err, identity.ErrInvalid) {
			t.Errorf("fractional count %s accepted", raw)
		}
	}
}
