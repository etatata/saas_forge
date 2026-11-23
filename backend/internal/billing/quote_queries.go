package billing

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"strings"
)

type QuoteContext struct {
	Scope           json.RawMessage     `json:"scope"`
	ConfirmationID  string              `json:"confirmationId,omitempty"`
	UnitID          string              `json:"-"`
	Status          string              `json:"-"`
	ProjectRef      string              `json:"projectRef"`
	ProjectRevision int64               `json:"projectRevision"`
	Lines           []QuoteLineSnapshot `json:"lines"`
}

func (s *Service) QuoteContextTx(ctx context.Context, store Store, wid, id string) (QuoteContext, error) {
	row, err := store.ReadQuote(ctx, wid, id, false)
	if err != nil {
		return QuoteContext{}, err
	}
	out := QuoteContext{UnitID: row.ID, Status: row.Status}
	err = json.Unmarshal(row.Snapshot, &out)
	return out, err
}
func (s *Service) QuoteTx(ctx context.Context, store Store, wid, id string) (Quote, error) {
	row, err := store.ReadQuote(ctx, wid, id, false)
	if err != nil {
		return Quote{}, err
	}
	var snapshot struct {
		MaxCredits int64 `json:"maxCredits"`
	}
	if err := json.Unmarshal(row.Snapshot, &snapshot); err != nil {
		return Quote{}, err
	}
	out := Quote{ID: strings.TrimPrefix(row.Key, "quote:"), MaxCredits: snapshot.MaxCredits, Status: row.Status}
	if row.ExpiresAt != nil {
		out.ExpiresAt = row.ExpiresAt.UTC()
	}
	return out, nil
}
func (s *Service) ReplayQuoteTx(ctx context.Context, store Store, wid, id, hash string) (Quote, bool, error) {
	if id == "" || hash == "" {
		return Quote{}, false, kernel.ErrInvalid
	}
	row, found, err := store.FindQuote(ctx, id)
	if err != nil || !found {
		return Quote{}, false, err
	}
	var snapshot struct {
		RequestHash *string `json:"requestHash"`
	}
	if err := json.Unmarshal(row.Snapshot, &snapshot); err != nil {
		return Quote{}, false, err
	}
	if row.WorkspaceID != wid || snapshot.RequestHash == nil || *snapshot.RequestHash != hash {
		return Quote{}, false, kernel.ErrConflict
	}
	out, err := s.QuoteTx(ctx, store, wid, id)
	return out, true, err
}
