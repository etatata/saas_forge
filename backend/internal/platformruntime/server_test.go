package platformruntime

import (
	"context"
	"net/http"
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
	done := make(chan error, 1)
	go func() {
		done <- ServeHTTP(ctx, "127.0.0.1:0", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	}()
	time.Sleep(20 * time.Millisecond)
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
