package callbacks

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCallbacksRejectUnavailableHandler(t *testing.T) {
	router := NewRouter(Dependencies{})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/callbacks/stripe", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", recorder.Code)
	}
}
