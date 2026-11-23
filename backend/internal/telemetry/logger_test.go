package telemetry

import (
	"context"
	"testing"
)

func TestLoggerDropsUnallowedFields(t *testing.T) {
	sink := NewRecordSink(4)
	p := Ports{Logger: NewSinkLogger(sink)}
	p.Logger.Log(context.Background(), RequestLog{Service: "merchant", RequestID: "r", Method: "GET", Route: "/ok", Fields: map[string]string{"token": "secret", "outcome": "ok"}})
	items := sink.Records()
	if len(items) != 1 || items[0].Fields["token"] != "" || items[0].Fields["outcome"] != "ok" {
		t.Fatalf("records=%+v", items)
	}
}

func TestLifecycleLoggerKeepsOnlyBoundedFields(t *testing.T) {
	sink := NewRecordSink(2)
	EmitLifecycle(context.Background(), NewSinkLogger(sink), LifecycleEvent{
		Service: "worker", Event: "mail.batch.failed", Outcome: "error",
		Fields: map[string]string{"batch_count": "0", "error_kind": "delivery", "recipient": "secret@example.test", "token": "secret"},
	})
	events := sink.Events()
	if len(events) != 1 || events[0].Fields["batch_count"] != "0" || events[0].Fields["error_kind"] != "delivery" {
		t.Fatalf("events=%+v", events)
	}
	if _, ok := events[0].Fields["recipient"]; ok {
		t.Fatal("recipient leaked into lifecycle event")
	}
}
