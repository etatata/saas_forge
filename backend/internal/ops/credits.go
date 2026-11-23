// Package ops owns operational requests and audit facts. Wallet and execution
// truth remains with the respective domains and is composed in one transaction.
package ops

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/ops/permissions"
)

var ErrUnavailable = errors.New("operational credit service unavailable")
var ErrCreditSourceUnavailable = fmt.Errorf("verified nonpurchase credit source unavailable: %w", kernel.ErrConflict)
var creditID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var creditReference = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
var creditEvidence = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,255}$`)
var creditInteger = regexp.MustCompile(`^[1-9][0-9]{0,18}$`)
var signedCreditInteger = regexp.MustCompile(`^-?[1-9][0-9]{0,18}$`)

type CreditInput struct {
	WorkspaceID string `json:"workspaceId"`
	BusinessRef string `json:"businessRef"`
	Kind        string `json:"kind"`
	Credits     string `json:"credits"`
	Reason      string `json:"reason"`
	EvidenceRef string `json:"evidenceRef"`
	SourceLotID string `json:"sourceLotId,omitempty"`
}
type CreditRequest struct {
	ID        string      `json:"id"`
	ActorID   string      `json:"actorId"`
	Input     CreditInput `json:"input"`
	CreatedAt time.Time   `json:"createdAt"`
}
type CreditPosting struct {
	RequestID   string `json:"requestId"`
	WorkspaceID string `json:"workspaceId"`
	LedgerID    string `json:"ledgerId"`
	LotID       string `json:"lotId"`
	Credits     string `json:"credits"`
}
type CreditReceipt struct {
	ID         string        `json:"id"`
	Request    CreditRequest `json:"request"`
	Posting    CreditPosting `json:"posting"`
	RecordedAt time.Time     `json:"recordedAt"`
}
type CreditStore interface {
	RequireCreditWorkspace(context.Context, string) error
	LockCreditBusiness(context.Context, string) error
	FindCreditRequest(context.Context, string) (CreditRequest, bool, error)
	FindCreditReceipt(context.Context, string) (CreditReceipt, bool, error)
	InsertCreditRequest(context.Context, CreditRequest) error
	InsertCreditReceipt(context.Context, CreditReceipt) error
}
type CreditPoster func(context.Context, CreditRequest) (CreditPosting, error)
type Transactions func(context.Context, identity.Session, string, func(CreditStore, string, CreditPoster) error) error
type Service struct {
	transactions Transactions
	now          kernel.Clock
}

func New(transactions Transactions, now kernel.Clock) (*Service, error) {
	if transactions == nil {
		return nil, ErrUnavailable
	}
	if now == nil {
		now = time.Now
	}
	return &Service{transactions: transactions, now: now}, nil
}
func canonicalCreditInput(in CreditInput) (CreditInput, error) {
	in.Reason = strings.TrimSpace(in.Reason)
	if !creditID.MatchString(in.WorkspaceID) || !creditReference.MatchString(in.BusinessRef) || !creditEvidence.MatchString(in.EvidenceRef) || !signedCreditInteger.MatchString(in.Credits) || (in.Kind != "trial" && in.Kind != "compensation" && in.Kind != "adjustment") || !utf8.ValidString(in.Reason) || utf8.RuneCountInString(in.Reason) < 1 || utf8.RuneCountInString(in.Reason) > 500 {
		return CreditInput{}, kernel.ErrInvalid
	}
	amount, err := strconv.ParseInt(in.Credits, 10, 64)
	if err != nil || amount == math.MinInt64 {
		return CreditInput{}, kernel.ErrInvalid
	}
	if amount < 0 {
		if in.Kind != "adjustment" || !creditID.MatchString(in.SourceLotID) {
			return CreditInput{}, kernel.ErrInvalid
		}
	} else if in.SourceLotID != "" {
		return CreditInput{}, kernel.ErrInvalid
	}
	for _, r := range in.Reason {
		if unicode.IsControl(r) {
			return CreditInput{}, kernel.ErrInvalid
		}
	}
	return in, nil
}

// AdjustCredits records an authorized operational intent and its original
// posting atomically. Debits require a specified, verified nonpurchase lot.
func (s *Service) AdjustCredits(ctx context.Context, session identity.Session, input CreditInput) (CreditReceipt, error) {
	in, err := canonicalCreditInput(input)
	if err != nil {
		return CreditReceipt{}, err
	}
	if s == nil || s.transactions == nil {
		return CreditReceipt{}, ErrUnavailable
	}
	var out CreditReceipt
	err = s.transactions(ctx, session, permissions.CreditsAdjust, func(store CreditStore, actor string, post CreditPoster) error {
		if store == nil || post == nil {
			return ErrUnavailable
		}
		if !creditID.MatchString(actor) {
			return kernel.ErrForbidden
		}
		if err := store.LockCreditBusiness(ctx, in.BusinessRef); err != nil {
			return err
		}
		request, found, err := store.FindCreditRequest(ctx, in.BusinessRef)
		if err != nil {
			return err
		}
		if found {
			if request.Input != in {
				return kernel.ErrConflict
			}
			receipt, found, err := store.FindCreditReceipt(ctx, request.ID)
			if err != nil {
				return err
			}
			if !found || receipt.Request != request || !validCreditPosting(request, receipt.Posting) || !creditID.MatchString(receipt.ID) || receipt.RecordedAt.IsZero() {
				return kernel.ErrConflict
			}
			out = receipt
			return nil
		}
		at := s.now().UTC().Truncate(time.Microsecond)
		if at.IsZero() {
			return kernel.ErrInvalid
		}
		request = CreditRequest{ID: kernel.NewID(), ActorID: actor, Input: in, CreatedAt: at}
		if err := store.RequireCreditWorkspace(ctx, in.WorkspaceID); err != nil {
			return err
		}
		if err := store.InsertCreditRequest(ctx, request); err != nil {
			return err
		}
		posting, err := post(ctx, request)
		if err != nil {
			return err
		}
		if !validCreditPosting(request, posting) {
			return kernel.ErrConflict
		}
		at = s.now().UTC().Truncate(time.Microsecond)
		if at.IsZero() {
			return kernel.ErrInvalid
		}
		receipt := CreditReceipt{ID: kernel.NewID(), Request: request, Posting: posting, RecordedAt: at}
		if err := store.InsertCreditReceipt(ctx, receipt); err != nil {
			return err
		}
		out = receipt
		return nil
	})
	if err != nil {
		return CreditReceipt{}, err
	}
	return out, nil
}
func validCreditPosting(request CreditRequest, p CreditPosting) bool {
	return p.RequestID == request.ID && p.WorkspaceID == request.Input.WorkspaceID && p.Credits == request.Input.Credits && creditID.MatchString(p.LedgerID) && creditID.MatchString(p.LotID)
}
