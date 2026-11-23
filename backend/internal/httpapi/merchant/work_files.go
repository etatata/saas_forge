package merchant

import (
	"bytes"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"dianying.local/backend/internal/application"
	"dianying.local/backend/internal/assets"
	"dianying.local/backend/internal/httpapi/middleware"
	"dianying.local/backend/internal/httpapi/protocol"
	"dianying.local/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

var workFactsDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)

type workPackageSelectionInput struct {
	TaskID        string `json:"taskId"`
	WorkVersionID string `json:"workVersionId"`
	FileID        string `json:"fileId"`
	FileVersionID string `json:"fileVersionId"`
	SHA256        string `json:"sha256"`
	Confirmation  string `json:"confirmation"`
}

type workPackageInput struct {
	Items []workPackageSelectionInput `json:"items"`
}

type workPackageResponse struct {
	Archive    []byte   `json:"archive,omitempty"`
	Restricted []string `json:"restricted"`
}

type workPackageFactsResponse struct {
	Code          string                                     `json:"code"`
	Confirmations []application.WorkPackageFactsConfirmation `json:"confirmations"`
}

func RegisterWorkFiles(r *gin.Engine, auth *identity.Service, service *application.Service) {
	if service == nil {
		return
	}
	works := r.Group("/api/v1/workspaces/:wid",
		func(c *gin.Context) { c.Header("Cache-Control", "private, no-store") },
		middleware.BrowserPolicy(auth, identity.Merchant),
		middleware.RequireSession(auth, identity.Merchant, "merchantSession"))
	works.GET("/works", func(c *gin.Context) {
		if len(c.Request.URL.RawQuery) > 128 {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		query, err := url.ParseQuery(c.Request.URL.RawQuery)
		if err != nil || len(query) > 1 || len(query) == 1 && (len(query["after"]) != 1 || query.Get("after") == "") {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		out, err := service.ListWorkReviews(c.Request.Context(), workspaceSession(c), c.Param("wid"), query.Get("after"))
		writeWorkActionResult(c, out, err)
	})
	works.POST("/projects/:project/work-package", func(c *gin.Context) {
		var in workPackageInput
		if !protocol.DecodeLimited(c, &in, 64<<10) {
			return
		}
		if len(in.Items) == 0 || len(in.Items) > 16 {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		selection := make([]application.WorkPackageSelection, len(in.Items))
		for i, item := range in.Items {
			if item.Confirmation != "" && !workFactsDigest.MatchString(item.Confirmation) {
				protocol.IdentityError(c, identity.ErrInvalid)
				return
			}
			selection[i] = application.WorkPackageSelection{
				Resource: application.WorkFileResource{
					ProjectID: c.Param("project"), TaskID: item.TaskID, WorkVersionID: item.WorkVersionID,
					FileID: item.FileID, FileVersionID: item.FileVersionID, SHA256: item.SHA256,
				},
				Confirmation: item.Confirmation,
			}
		}
		out, err := service.ReadSelectedWorkPackage(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), selection)
		if len(out.FactsConfirmations) > 0 {
			const code = "WORK_FACTS_CONFIRMATION_REQUIRED"
			protocol.SetErrorCode(c, code)
			c.JSON(http.StatusConflict, workPackageFactsResponse{Code: code, Confirmations: out.FactsConfirmations})
			return
		}
		if err != nil {
			writeWorkActionResult(c, out, err)
			return
		}
		c.Header("Cache-Control", "private, no-store")
		c.JSON(http.StatusOK, workPackageResponse{Archive: out.Archive, Restricted: out.Restricted})
	})
	works.GET("/works/:work/versions", func(c *gin.Context) {
		if len(c.Request.URL.RawQuery) > 128 {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		query, err := url.ParseQuery(c.Request.URL.RawQuery)
		if err != nil || len(query) > 1 || len(query) == 1 && (len(query["after"]) != 1 || query.Get("after") == "") {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		out, err := service.ListWorkVersionHistory(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("work"), query.Get("after"))
		writeWorkActionResult(c, out, err)
	})
	works.GET("/work-materials", func(c *gin.Context) {
		query, err := url.ParseQuery(c.Request.URL.RawQuery)
		if len(c.Request.URL.RawQuery) > 128 || err != nil || len(query) > 1 || len(query) == 1 && (len(query["after"]) != 1 || query.Get("after") == "") {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		out, err := service.ListWorkMaterials(c.Request.Context(), workspaceSession(c), c.Param("wid"), query.Get("after"))
		writeWorkActionResult(c, out, err)
	})
	g := works.Group("/projects/:project/works/:workVersion")
	g.POST("/material", func(c *gin.Context) {
		var in struct {
			TaskID        string `json:"taskId"`
			FileID        string `json:"fileId"`
			FileVersionID string `json:"fileVersionId"`
			SHA256        string `json:"sha256"`
			Confirmation  string `json:"confirmation"`
		}
		if !protocol.DecodeLimited(c, &in, 2<<10) {
			return
		}
		if in.Confirmation != "" && !workFactsDigest.MatchString(in.Confirmation) {
			protocol.IdentityError(c, identity.ErrInvalid)
			return
		}
		ref := application.WorkFileResource{ProjectID: c.Param("project"), WorkVersionID: c.Param("workVersion"),
			TaskID: in.TaskID, FileID: in.FileID, FileVersionID: in.FileVersionID, SHA256: in.SHA256}
		out, err := service.SaveWorkMaterial(c.Request.Context(), workspaceSession(c), c.Param("wid"), ref, in.Confirmation)
		if !writeWorkFactsConflict(c, err) {
			writeWorkActionResult(c, out, err)
		}
	})
	g.GET("", func(c *gin.Context) {
		out, err := service.ReadWorkReviewVersion(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("workVersion"))
		if errors.Is(err, application.ErrWorkFileUnavailable) {
			protocol.PublicError(c, 503, "SERVICE_UNAVAILABLE", "service.unavailable")
			return
		}
		if err != nil {
			storyboardFailure(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
	g.GET("/inspections", func(c *gin.Context) {
		out, err := service.ReadWorkInspections(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("workVersion"))
		writeWorkActionResult(c, out, err)
	})
	g.POST("/sample-continuation", func(c *gin.Context) {
		var in application.SampleContinuationInput
		if !protocol.DecodeLimited(c, &in, 2<<10) {
			return
		}
		in.ActionID = c.GetHeader("Idempotency-Key")
		out, err := service.ContinueSampleProduction(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("workVersion"), in)
		writeWorkActionResult(c, out, err)
	})
	g.POST("/acceptance", func(c *gin.Context) {
		var in application.WorkAcceptanceInput
		if !protocol.DecodeLimited(c, &in, 2<<10) {
			return
		}
		in.ActionID = c.GetHeader("Idempotency-Key")
		out, err := service.AcceptWorkVersion(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("workVersion"), in)
		writeWorkActionResult(c, out, err)
	})
	g.POST("/quality-appeals", func(c *gin.Context) {
		var in application.WorkAppealInput
		if !protocol.DecodeLimited(c, &in, 2<<10) {
			return
		}
		in.ActionID = c.GetHeader("Idempotency-Key")
		out, err := service.OpenWorkAppeal(c.Request.Context(), workspaceSession(c), c.Param("wid"), c.Param("project"), c.Param("workVersion"), in)
		writeWorkActionResult(c, out, err)
	})
	g.GET("/file",
		func(c *gin.Context) {
			if len(c.Request.URL.RawQuery) > 1024 {
				protocol.IdentityError(c, identity.ErrInvalid)
				return
			}
			query, err := url.ParseQuery(c.Request.URL.RawQuery)
			if err != nil || len(query) != 5 {
				protocol.IdentityError(c, identity.ErrInvalid)
				return
			}
			for _, key := range []string{"taskId", "fileId", "fileVersionId", "sha256", "purpose"} {
				if len(query[key]) != 1 || query.Get(key) == "" {
					protocol.IdentityError(c, identity.ErrInvalid)
					return
				}
			}
			ref := application.WorkFileResource{
				ProjectID: c.Param("project"), TaskID: query.Get("taskId"), WorkVersionID: c.Param("workVersion"),
				FileID: query.Get("fileId"), FileVersionID: query.Get("fileVersionId"), SHA256: query.Get("sha256"),
			}
			purpose := application.WorkFilePurpose(query.Get("purpose"))
			confirmations := c.Request.Header.Values("Work-Facts-Confirmation")
			if len(confirmations) > 1 || len(confirmations) == 1 && (purpose != application.WorkExport || !workFactsDigest.MatchString(confirmations[0])) {
				protocol.IdentityError(c, identity.ErrInvalid)
				return
			}
			data, err := service.ReadWorkFile(c.Request.Context(), workspaceSession(c), c.Param("wid"), ref, purpose, confirmations...)
			if writeWorkFactsConflict(c, err) {
				return
			}
			if errors.Is(err, assets.ErrUnavailable) || errors.Is(err, application.ErrWorkFileUnavailable) {
				protocol.PublicError(c, 503, "SERVICE_UNAVAILABLE", "service.unavailable")
				return
			}
			if err != nil {
				storyboardFailure(c, err)
				return
			}
			serveWorkBytes(c.Writer, c.Request, purpose, data)
		})
}

func writeWorkFactsConflict(c *gin.Context, err error) bool {
	var facts *application.WorkFactsConfirmation
	if !errors.As(err, &facts) {
		return false
	}
	const code = "WORK_FACTS_CONFIRMATION_REQUIRED"
	protocol.SetErrorCode(c, code)
	c.JSON(http.StatusConflict, gin.H{"code": code, "confirmation": facts.Confirmation, "changes": facts.Changes})
	return true
}

func writeWorkActionResult(c *gin.Context, receipt any, err error) {
	if errors.Is(err, application.ErrWorkFileUnavailable) {
		protocol.PublicError(c, 503, "SERVICE_UNAVAILABLE", "service.unavailable")
		return
	}
	if err != nil {
		storyboardFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, receipt)
}

func serveWorkBytes(writer http.ResponseWriter, request *http.Request, purpose application.WorkFilePurpose, data []byte) {
	head := writer.Header()
	head.Set("Cache-Control", "private, no-store")
	head.Set("Content-Type", "video/mp4")
	if purpose == application.WorkReviewPlayback {
		head.Set("Content-Disposition", "inline")
	} else {
		head.Set("Content-Disposition", `attachment; filename="work.mp4"`)
	}
	http.ServeContent(privateWorkFileWriter{writer}, request, "work.mp4", time.Time{}, bytes.NewReader(data))
}

type privateWorkFileWriter struct{ http.ResponseWriter }

func (w privateWorkFileWriter) WriteHeader(status int) {
	// ServeContent clears cache headers on Range errors.
	w.Header().Set("Cache-Control", "private, no-store")
	if status >= 400 {
		w.Header().Del("Content-Disposition")
	}
	w.ResponseWriter.WriteHeader(status)
}
