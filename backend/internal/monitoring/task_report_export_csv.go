package monitoring

import (
	"bytes"
	"context"
	"encoding/csv"
	"strconv"
	"strings"
	"time"
	"unicode"
)

func encodeTaskReportCSV(ctx context.Context, report TaskReport, items []TaskReportItem, includeCosts bool) ([]byte, error) {
	var output bytes.Buffer
	writer := csv.NewWriter(&output)
	header := []string{"snapshot_id", "snapshot_as_of", "criteria_version", "from_date", "before_date", "time_zone",
		"task_id", "workspace_id", "project_id", "task_created_at", "outcome", "outcome_revision"}
	costHeader := []string{"cost_event_id", "cost_revision", "cost_state", "cost_currency", "cost_actual",
		"cost_estimate", "cost_estimate_currency", "cost_unit", "cost_quantity", "cost_source", "cost_evidence_id",
		"cost_allocation_state", "cost_adjustment_delta", "cost_adjustment_reason", "cost_fx_cny", "cost_share_unit_id", "cost_share_actual"}
	if includeCosts {
		header = append(header, costHeader...)
	}
	if err := writer.Write(header); err != nil {
		return nil, err
	}
	originals := make(map[string]struct{})
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row := []string{csvText(report.ID), csvTime(report.Summary.AsOf), csvText(report.CriteriaVersion),
			csvText(report.FromDate), csvText(report.BeforeDate), csvText(report.TimeZone), csvText(item.ID),
			csvText(item.WorkspaceID), csvText(item.ProjectID), csvTime(item.CreatedAt), csvText(item.Outcome), strconv.FormatInt(item.OutcomeRevision, 10)}
		if !includeCosts || len(item.CostEvidence) == 0 {
			if includeCosts {
				row = append(row, make([]string, len(costHeader))...)
			}
			if err := writer.Write(row); err != nil {
				return nil, err
			}
			continue
		}
		for _, expense := range item.CostEvidence {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			_, printed := originals[expense.EventID]
			originals[expense.EventID] = struct{}{}
			if len(expense.EffectiveShares) == 0 {
				if err := writer.Write(append(row, exportCostCells(expense, !printed, TaskReportCostShare{})...)); err != nil {
					return nil, err
				}
				continue
			}
			for index, share := range expense.EffectiveShares {
				if err := writer.Write(append(row, exportCostCells(expense, !printed && index == 0, share)...)); err != nil {
					return nil, err
				}
			}
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

func exportCostCells(expense TaskReportCostEvidence, showOriginal bool, share TaskReportCostShare) []string {
	var actual, estimate, estimateCurrency, quantity, delta, reason, fx string
	if showOriginal {
		actual, quantity = csvDecimal(expense.Actual), csvDecimal(expense.Quantity)
	}
	if expense.Estimate != nil {
		estimateCurrency = csvText(expense.Estimate.Currency)
		if showOriginal {
			estimate = csvDecimal(&expense.Estimate.Amount)
		}
	}
	if expense.Adjustment != nil {
		reason = csvText(expense.Adjustment.ReasonCode)
		if showOriginal {
			delta = csvDecimal(expense.Adjustment.Delta)
		}
	}
	if expense.FX != nil {
		fx = csvDecimal(&expense.FX.RateCNY)
	}
	return []string{csvText(expense.EventID), strconv.FormatInt(expense.Revision, 10), csvText(expense.State),
		csvText(expense.Currency), actual, estimate, estimateCurrency, csvText(expense.Unit),
		quantity, csvText(expense.SourceRef), csvText(expense.EvidenceID), csvText(expense.AllocationState), delta, reason, fx,
		csvText(share.UnitID), csvDecimal(&share.Amount)}
}

func csvTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func csvText(value string) string {
	next := strings.TrimLeftFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	})
	if strings.ContainsAny(value[:len(value)-len(next)], "\t\r\n") || strings.HasPrefix(next, "=") ||
		strings.HasPrefix(next, "+") || strings.HasPrefix(next, "-") || strings.HasPrefix(next, "@") {
		return "'" + value
	}
	return value
}

func csvDecimal(value *string) string {
	if value == nil {
		return ""
	}
	raw := *value
	digits := strings.TrimPrefix(raw, "-")
	integer, fraction, hasFraction := strings.Cut(digits, ".")
	if integer == "" || strings.ContainsFunc(integer, notDecimalDigit) || (hasFraction && (fraction == "" || strings.ContainsFunc(fraction, notDecimalDigit))) {
		return csvText(raw)
	}
	return raw
}

func notDecimalDigit(r rune) bool { return r < '0' || r > '9' }
