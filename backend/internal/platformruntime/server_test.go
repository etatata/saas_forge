package platformruntime

import (
	"context"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"
)

func TestHealthcheckURLUsesLoopbackForWildcardAddress(t *testing.T) {
	for _, address := range []string{":8080", "0.0.0.0:8080"} {
		got, err := HealthcheckURL(address)
		if err != nil {
			t.Fatal(err)
		}
		if got != "http://127.0.0.1:8080/api/v1/health/ready" {
			t.Fatalf("healthcheck URL = %q", got)
		}
	}
}

func TestServeHTTPStopsWhenContextIsCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	listener := &blockingListener{closed: make(chan struct{})}
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- serveHTTP(ctx, "test:0", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), func() (net.Listener, error) {
			close(started)
			return listener, nil
		})
	}()
	<-started
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("server did not stop after context cancellation")
	}
}

type blockingListener struct {
	closed    chan struct{}
	closeOnce sync.Once
}

func (l *blockingListener) Accept() (net.Conn, error) {
	if l.closed == nil {
		l.closed = make(chan struct{})
	}
	<-l.closed
	return nil, net.ErrClosed
}

func (l *blockingListener) Close() error {
	if l.closed == nil {
		l.closed = make(chan struct{})
	}
	l.closeOnce.Do(func() { close(l.closed) })
	return nil
}

func (l *blockingListener) Addr() net.Addr { return blockingAddr("test:0") }

type blockingAddr string

func (a blockingAddr) Network() string { return "tcp" }
func (a blockingAddr) String() string  { return string(a) }
