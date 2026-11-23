package ops

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"time"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/ops/permissions"
)

type CreditPosition struct {
	CreatedAt time.Time
	ID        string
}
type CreditReader interface {
	RequireCreditWorkspace(context.Context, string) error
	CreditHistory(context.Context, string, *CreditPosition, int, bool) ([]CreditReceipt, error)
	CreditSourceAvailable(context.Context, string, CreditReceipt) (string, error)
}
type CreditReadTransactions func(context.Context, string, func(CreditReader) error) error
type CreditQueries struct {
	within CreditReadTransactions
	actor  string
	now    kernel.Clock
}
type CreditPageInfo struct {
	NextCursor *string `json:"nextCursor"`
}
type CreditPage struct {
	Items    []CreditReceipt `json:"items"`
	ReadAt   time.Time       `json:"readAt"`
	PageInfo CreditPageInfo  `json:"pageInfo"`
}
type CreditSource struct {
	Receipt          CreditReceipt `json:"receipt"`
	AvailableCredits string        `json:"availableCredits"`
}
type CreditSourcePage struct {
	Items    []CreditSource `json:"items"`
	ReadAt   time.Time      `json:"readAt"`
	PageInfo CreditPageInfo `json:"pageInfo"`
}
type creditCursor struct {
	Workspace, Actor, Kind, ID string
	CreatedAt                  time.Time
}

func NewCreditQueries(within CreditReadTransactions, actor string, now kernel.Clock) *CreditQueries {
	if now == nil {
		now = time.Now
	}
	return &CreditQueries{within: within, actor: actor, now: now}
}
func (s *CreditQueries) list(ctx context.Context, wid, cursor string, limit int, sources bool, consume func(CreditReader, []CreditReceipt, time.Time, CreditPageInfo) error) error {
	if s == nil || s.within == nil {
		return ErrUnavailable
	}
	return s.within(ctx, permissions.CreditsRead, func(reader CreditReader) error {
		if reader == nil {
			return ErrUnavailable
		}
		if !creditID.MatchString(wid) {
			return kernel.ErrNotFound
		}
		if limit < 1 || limit > 100 || len(cursor) > 1024 {
			return kernel.ErrInvalid
		}
		kind := "history"
		if sources {
			kind = "sources"
		}
		var after *CreditPosition
		if cursor != "" {
			var c creditCursor
			raw, err := base64.RawURLEncoding.DecodeString(cursor)
			if err != nil || json.Unmarshal(raw, &c) != nil || c.Workspace != wid || c.Actor != s.actor || c.Kind != kind || !creditID.MatchString(c.ID) || c.CreatedAt.IsZero() {
				return kernel.ErrInvalid
			}
			after = &CreditPosition{CreatedAt: c.CreatedAt, ID: c.ID}
		}
		if err := reader.RequireCreditWorkspace(ctx, wid); err != nil {
			return err
		}
		items, err := reader.CreditHistory(ctx, wid, after, limit+1, sources)
		if err != nil {
			return err
		}
		if items == nil {
			items = []CreditReceipt{}
		}
		info := CreditPageInfo{}
		if len(items) > limit {
			items = items[:limit]
			tail := items[limit-1].Request
			raw, _ := json.Marshal(creditCursor{Workspace: wid, Actor: s.actor, Kind: kind, ID: tail.ID, CreatedAt: tail.CreatedAt})
			next := base64.RawURLEncoding.EncodeToString(raw)
			info.NextCursor = &next
		}
		return consume(reader, items, s.now().UTC().Truncate(time.Microsecond), info)
	})
}
func (s *CreditQueries) ListHistory(ctx context.Context, wid, cursor string, limit int) (CreditPage, error) {
	out := CreditPage{Items: []CreditReceipt{}}
	err := s.list(ctx, wid, cursor, limit, false, func(_ CreditReader, items []CreditReceipt, at time.Time, info CreditPageInfo) error {
		out = CreditPage{Items: items, ReadAt: at, PageInfo: info}
		return nil
	})
	if err != nil {
		return CreditPage{Items: []CreditReceipt{}}, err
	}
	return out, nil
}
func (s *CreditQueries) ListSources(ctx context.Context, wid, cursor string, limit int) (CreditSourcePage, error) {
	out := CreditSourcePage{Items: []CreditSource{}}
	err := s.list(ctx, wid, cursor, limit, true, func(reader CreditReader, items []CreditReceipt, at time.Time, info CreditPageInfo) error {
		for _, r := range items {
			available, err := reader.CreditSourceAvailable(ctx, wid, r)
			if err != nil {
				return err
			}
			n, err := strconv.ParseInt(available, 10, 64)
			if err != nil || n < 0 {
				return kernel.ErrConflict
			}
			out.Items = append(out.Items, CreditSource{Receipt: r, AvailableCredits: available})
		}
		out.ReadAt, out.PageInfo = at, info
		return nil
	})
	if err != nil {
		return CreditSourcePage{Items: []CreditSource{}}, err
	}
	return out, nil
}
