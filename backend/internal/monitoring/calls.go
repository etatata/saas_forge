package monitoring

import (
	"context"
	"time"

	"dianying.local/backend/internal/ai"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/monitoring/permissions"
)

type CallFacts interface {
	ai.EvidenceQueries
	MetadataCaptureStates(context.Context, string, string, []string) (map[string][]string, error)
	SubmittedAttempt(context.Context, string, string) (ai.SubmittedAttemptSummary, bool, error)
	ListSubmittedAttempts(context.Context, ai.SubmittedAttemptFilter, *ai.AttemptListPosition, int) ([]ai.SubmittedAttemptListItem, error)
}
type CallReader interface {
	CallFacts
	RelatedTask(context.Context, string, string) (string, error)
	CallCosts(context.Context, ai.SubmittedAttemptSummary, string, *time.Time, *CostSnapshotRef) (CallCosts, error)
	AuthorizeCost(context.Context) error
	ListCallCosts(context.Context, []ai.SubmittedAttemptListItem, string) (map[string]CallListCosts, error)
	PeriodCosts(context.Context, CostPeriodFilter, []TaskCreationWindow) (CostPeriod, error)
}
type CallTransactions func(context.Context, string, func(CallReader) error) error

type Calls struct {
	within  CallTransactions
	actorID string
}

type EvidencePage struct {
	Items        []ai.Evidence
	NextSequence *int64
}

type CallAttempt = ai.SubmittedAttemptSummary

type CallDetail struct {
	Attempt               CallAttempt
	TaskID                string
	MetadataCaptureStates map[string][]string
	EvidencePage
}

func NewCalls(within CallTransactions, actorID string) *Calls {
	return &Calls{within: within, actorID: actorID}
}

func (service *Calls) ReadDetail(ctx context.Context, workspaceID, attemptID string, after int64, limit int) (CallDetail, error) {
	if service == nil || service.within == nil {
		return CallDetail{}, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var output CallDetail
	err := service.within(ctx, permissions.AICallRead, func(reader CallReader) error {
		if !resourceID.MatchString(attemptID) || workspaceID != "" && !resourceID.MatchString(workspaceID) || after < 0 || limit < 1 || limit > 100 {
			return kernel.ErrInvalid
		}
		attempt, found, err := reader.SubmittedAttempt(ctx, workspaceID, attemptID)
		if err != nil {
			return err
		}
		if !found {
			return kernel.ErrNotFound
		}
		output.Attempt = attempt
		output.TaskID, err = reader.RelatedTask(ctx, attempt.WorkspaceID, attempt.RunID)
		if err != nil {
			return err
		}
		output.EvidencePage, err = readEvidencePage(ctx, reader, attempt.WorkspaceID, attempt.ID, after, limit)
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(output.Items))
		for _, item := range output.Items {
			ids = append(ids, item.ID)
		}
		output.MetadataCaptureStates, err = reader.MetadataCaptureStates(ctx, attempt.WorkspaceID, attempt.ID, ids)
		return err
	})
	if err != nil {
		return CallDetail{}, err
	}
	return output, nil
}

func (service *Calls) ListEvidence(ctx context.Context, workspaceID, attemptID string, after int64, limit int) (EvidencePage, error) {
	output := EvidencePage{Items: []ai.Evidence{}}
	if service == nil || service.within == nil {
		return output, ErrUnavailable
	}
	err := service.within(ctx, permissions.AICallRead, func(reader CallReader) error {
		if !resourceID.MatchString(workspaceID) || !resourceID.MatchString(attemptID) {
			return kernel.ErrNotFound
		}
		if after < 0 || limit < 1 || limit > 100 {
			return kernel.ErrInvalid
		}
		found, err := reader.AttemptExists(ctx, workspaceID, attemptID)
		if err != nil {
			return err
		}
		if !found {
			return kernel.ErrNotFound
		}
		output, err = readEvidencePage(ctx, reader, workspaceID, attemptID, after, limit)
		return err
	})
	if err != nil {
		return EvidencePage{Items: []ai.Evidence{}}, err
	}
	return output, nil
}

func readEvidencePage(ctx context.Context, reader ai.EvidenceQueries, workspaceID, attemptID string, after int64, limit int) (EvidencePage, error) {
	page := EvidencePage{Items: []ai.Evidence{}}
	items, err := reader.AttemptEvidence(ctx, workspaceID, attemptID, after, limit+1)
	if err != nil {
		return page, err
	}
	if items != nil {
		page.Items = items
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		sequence := page.Items[limit-1].Sequence
		page.NextSequence = &sequence
	}
	return page, nil
}
