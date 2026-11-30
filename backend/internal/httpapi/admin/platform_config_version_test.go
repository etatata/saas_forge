package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/platformconfig"
)

func TestConfigVersionHistoryMatchesPublicContract(t *testing.T) {
	repo := platformconfig.NewRepository(platformconfig.NewRegistry())
	_, err := repo.SaveDraft("mail", map[string]any{"provider": "resend", "from": "test@example.test", "api_key": "private-fixture-value"}, "", "review", "private-receipt-key")
	require.NoError(t, err)
	router := NewRouter(Dependencies{
		PlatformConfig:  platformconfig.RepositoryManager{Repository: repo},
		VerifySession:   func(string) bool { return true },
		ResolveActor:    func(string) (string, bool) { return "reader", true },
		CheckPermission: func(context.Context, string, string) bool { return true },
	})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/platform-config/mail/history", nil)
	req.AddCookie(&http.Cookie{Name: "saasforge_admin_session", Value: "fixture"})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	var body struct{ Items []map[string]any }
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Items, 1)
	row := body.Items[0]
	require.Contains(t, row, "actorId")
	require.Nil(t, row["actorId"])
	require.Equal(t, float64(1), row["revision"])
	require.Contains(t, row, "createdAt")
	require.Equal(t, platformconfig.RedactedSecret, row["payload"].(map[string]any)["api_key"])
	require.NotContains(t, w.Body.String(), "private-fixture-value")
	require.NotContains(t, w.Body.String(), "private-receipt-key")
}
