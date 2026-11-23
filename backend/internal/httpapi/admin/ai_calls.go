package admin

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/monitoring"
	"github.com/gin-gonic/gin"
)

func RegisterAICalls(r *gin.Engine, auth *identity.Service, calls func(identity.Session) *monitoring.Calls) {
	admin := r.Group("/api/v1/admin", func(c *gin.Context) { c.Header("Cache-Control", "no-store") },
		middleware.BrowserPolicy(auth, identity.Admin), middleware.RequireSession(auth, identity.Admin, "adminSession"))
	group := admin.Group("/ai-calls")
	service := func(c *gin.Context) *monitoring.Calls {
		if calls == nil {
			return nil
		}
		return calls(middleware.SessionFrom(c, "adminSession"))
	}
	admin.GET("/model-costs", func(c *gin.Context) {
		query, err := singleQueryValues(c.Request.URL.RawQuery, "workspaceId", "fromDate", "beforeDate", "timeZone", "purpose", "asOf", "snapshotId", "eventId")
		if err != nil {
			taskReportError(c, err)
			return
		}
		filter := monitoring.CostPeriodFilter{WorkspaceID: query.Get("workspaceId"), FromDate: query.Get("fromDate"),
			BeforeDate: query.Get("beforeDate"), TimeZone: query.Get("timeZone"), Purpose: query.Get("purpose")}
		filter.AsOf, err = callCostCutoff(query)
		if err != nil {
			taskReportError(c, err)
			return
		}
		filter.Snapshot = callCostSnapshot(query)
		out, err := service(c).ReadCostPeriod(c.Request.Context(), filter)
		if err != nil {
			taskReportError(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
	group.GET("", func(c *gin.Context) {
		query, err := singleQueryValues(c.Request.URL.RawQuery, "fromDate", "beforeDate", "timeZone", "workspaceId", "jobId", "cursor", "limit", "costPurpose")
		if err != nil {
			taskReportError(c, err)
			return
		}
		limit := 20
		if query.Has("limit") {
			limit, err = strconv.Atoi(query.Get("limit"))
			if err != nil {
				taskReportError(c, identity.ErrInvalid)
				return
			}
		}
		request := monitoring.CallListRequest{WorkspaceID: query.Get("workspaceId"), JobID: query.Get("jobId"),
			FromDate: query.Get("fromDate"), BeforeDate: query.Get("beforeDate"), TimeZone: query.Get("timeZone"), CostPurpose: query.Get("costPurpose")}
		page, err := service(c).List(c.Request.Context(), request, query.Get("cursor"), limit)
		if err != nil {
			taskReportError(c, err)
			return
		}
		items := make([]gin.H, 0, len(page.Items))
		for _, item := range page.Items {
			response := callAttemptResponse(item.SubmittedAttemptSummary)
			response["accountRef"] = item.AccountRef
			response["routeVersionId"] = item.RouteVersionID
			response["externalId"] = item.ExternalID
			response["preparedAt"] = item.PreparedAt
			response["firstResponseAt"] = item.FirstResponseAt
			response["finishedAt"] = item.FinishedAt
			if item.ErrorHTTPStatus >= 400 {
				response["errorHttpStatus"] = item.ErrorHTTPStatus
			}
			if item.ErrorProviderState == "FAILED" || item.ErrorProviderState == "CANCELED" {
				response["errorProviderState"] = item.ErrorProviderState
			}
			if costs, ok := page.Costs[item.ID]; ok {
				response["costs"] = costs
			}
			response["usage"] = nil
			if usage := item.Usage; usage != nil {
				values := make(map[string]int64)
				for unit, count := range map[string]int64{"input_tokens": usage.InputTokens, "output_tokens": usage.OutputTokens,
					"images": usage.ImageCount, "video_seconds": usage.VideoSeconds, "videos": usage.VideoCount} {
					if count > 0 {
						values[unit] = count
					}
				}
				response["usage"] = values
			}
			items = append(items, response)
		}
		c.JSON(http.StatusOK, gin.H{"items": items, "nextCursor": page.NextCursor})
	})
	group.GET("/:attemptId", func(c *gin.Context) {
		query, err := singleQueryValues(c.Request.URL.RawQuery, "workspaceId", "after", "limit")
		if err != nil {
			taskReportError(c, err)
			return
		}
		limit, after := 20, int64(0)
		if query.Has("limit") {
			limit, err = strconv.Atoi(query.Get("limit"))
			if err != nil {
				taskReportError(c, identity.ErrInvalid)
				return
			}
		}
		if query.Has("after") {
			raw := query.Get("after")
			after, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || strconv.FormatInt(after, 10) != raw {
				taskReportError(c, identity.ErrInvalid)
				return
			}
		}
		detail, err := service(c).ReadDetail(c.Request.Context(), query.Get("workspaceId"), c.Param("attemptId"), after, limit)
		if err != nil {
			taskReportError(c, err)
			return
		}
		c.JSON(http.StatusOK, callDetailResponse(detail))
	})
	group.GET("/:attemptId/costs", func(c *gin.Context) {
		query, err := singleQueryValues(c.Request.URL.RawQuery, "workspaceId", "purpose", "asOf", "snapshotId", "eventId")
		if err != nil {
			taskReportError(c, err)
			return
		}
		asOf, err := callCostCutoff(query)
		if err != nil {
			taskReportError(c, err)
			return
		}
		out, err := service(c).ReadCosts(c.Request.Context(), query.Get("workspaceId"), c.Param("attemptId"), query.Get("purpose"), asOf, callCostSnapshot(query))
		if err != nil {
			taskReportError(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
}

func callCostSnapshot(query url.Values) *monitoring.CostSnapshotRef {
	if !query.Has("snapshotId") && !query.Has("eventId") {
		return nil
	}
	return &monitoring.CostSnapshotRef{ID: query.Get("snapshotId"), EventID: query.Get("eventId")}
}

func callCostCutoff(query url.Values) (*time.Time, error) {
	if !query.Has("asOf") {
		return nil, nil
	}
	at, err := time.Parse(time.RFC3339Nano, query.Get("asOf"))
	if err != nil {
		return nil, identity.ErrInvalid
	}
	return &at, nil
}

type callEvidenceItem struct {
	MetadataCaptureStates []string  `json:"metadataCaptureStates"`
	ID                    string    `json:"id"`
	Sequence              string    `json:"sequence"`
	Direction             string    `json:"direction"`
	ObservedAt            time.Time `json:"observedAt"`
	PayloadState          string    `json:"payloadState"`
	MetadataBytes         int       `json:"metadataBytes"`
	Model                 string    `json:"model,omitempty"`
	Duration              int       `json:"durationSeconds,omitempty"`
	Resolution            string    `json:"resolution,omitempty"`
	Watermark             bool      `json:"watermark"`
	PromptPresent         bool      `json:"promptPresent"`
	MediaCount            int       `json:"mediaCount"`
	HTTPStatus            int       `json:"httpStatus,omitempty"`
	ProviderState         string    `json:"providerState,omitempty"`
	TransportState        string    `json:"transportState,omitempty"`
}

func callAttemptResponse(attempt monitoring.CallAttempt) gin.H {
	return gin.H{"id": attempt.ID, "workspaceId": attempt.WorkspaceID, "runId": attempt.RunID, "jobId": attempt.JobID,
		"provider": attempt.Provider, "model": attempt.Model, "capability": attempt.Capability, "status": attempt.Status,
		"number": strconv.FormatInt(attempt.Number, 10), "submittedAt": attempt.SubmittedAt}
}

func callDetailResponse(detail monitoring.CallDetail) gin.H {
	items := make([]callEvidenceItem, 0, len(detail.Items))
	for _, item := range detail.Items {
		m := item.Metadata
		states := detail.MetadataCaptureStates[item.ID]
		if states == nil {
			states = []string{}
		}
		items = append(items, callEvidenceItem{ID: item.ID, Sequence: strconv.FormatInt(item.Sequence, 10), Direction: string(item.Direction),
			ObservedAt: item.ObservedAt, PayloadState: item.PayloadState, MetadataBytes: item.MetadataBytes,
			MetadataCaptureStates: states,
			Model:                 m.Model, Duration: m.Duration, Resolution: m.Resolution, Watermark: m.Watermark, PromptPresent: m.PromptPresent,
			MediaCount: m.MediaCount, HTTPStatus: m.HTTPStatus, ProviderState: m.ProviderState, TransportState: m.TransportState})
	}
	var next *string
	if detail.NextSequence != nil {
		value := strconv.FormatInt(*detail.NextSequence, 10)
		next = &value
	}
	var taskID *string
	if detail.TaskID != "" {
		taskID = &detail.TaskID
	}
	return gin.H{
		"attempt":  callAttemptResponse(detail.Attempt),
		"evidence": gin.H{"items": items, "nextSequence": next},
		"taskId":   taskID,
	}
}
