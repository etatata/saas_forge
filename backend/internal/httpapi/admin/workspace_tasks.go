package admin

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/monitoring"
	"github.com/gin-gonic/gin"
)

func RegisterWorkspaceTasks(r *gin.Engine, auth *identity.Service, tasks func(identity.Session) *monitoring.Tasks) {
	g := r.Group("/api/v1/admin", middleware.BrowserPolicy(auth, identity.Admin), middleware.RequireSession(auth, identity.Admin, "adminSession"))
	list := func(includeParents bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			query, err := taskQueryValues(c, "workspaceId", "fromDate", "beforeDate", "timeZone", "limit", "costPurpose")
			if err != nil {
				protocol.IdentityError(c, identity.ErrInvalid)
				return
			}
			// The original workspace list accepts an explicit empty cursor.
			if len(query["cursor"]) > 1 || query.Has("asOf") || (includeParents && query.Has("workspaceId")) {
				protocol.IdentityError(c, identity.ErrInvalid)
				return
			}
			limit := 20
			if value := query.Get("limit"); value != "" {
				limit, err = strconv.Atoi(value)
				if err != nil {
					protocol.IdentityError(c, identity.ErrInvalid)
					return
				}
			}
			if tasks == nil {
				taskReportError(c, monitoring.ErrUnavailable)
				return
			}
			wid := query.Get("workspaceId")
			if includeParents {
				wid = c.Param("id")
			}
			request := monitoring.TaskListRequest{
				WorkspaceID: wid, IncludeBatchParents: includeParents, Filters: taskFilters(query),
				FromDate: query.Get("fromDate"), BeforeDate: query.Get("beforeDate"), TimeZone: query.Get("timeZone"),
				CostPurpose: query.Get("costPurpose"),
			}
			out, err := tasks(middleware.SessionFrom(c, "adminSession")).List(c.Request.Context(), request, query.Get("cursor"), limit)
			if err != nil {
				taskReportError(c, err)
				return
			}
			c.JSON(http.StatusOK, out)
		}
	}
	g.GET("/video-tasks", list(false))
	g.GET("/workspaces/:id/video-tasks", list(true))
	g.GET("/video-tasks/:id", func(c *gin.Context) {
		query, err := singleQueryValues(c.Request.URL.RawQuery, "limit", "cursor")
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
		if tasks == nil {
			taskReportError(c, monitoring.ErrUnavailable)
			return
		}
		out, err := tasks(middleware.SessionFrom(c, "adminSession")).ReadTimeline(c.Request.Context(), c.Param("id"), query.Get("cursor"), limit)
		if err != nil {
			taskReportError(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
	g.GET("/video-tasks/summary", func(c *gin.Context) {
		filter, err := taskOutcomeCohort(c)
		if err != nil {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		if tasks == nil {
			protocol.PublicError(c, 503, "SERVICE_UNAVAILABLE", "service.unavailable")
			return
		}
		out, err := tasks(middleware.SessionFrom(c, "adminSession")).SummarizeOutcomes(c.Request.Context(), filter)
		if errors.Is(err, monitoring.ErrUnavailable) {
			protocol.PublicError(c, 503, "SERVICE_UNAVAILABLE", "service.unavailable")
			return
		}
		if err != nil {
			protocol.IdentityError(c, err)
			return
		}
		c.JSON(200, out)
	})
}

func taskOutcomeCohort(c *gin.Context) (monitoring.TaskCohort, error) {
	query, err := taskQueryValues(c, "workspaceId", "createdFrom", "createdBefore", "fromDate", "beforeDate", "timeZone", "asOf")
	if err != nil {
		return monitoring.TaskCohort{}, err
	}
	filter := monitoring.TaskCohort{WorkspaceID: query.Get("workspaceId"), Filters: taskFilters(query)}
	if query.Has("fromDate") || query.Has("beforeDate") || query.Has("timeZone") {
		if query.Has("createdFrom") || query.Has("createdBefore") {
			return monitoring.TaskCohort{}, identity.ErrInvalid
		}
		filter.FromDate, filter.BeforeDate, filter.TimeZone = query.Get("fromDate"), query.Get("beforeDate"), query.Get("timeZone")
	} else {
		filter.CreatedFrom, err = time.Parse(time.RFC3339Nano, query.Get("createdFrom"))
		if err != nil {
			return monitoring.TaskCohort{}, err
		}
		filter.CreatedBefore, err = time.Parse(time.RFC3339Nano, query.Get("createdBefore"))
		if err != nil {
			return monitoring.TaskCohort{}, err
		}
	}
	if value := query.Get("asOf"); value != "" {
		asOf, err := time.Parse(time.RFC3339Nano, value)
		if err != nil {
			return monitoring.TaskCohort{}, err
		}
		filter.AsOf = &asOf
	}
	return filter, nil
}

func taskQueryValues(c *gin.Context, fields ...string) (url.Values, error) {
	fields = append(fields, "actorId", "taskId", "projectId", "skillId", "status", "failurePhase", "failureReason", "failureCause")
	return singleQueryValues(c.Request.URL.RawQuery, fields...)
}

func taskFilters(query url.Values) monitoring.TaskFilters {
	value := func(name string) *string {
		if v := query.Get(name); v != "" {
			return &v
		}
		return nil
	}
	return monitoring.TaskFilters{
		ActorID: value("actorId"), TaskID: value("taskId"), ProjectID: value("projectId"), SkillID: value("skillId"),
		Status: value("status"), FailurePhase: value("failurePhase"), FailureReason: value("failureReason"), FailureCause: value("failureCause"),
	}
}

func singleQueryValues(raw string, fields ...string) (url.Values, error) {
	query, err := url.ParseQuery(raw)
	if err != nil {
		return nil, err
	}
	for _, field := range fields {
		if values, ok := query[field]; ok && (len(values) != 1 || values[0] == "") {
			return nil, identity.ErrInvalid
		}
	}
	return query, nil
}
