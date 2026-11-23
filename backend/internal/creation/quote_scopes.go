package creation

import (
	"context"
	"dianying.local/backend/internal/kernel"
)

type QuoteTaskScope struct {
	RequestID, VideoTaskID, Status string
	Intents                        []QuoteIntentScope
}
type QuoteIntentScope struct{ ConfirmationID, Stage string }
type QuoteProjectContext struct {
	Tasks                            []QuoteTaskScope
	DocumentRevision, DocumentDigest string
}
type QuoteScopeStore interface {
	ReadQuoteProjectContext(context.Context, string, string) (QuoteProjectContext, error)
}

// CurrentQuoteScopesTx includes current heads even when their project revision
// is stale. Consumption belongs to billing; terminal tasks cannot request fees.
func (s *Service) CurrentQuoteScopesTx(ctx context.Context, store QuoteScopeStore, wid, project string) (QuoteProjectContext, error) {
	if s == nil || store == nil {
		return QuoteProjectContext{}, ErrUnavailable
	}
	if !projectID.MatchString(wid) || !projectID.MatchString(project) {
		return QuoteProjectContext{}, kernel.ErrInvalid
	}
	out, err := store.ReadQuoteProjectContext(ctx, wid, project)
	if err != nil {
		return QuoteProjectContext{}, err
	}
	active := make([]QuoteTaskScope, 0, len(out.Tasks))
	for _, task := range out.Tasks {
		switch task.Status {
		case "awaiting_input", "awaiting_confirmation", "queued", "running":
			active = append(active, task)
		case "succeeded", "failed", "canceled", "user_not_continued":
		default:
			return QuoteProjectContext{}, ErrUnavailable
		}
	}
	out.Tasks = active
	return out, nil
}
