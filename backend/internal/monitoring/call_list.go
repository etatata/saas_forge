package monitoring

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"time"

	"dianying.local/backend/internal/ai"
	"dianying.local/backend/internal/billing"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring/permissions"
)

type CallListRequest struct {
	WorkspaceID, JobID             string
	FromDate, BeforeDate, TimeZone string
	CostPurpose                    string
}

type CallPage struct {
	Items      []ai.SubmittedAttemptListItem
	NextCursor *string
	Costs      map[string]CallListCosts
}

type CallListCosts struct {
	BillingUnitID string                `json:"billingUnitId"`
	Totals        []TaskReportCostTotal `json:"originalExpenses"`
}

func NewCallListCosts(unitID string, totals []billing.CostTotal) CallListCosts {
	return CallListCosts{BillingUnitID: unitID, Totals: taskReportCostTotals(totals)}
}

func (s *Calls) List(ctx context.Context, request CallListRequest, cursor string, limit int) (CallPage, error) {
	if s == nil || s.within == nil {
		return CallPage{}, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var output CallPage
	err := s.within(ctx, permissions.AICallRead, func(reader CallReader) error {
		if request.CostPurpose != "" {
			if !validTaskReportCostPurpose(request.CostPurpose) {
				return kernel.ErrInvalid
			}
			if err := reader.AuthorizeCost(ctx); err != nil {
				return err
			}
		}
		if request.WorkspaceID != "" && !resourceID.MatchString(request.WorkspaceID) ||
			request.JobID != "" && !resourceID.MatchString(request.JobID) || limit < 1 || limit > 100 || len(cursor) > 1024 {
			return kernel.ErrInvalid
		}
		windows, err := taskDateWindows(request.FromDate, request.BeforeDate, request.TimeZone)
		if err != nil {
			return err
		}
		filter := ai.SubmittedAttemptFilter{WorkspaceID: request.WorkspaceID, JobID: request.JobID, Windows: make([]ai.AttemptTimeWindow, 0, len(windows))}
		for _, window := range windows {
			filter.Windows = append(filter.Windows, ai.AttemptTimeWindow{From: window.From, Before: window.Before})
		}
		raw, _ := json.Marshal(request)
		digest := sha256.Sum256(raw)
		selection := hex.EncodeToString(digest[:])
		var after *ai.AttemptListPosition
		if cursor != "" {
			var position taskCursor
			raw, err := base64.RawURLEncoding.DecodeString(cursor)
			if err != nil || json.Unmarshal(raw, &position) != nil || position.ActorID != s.actorID ||
				position.WorkspaceID != request.WorkspaceID || position.Selection != selection ||
				position.CreatedAt.IsZero() || !resourceID.MatchString(position.ID) {
				return kernel.ErrInvalid
			}
			after = &ai.AttemptListPosition{PreparedAt: position.CreatedAt, ID: position.ID}
		}
		output.Items, err = reader.ListSubmittedAttempts(ctx, filter, after, limit+1)
		if err != nil {
			return err
		}
		if len(output.Items) > limit {
			output.Items = output.Items[:limit]
			tail := output.Items[limit-1]
			raw, _ := json.Marshal(taskCursor{WorkspaceID: request.WorkspaceID, ActorID: s.actorID, Selection: selection, CreatedAt: tail.PreparedAt, ID: tail.ID})
			next := base64.RawURLEncoding.EncodeToString(raw)
			output.NextCursor = &next
		}
		if request.CostPurpose != "" {
			output.Costs, err = reader.ListCallCosts(ctx, output.Items, request.CostPurpose)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return CallPage{}, err
	}
	return output, nil
}
