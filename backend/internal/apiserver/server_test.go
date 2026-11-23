package apiserver

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/telemetry"
)

type blockedListener struct {
	done chan struct{}
	once sync.Once
}

func (l *blockedListener) Accept() (net.Conn, error) { <-l.done; return nil, net.ErrClosed }
func (l *blockedListener) Close() error              { l.once.Do(func() { close(l.done) }); return nil }
func (l *blockedListener) Addr() net.Addr            { return &net.TCPAddr{} }

func TestRunWithContextEmitsBoundedLifecycleEvents(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	listener := &blockedListener{done: make(chan struct{})}
	sink := telemetry.NewRecordSink(16)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- RunWithContext(ctx, identity.Merchant, RunOptions{Listener: listener, Telemetry: telemetry.Ports{Logger: telemetry.NewSinkLogger(sink)}})
	}()
	deadline := time.After(2 * time.Second)
	for {
		events := sink.Events()
		if len(events) >= 2 {
			break
		}
		select {
		case <-deadline:
			cancel()
			t.Fatal("server did not emit startup lifecycle events")
		default:
			time.Sleep(10 * time.Millisecond)
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not stop")
	}
	events := sink.Events()
	if events[0].Service != "merchant-api" || events[0].Event != "process.started" || events[1].Event != "process.bootstrap_unconfigured" {
		t.Fatalf("events=%+v", events)
	}
	if events[len(events)-1].Event != "process.stopped" {
		t.Fatalf("events=%+v", events)
	}
}
