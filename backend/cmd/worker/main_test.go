package main

import (
	"context"
	"errors"
	"testing"

	"dianying.local/backend/internal/telemetry"
)

type fakeBatchProcessor struct {
	count int
	err   error
}

func (f fakeBatchProcessor) ProcessMailBatch(context.Context) (int, error) {
	return f.count, f.err
}

func TestProcessMailBatchLogsBoundedOutcomeWithoutPayload(t *testing.T) {
	sink := telemetry.NewRecordSink(8)
	count, err := processMailBatch(context.Background(), fakeBatchProcessor{count: 2, err: errors.New("delivery failed for secret@example.test token=secret")}, telemetry.NewSinkLogger(sink))
	if count != 2 || err == nil {
		t.Fatalf("count=%d err=%v", count, err)
	}
	events := sink.Events()
	if len(events) != 2 || events[0].Event != "mail.batch.started" || events[1].Event != "mail.batch.failed" || events[1].Fields["batch_count"] != "2" || events[1].Fields["error_kind"] != "delivery" {
		t.Fatalf("events=%+v", events)
	}
	for _, event := range events {
		if len(event.Fields) != len(map[string]string{"batch_count": event.Fields["batch_count"], "error_kind": event.Fields["error_kind"]}) {
			for key := range event.Fields {
				if key != "batch_count" && key != "error_kind" {
					t.Fatalf("sensitive lifecycle field %q in %+v", key, event)
				}
			}
		}
	}
}

func TestProcessMailBatchPreservesCancellation(t *testing.T) {
	sink := telemetry.NewRecordSink(8)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	count, err := processMailBatch(ctx, fakeBatchProcessor{err: context.Canceled}, telemetry.NewSinkLogger(sink))
	if count != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("count=%d err=%v", count, err)
	}
	events := sink.Events()
	if len(events) != 2 || events[1].Fields["error_kind"] != "cancelled" {
		t.Fatalf("events=%+v", events)
	}
}
