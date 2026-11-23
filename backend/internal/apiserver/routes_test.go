package apiserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/ops"
	"dianying.local/backend/internal/telemetry"
	"github.com/gin-gonic/gin"
)

// The fixture was captured from the production routers before 2.9 extraction.
// Empty service values register routes without touching a DB.
func TestAssembledRoutesPreserveInventoryAndForeignRoutesStayAbsent(t *testing.T) {
	raw, err := os.ReadFile("testdata/routes-before-2.9.json")
	if err != nil {
		t.Fatal(err)
	}
	var before map[string][]string
	if err := json.Unmarshal(raw, &before); err != nil {
		t.Fatal(err)
	}
	opts := Options{Catalog: &catalog.Service{}, SystemLibrary: &assets.SystemLibrary{}, Tickets: &ops.Tickets{}}
	routers := map[string]*gin.Engine{"merchant": NewMerchantRouter(opts).(*gin.Engine), "admin": NewAdminRouter(opts).(*gin.Engine)}
	for domain, router := range routers {
		actual := []string{}
		for _, route := range router.Routes() {
			actual = append(actual, route.Method+" "+route.Path)
		}
		sort.Strings(actual)
		// Keep the 2.9 baseline immutable and list later contracted routes explicitly.
		want := append([]string{}, before[domain]...)
		if domain == "merchant" {
			want = append(want,
				"GET /api/v1/workspaces/:wid/creative-drafts",
				"GET /api/v1/workspaces/:wid/billing/usage",
				"GET /api/v1/workspaces/:wid/members/:uid/fee-limits",
				"PUT /api/v1/workspaces/:wid/members/:uid/fee-limits",
				"GET /api/v1/workspaces/:wid/notifications",
				"POST /api/v1/workspaces/:wid/notifications/:notification/read",
				"GET /api/v1/workspaces/:wid/creative-drafts/:draft",
				"PUT /api/v1/workspaces/:wid/creative-drafts/:draft",
				"GET /api/v1/workspaces/:wid/creative-drafts/:draft/summary",
				"GET /api/v1/workspaces/:wid/creative-input-skills",
				"GET /api/v1/workspaces/:wid/reference-selection-check",
				"GET /api/v1/workspaces/:wid/creative-skills",
				"GET /api/v1/workspaces/:wid/projects/:project/storyboard",
				"PUT /api/v1/workspaces/:wid/projects/:project/storyboard",
				"POST /api/v1/workspaces/:wid/creative-skills/:id/favorite",
				"POST /api/v1/workspaces/:wid/projects/:project/storyboard/:id/confirm",
				"POST /api/v1/workspaces/:wid/projects/:project/storyboard/:id/revisions",
				"POST /api/v1/workspaces/:wid/projects/:project/marketing-requests",
				"GET /api/v1/workspaces/:wid/projects/:project/marketing-requests/:task/stage-preview",
				"GET /api/v1/workspaces/:wid/projects/:project/marketing-requests/:task/status",
				"GET /api/v1/workspaces/:wid/projects/:project/marketing-requests/:task/stage-preview/keyframes/:output",
				"POST /api/v1/workspaces/:wid/projects/:project/marketing-requests/:task/stage-preview/regenerations",
				"POST /api/v1/workspaces/:wid/projects/:project/marketing-requests/:task/stage-preview/regeneration-quotes",
				"POST /api/v1/workspaces/:wid/projects/:project/marketing-requests/:task/stage-preview/regeneration-quotes/:quote/confirm",
				"GET /api/v1/workspaces/:wid/projects/:project/marketing-requests/:task/quote-summary",
				"POST /api/v1/workspaces/:wid/projects/:project/marketing-requests/:task/total-quotes",
				"POST /api/v1/workspaces/:wid/projects/:project/marketing-requests/:task/total-quotes/:quote/confirm",
				"GET /api/v1/workspaces/:wid/projects/:project/marketing-requests/:task/wait-recovery",
				"GET /api/v1/workspaces/:wid/projects/:project/wait-recoveries",
				"GET /api/v1/workspaces/:wid/projects/:project/input-supplements",
				"POST /api/v1/workspaces/:wid/projects/:project/marketing-requests/:task/input-supplement",
				"POST /api/v1/workspaces/:wid/projects/:project/marketing-requests/:task/wait-recovery-quotes",
				"POST /api/v1/workspaces/:wid/projects/:project/marketing-requests/:task/wait-recovery-quotes/:quote/confirm",
			)
		}
		if domain == "admin" {
			want = append(want, "GET /api/v1/admin/workspaces/:id/video-tasks",
				"GET /api/v1/admin/workspaces/:id/projects/:project/tasks/:task/dag-recovery",
				"POST /api/v1/admin/workspaces/:id/projects/:project/tasks/:task/dag-recovery",
				"GET /api/v1/admin/video-tasks",
				"GET /api/v1/admin/video-tasks/:id",
				"GET /api/v1/admin/video-tasks/summary",
				"GET /api/v1/admin/ai-calls",
				"GET /api/v1/admin/ai-calls/:attemptId",
				"GET /api/v1/admin/ai-calls/:attemptId/costs",
				"GET /api/v1/admin/model-costs",
				"POST /api/v1/admin/video-task-reports",
				"GET /api/v1/admin/video-task-reports/:id",
				"POST /api/v1/admin/video-task-reports/:id/exports",
				"GET /api/v1/admin/video-task-reports/:id/exports/:exportId",
				"GET /api/v1/admin/tickets",
				"POST /api/v1/admin/tickets",
				"GET /api/v1/admin/tickets/:ticketId/attributions",
				"POST /api/v1/admin/tickets/:ticketId/attributions",
				"GET /api/v1/admin/workspaces/:id/projects/:project/marketing-requests/:task/input-supplement",
				"POST /api/v1/admin/workspaces/:id/projects/:project/marketing-requests/:task/input-supplement",
				"POST /api/v1/admin/workspaces/:id/projects/:project/marketing-requests/:task/input-supplement/review")
			want = append(want, "GET /api/v1/admin/workspaces/:id/works/:workVersion", "POST /api/v1/admin/workspaces/:id/works/:workVersion/decisions")
			want = append(want, "POST /api/v1/admin/workspaces/:id/works/:workVersion/appeal-repairs", "GET /api/v1/admin/workspaces/:id/works/:workVersion/appeal-repairs/:authorization")
			want = append(want, "GET /api/v1/admin/workspaces/:id/works/:workVersion/inspections", "POST /api/v1/admin/workspaces/:id/works/:workVersion/inspections")
			want = append(want, "GET /api/v1/admin/credit-adjustments", "GET /api/v1/admin/credit-adjustments/available-sources", "POST /api/v1/admin/credit-adjustments")
		}
		sort.Strings(want)
		if !reflect.DeepEqual(actual, want) {
			t.Fatalf("%s route inventory changed\nwant %v\ngot %v", domain, want, actual)
		}
		other := "admin"
		origin := "https://merchant.test"
		if domain == "admin" {
			other = "merchant"
			origin = "https://admin.test"
		}
		for _, route := range actual {
			parts := strings.SplitN(route, " ", 2)
			if strings.HasPrefix(parts[1], "/api/v1/health/") {
				continue
			}
			segments := strings.Split(parts[1], "/")
			for i, segment := range segments {
				if strings.HasPrefix(segment, ":") {
					segments[i] = "00000000-0000-0000-0000-000000000001"
				}
			}
			req := httptest.NewRequest(parts[0], strings.Join(segments, "/"), nil)
			req.Header.Set("Origin", origin)
			req.Header.Set("X-Identity-Domain", domain)
			req.Header.Set("X-Forwarded-Host", domain+".test")
			out := httptest.NewRecorder()
			routers[other].ServeHTTP(out, req)
			if out.Code != http.StatusNotFound {
				t.Errorf("%s exposed %s %s: %d", other, domain, route, out.Code)
			}
		}
	}
}

func TestAssembledChainRejectsProtectedRequestWithStableObservation(t *testing.T) {
	sink := telemetry.NewRecordSink(4)
	router := NewMerchantRouter(Options{Telemetry: telemetry.Ports{Logger: telemetry.NewSinkLogger(sink)}})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/workspaces", nil)
	req.Header.Set("Origin", "https://merchant.test")
	out := httptest.NewRecorder()
	router.ServeHTTP(out, req)
	if out.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", out.Code, out.Body.String())
	}
	if out.Header().Get("Cache-Control") != "no-store" || out.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("security headers=%v", out.Header())
	}
	var envelope struct {
		Code      string `json:"code"`
		RequestID string `json:"requestId"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Code != "SERVICE_UNAVAILABLE" || envelope.RequestID == "" || out.Header().Get("X-Request-ID") != envelope.RequestID {
		t.Fatalf("envelope=%+v responseID=%q", envelope, out.Header().Get("X-Request-ID"))
	}
	records := sink.Records()
	if len(records) != 1 || records[0].Status != http.StatusServiceUnavailable || records[0].ErrorCode != "SERVICE_UNAVAILABLE" {
		t.Fatalf("records=%+v", records)
	}
}
