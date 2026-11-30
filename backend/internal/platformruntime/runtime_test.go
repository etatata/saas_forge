package platformruntime

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"saasforge.local/backend/internal/ai/provider"
	"saasforge.local/backend/internal/filevault/port"
	"saasforge.local/backend/internal/notification"
	"saasforge.local/backend/internal/queue"
)

func TestDeliverEmailRecordsSuccessAfterSending(t *testing.T) {
	outbox := &fakeNotificationOutbox{message: notification.Message{ID: "message-1", Kind: "welcome", Locale: "zh-CN", Recipient: "owner@example.test"}}
	var sent notification.Message
	err := deliverEmail(context.Background(), outbox, func(_ context.Context, message notification.Message) error {
		sent = message
		return nil
	}, "message-1")
	if err != nil {
		t.Fatal(err)
	}
	if sent.ID != "message-1" || sent.Subject != "欢迎加入 SaaSForge" || sent.Body == "" || outbox.deliveryErr != "" {
		t.Fatalf("email was not delivered and acknowledged: sent=%#v err=%q", sent, outbox.deliveryErr)
	}
}

func TestDeliverEmailRecordsRetryableFailure(t *testing.T) {
	outbox := &fakeNotificationOutbox{message: notification.Message{ID: "message-1", Kind: "welcome", Locale: "zh-CN", Recipient: "owner@example.test"}}
	wantErr := errors.New("mail relay unavailable")
	err := deliverEmail(context.Background(), outbox, func(context.Context, notification.Message) error { return wantErr }, "message-1")
	if !errors.Is(err, wantErr) || outbox.deliveryErr != wantErr.Error() {
		t.Fatalf("delivery failure was not recorded: err=%v recorded=%q", err, outbox.deliveryErr)
	}
}

func TestExecuteAIJobSubmitsCanonicalRunAndRecordsResult(t *testing.T) {
	store := &fakeAIJobStore{row: fakeRow{values: []any{"openrouter", []byte(`{"prompt":"hello"}`), "queued", "fixture/model", int64(-1), ""}}}
	registry := provider.NewRegistry(fakeJobAdapter{output: provider.Output{Provider: "openrouter", ProviderRunID: "provider-run-1", Status: "succeeded", Result: []byte(`{"result":"ok"}`)}})
	if err := executeAIJob(context.Background(), store, registry, queue.AIJobArgs{RunID: "run-1"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(store.query, "UPDATE ai_runs") || len(store.args) == 0 {
		t.Fatalf("AI job did not persist canonical result: query=%q args=%#v", store.query, store.args)
	}
}

func TestBackupR2JobProbesAndVerifiesObject(t *testing.T) {
	remote := &fakeBackupRemote{data: []byte("backup")}
	if err := backupR2Job(context.Background(), remote, queue.R2BackupJobArgs{ObjectKey: "object-1"}); err != nil {
		t.Fatal(err)
	}
	if !remote.probed || !remote.read {
		t.Fatalf("R2 job did not probe and verify object: %#v", remote)
	}
}

type fakeAIJobStore struct {
	row   fakeRow
	query string
	args  []any
}

func (f *fakeAIJobStore) QueryRow(context.Context, string, ...any) pgx.Row { return f.row }
func (f *fakeAIJobStore) Exec(_ context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	f.query, f.args = query, args
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

type fakeRow struct{ values []any }

func (r fakeRow) Scan(dest ...any) error {
	if len(dest) != len(r.values) {
		return errors.New("fake row value count mismatch")
	}
	for i, value := range r.values {
		switch target := dest[i].(type) {
		case *string:
			*target = value.(string)
		case *int64:
			*target = value.(int64)
		case *[]byte:
			*target = value.([]byte)
		default:
			return errors.New("unsupported fake row destination")
		}
	}
	return nil
}

type fakeJobAdapter struct{ output provider.Output }

func (f fakeJobAdapter) Key() string { return "openrouter" }
func (f fakeJobAdapter) Execute(context.Context, provider.Input) (provider.Output, error) {
	return f.output, nil
}
func (f fakeJobAdapter) Submit(context.Context, provider.Input) (provider.Output, error) {
	return f.output, nil
}
func (f fakeJobAdapter) Query(context.Context, string) (provider.Output, error) {
	return f.output, nil
}
func (f fakeJobAdapter) Cancel(context.Context, string) error { return nil }
func (f fakeJobAdapter) VerifyCallback(context.Context, provider.Callback) (provider.CallbackEvent, error) {
	return provider.CallbackEvent{EventID: "event-1"}, nil
}
func (f fakeJobAdapter) GetResult(context.Context, string) ([]byte, error) {
	return f.output.Result, nil
}
func (f fakeJobAdapter) NormalizeUsage([]byte) (provider.Usage, error) { return provider.Usage{}, nil }
func (f fakeJobAdapter) ClassifyError(error) provider.ErrorClass       { return provider.ErrorPermanent }

type fakeBackupRemote struct {
	data   []byte
	probed bool
	read   bool
}

func (f *fakeBackupRemote) Provider() string { return "r2" }
func (f *fakeBackupRemote) Location(key string) (port.Location, error) {
	return port.Location{Provider: "r2", Key: key}, nil
}
func (f *fakeBackupRemote) PutNew(context.Context, string, []byte, ...port.WriteGuard) (port.Receipt, error) {
	return port.Receipt{}, nil
}
func (f *fakeBackupRemote) Get(context.Context, string) ([]byte, port.Receipt, error) {
	f.read = true
	return f.data, port.Receipt{SHA256: "54d00d867758cef816bc4685f58e327b949712b07ebd17c3485f3ffc9e9f5133", Size: int64(len(f.data))}, nil
}
func (f *fakeBackupRemote) Delete(context.Context, string) error { return nil }
func (f *fakeBackupRemote) Probe(context.Context) error          { f.probed = true; return nil }

type fakeNotificationOutbox struct {
	message     notification.Message
	deliveryErr string
}

func (f *fakeNotificationOutbox) Get(context.Context, string) (notification.Message, error) {
	return f.message, nil
}

func (f *fakeNotificationOutbox) RecordDelivery(_ context.Context, _ string, deliveryErr string) error {
	f.deliveryErr = deliveryErr
	return nil
}
