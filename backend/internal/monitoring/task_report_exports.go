package monitoring

import (
	"context"
	"errors"
	"fmt"
	"time"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring/permissions"
)

type TaskReportExportRequest struct {
	Fields  string `json:"fields"`
	Purpose string `json:"purpose"`
}

type TaskReportExport struct {
	ID       string `json:"id"`
	ReportID string `json:"reportId"`
	TaskReportExportRequest
}

func (s *TaskReports) PrepareExport(ctx context.Context, reportID string, request TaskReportExportRequest) (TaskReportExport, error) {
	if s == nil || s.within == nil {
		return TaskReportExport{}, ErrUnavailable
	}
	if !resourceID.MatchString(reportID) || (request.Fields != "tasks" && request.Fields != "costs") || !validTaskReportCostPurpose(request.Purpose) {
		return TaskReportExport{}, kernel.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var output TaskReportExport
	prepare := func(store TaskReportStore) error {
		if err := store.AuthorizeTaskReportExport(ctx, request.Fields == "costs"); err != nil {
			return err
		}
		report, _, err := store.ReadTaskReport(ctx, reportID, 0, 0)
		if err != nil {
			return err
		}
		if request.Fields == "costs" && report.Costs == nil {
			return kernel.ErrNotFound
		}
		output, err = store.SaveTaskReportExport(ctx, TaskReportExport{ID: kernel.NewID(), ReportID: reportID, TaskReportExportRequest: request})
		if err != nil {
			return err
		}
		return auditReportExport(ctx, store, output, report, "prepare")
	}
	err := s.within(ctx, permissions.Export, prepare)
	if errors.Is(err, ErrReportActionRace) {
		err = s.within(ctx, permissions.Export, prepare)
	}
	if err != nil {
		return TaskReportExport{}, err
	}
	return output, nil
}

func (s *TaskReports) DownloadExport(ctx context.Context, reportID, exportID string) ([]byte, error) {
	if s == nil || s.within == nil {
		return nil, ErrUnavailable
	}
	if !resourceID.MatchString(reportID) || !resourceID.MatchString(exportID) {
		return nil, kernel.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var output []byte
	err := s.within(ctx, permissions.Export, func(store TaskReportStore) error {
		existing, err := store.FindTaskReportExport(ctx, reportID, exportID)
		if err != nil {
			return err
		}
		costs := existing.Fields == "costs"
		if err := store.AuthorizeTaskReportExport(ctx, costs); err != nil {
			return err
		}
		report, items, err := store.ReadTaskReport(ctx, reportID, 0, maxReportItems)
		if err != nil {
			return err
		}
		if int64(len(items)) != report.Summary.Total || costs && report.Costs == nil {
			return kernel.ErrConflict
		}
		output, err = encodeTaskReportCSV(ctx, report, items, costs)
		if err != nil {
			return err
		}
		return auditReportExport(ctx, store, existing, report, "download")
	})
	if err != nil {
		return nil, err
	}
	return output, nil
}

func auditReportExport(ctx context.Context, store TaskReportStore, export TaskReportExport, report TaskReport, operation string) error {
	details := map[string]any{"reportId": report.ID, "fields": export.Fields, "purpose": export.Purpose,
		"operation": operation, "asOf": report.Summary.AsOf, "workspaceId": report.WorkspaceID, "result": "authorized"}
	if err := store.AuditTaskReportExport(ctx, export.ID, details); err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return nil
}
