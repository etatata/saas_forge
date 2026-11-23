package main

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	identityinfra "dianying.local/backend/internal/identity/infra"
	"dianying.local/backend/internal/identityruntime"
	"dianying.local/backend/internal/telemetry"
)

func TestWorkerNotificationsNeedExplicitCompleteProcessConfiguration(t *testing.T) {
	keys := map[string]string{"NOTIFICATION_POLL_INTERVAL": "50ms", "NOTIFICATION_DATABASE_TIMEOUT": "100ms", "NOTIFICATION_SHUTDOWN_TIMEOUT": "200ms"}
	for key := range keys {
		t.Setenv(key, "")
	}
	if queue, err := configuredNotificationQueue(nil, nil); err != nil || queue != nil {
		t.Fatal("unset notification controls enabled a queue", queue, err)
	}
	// Configuration must not open a connection or process source rows before Run.
	runtime := &identityruntime.Runtime{Transactions: identityinfra.Transactions{DB: &sql.DB{}}}
	for key, value := range keys {
		t.Setenv(key, value)
	}
	cfg, err := notificationWorkerConfigFromEnv()
	if err != nil || cfg.PollInterval != 50*time.Millisecond || cfg.DatabaseTimeout != 100*time.Millisecond {
		t.Fatal(cfg, err)
	}
	if queue, err := configuredNotificationQueue(runtime, nil); err != nil || queue == nil {
		t.Fatal("explicit notification controls were not registered", err)
	}
	for key, value := range keys {
		t.Setenv(key, "")
		if _, err := configuredNotificationQueue(runtime, nil); err == nil {
			t.Fatal("partial controls gained a default", key)
		}
		t.Setenv(key, value)
	}
	t.Setenv("NOTIFICATION_DATABASE_TIMEOUT", "24h")
	if _, err := configuredNotificationQueue(runtime, nil); err == nil {
		t.Fatal("unbounded notification database control accepted")
	}
	t.Setenv("NOTIFICATION_DATABASE_TIMEOUT", "100ms")
	if _, err := configuredNotificationQueue(nil, nil); err == nil {
		t.Fatal("notification queue enabled without a database runtime")
	}
}

func TestWorkerRunsNotificationsWithoutMailOrWorkflow(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entered := make(chan struct{})
	sink := telemetry.NewRecordSink(20)
	queue := queueFunc(func(ctx context.Context) error { close(entered); <-ctx.Done(); return nil })
	done := make(chan error, 1)
	go func() { done <- runQueues(ctx, telemetry.NewSinkLogger(sink), nil, nil, queue, 100*time.Millisecond) }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatal("notification-only process stopped", err)
	case <-time.After(time.Second):
		t.Fatal("notification queue did not start")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("notification-only process did not stop")
	}
	found := map[string]bool{}
	for _, event := range sink.Events() {
		found[event.Event] = true
	}
	if !found["mail.unconfigured"] || !found["workflow.unconfigured"] || !found["process.ready"] || found["process.bootstrap_unconfigured"] {
		t.Fatal("independent queue readiness incorrect", found)
	}
}

func TestWorkerNotificationFailureCancelsBothPeerQueues(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	mailEntered, workflowEntered := make(chan struct{}), make(chan struct{})
	mailStopped, workflowStopped := make(chan struct{}), make(chan struct{})
	var once sync.Once
	mail := mailFunc(func(ctx context.Context) (int, error) {
		once.Do(func() { close(mailEntered) })
		<-ctx.Done()
		close(mailStopped)
		return 0, ctx.Err()
	})
	workflow := queueFunc(func(ctx context.Context) error {
		close(workflowEntered)
		<-ctx.Done()
		close(workflowStopped)
		return nil
	})
	want := errors.New("synthetic notification storage failure")
	notifications := queueFunc(func(context.Context) error { <-mailEntered; <-workflowEntered; return want })
	if err := runQueues(ctx, nil, mail, workflow, notifications, 100*time.Millisecond); !errors.Is(err, want) {
		t.Fatal("notification failure hidden", err)
	}
	select {
	case <-mailStopped:
	default:
		t.Fatal("mail queue remained running")
	}
	select {
	case <-workflowStopped:
	default:
		t.Fatal("workflow queue remained running")
	}
}
