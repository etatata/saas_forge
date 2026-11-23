package ops

import (
	"context"
	"errors"
	"testing"
	"time"

	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
)

type creditMemory struct {
	CreditStore
	request                 *CreditRequest
	receipt                 *CreditReceipt
	requests, posts, audits int
}

func (m *creditMemory) LockCreditBusiness(context.Context, string) error     { return nil }
func (m *creditMemory) RequireCreditWorkspace(context.Context, string) error { return nil }
func (m *creditMemory) FindCreditRequest(_ context.Context, _ string) (CreditRequest, bool, error) {
	if m.request == nil {
		return CreditRequest{}, false, nil
	}
	return *m.request, true, nil
}
func (m *creditMemory) FindCreditReceipt(_ context.Context, _ string) (CreditReceipt, bool, error) {
	if m.receipt == nil {
		return CreditReceipt{}, false, nil
	}
	return *m.receipt, true, nil
}
func (m *creditMemory) InsertCreditRequest(_ context.Context, r CreditRequest) error {
	m.request = &r
	m.requests++
	return nil
}
func (m *creditMemory) InsertCreditReceipt(_ context.Context, r CreditReceipt) error {
	m.receipt = &r
	m.audits++
	return nil
}
func creditInput() CreditInput {
	return CreditInput{WorkspaceID: kernel.NewID(), BusinessRef: "synthetic:trial-42", Kind: "trial", Credits: "300", Reason: "合成受控试用批准", EvidenceRef: "approval:fixture-42"}
}
func creditService(t *testing.T, m *creditMemory, actor string, permissionErr error) *Service {
	t.Helper()
	s, err := New(func(ctx context.Context, _ identity.Session, permission string, fn func(CreditStore, string, CreditPoster) error) error {
		if permission != "credits.adjust" {
			t.Fatal("wrong permission", permission)
		}
		if permissionErr != nil {
			return permissionErr
		}
		return fn(m, actor, func(_ context.Context, r CreditRequest) (CreditPosting, error) {
			m.posts++
			return CreditPosting{RequestID: r.ID, WorkspaceID: r.Input.WorkspaceID, LedgerID: kernel.NewID(), LotID: kernel.NewID(), Credits: r.Input.Credits}, nil
		})
	}, func() time.Time { return time.Date(2026, 11, 14, 2, 0, 0, 0, time.UTC) })
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func TestCreditOperationDeduplicatesBusinessAcrossActorsAndRejectsChangedMeaning(t *testing.T) {
	ctx := context.Background()
	m := &creditMemory{}
	one := creditService(t, m, kernel.NewID(), nil)
	in := creditInput()
	first, err := one.AdjustCredits(ctx, identity.Session{}, in)
	if err != nil || first.Request.Input != in || first.Posting.RequestID != first.Request.ID || m.requests != 1 || m.posts != 1 || m.audits != 1 {
		t.Fatal(first, err)
	}
	two := creditService(t, m, kernel.NewID(), nil)
	replay, err := two.AdjustCredits(ctx, identity.Session{}, in)
	if err != nil || replay.ID != first.ID || replay.Request.ActorID != first.Request.ActorID || m.posts != 1 || m.audits != 1 {
		t.Fatal("duplicate business posted again", replay, err)
	}
	for _, change := range []func(*CreditInput){func(v *CreditInput) { v.WorkspaceID = kernel.NewID() }, func(v *CreditInput) { v.Kind = "compensation" }, func(v *CreditInput) { v.Credits = "301" }, func(v *CreditInput) { v.EvidenceRef = "approval:other" }, func(v *CreditInput) { v.Reason = "不同批准" }} {
		changed := in
		change(&changed)
		if _, err := two.AdjustCredits(ctx, identity.Session{}, changed); !errors.Is(err, kernel.ErrConflict) || m.posts != 1 {
			t.Fatal("business key changed meaning", changed, err)
		}
	}
}
func TestCreditOperationRequiresPermissionAndEvidenceBeforePosting(t *testing.T) {
	ctx := context.Background()
	m := &creditMemory{}
	s := creditService(t, m, kernel.NewID(), kernel.ErrForbidden)
	if _, err := s.AdjustCredits(ctx, identity.Session{}, creditInput()); !errors.Is(err, kernel.ErrForbidden) || m.requests != 0 || m.posts != 0 {
		t.Fatal("unprivileged posting", err)
	}
	s = creditService(t, m, kernel.NewID(), nil)
	for _, change := range []func(*CreditInput){func(v *CreditInput) { v.EvidenceRef = "" }, func(v *CreditInput) { v.Credits = "-1" }, func(v *CreditInput) { v.Credits = "0" }, func(v *CreditInput) { v.Credits = "1e3" }, func(v *CreditInput) { v.Credits = "9223372036854775808" }, func(v *CreditInput) { v.EvidenceRef = "https://bad.test/?secret=x" }, func(v *CreditInput) { v.Kind = "payment" }} {
		in := creditInput()
		change(&in)
		if _, err := s.AdjustCredits(ctx, identity.Session{}, in); !errors.Is(err, kernel.ErrInvalid) || m.requests != 0 || m.posts != 0 {
			t.Fatal("invalid/unsupported evidence posted", in, err)
		}
	}
}

func TestCreditAdjustmentRequiresSpecifiedNonpurchaseLotForDebit(t *testing.T) {
	ctx := context.Background()
	m := &creditMemory{}
	s := creditService(t, m, kernel.NewID(), nil)
	in := creditInput()
	in.Kind, in.Credits, in.SourceLotID = "adjustment", "-60", kernel.NewID()
	receipt, err := s.AdjustCredits(ctx, identity.Session{}, in)
	if err != nil || receipt.Posting.Credits != "-60" || receipt.Request.Input.SourceLotID != in.SourceLotID || m.posts != 1 {
		t.Fatal("specified negative adjustment was rejected", receipt, err)
	}
	for _, change := range []func(*CreditInput){func(v *CreditInput) { v.SourceLotID = "" }, func(v *CreditInput) { v.Kind = "trial" }, func(v *CreditInput) { v.Kind = "compensation" }, func(v *CreditInput) { v.Credits = "-9223372036854775808" }, func(v *CreditInput) { v.SourceLotID = "bad-lot" }, func(v *CreditInput) { v.Credits = "60" }} {
		invalid := in
		invalid.BusinessRef = "synthetic:invalid-debit"
		change(&invalid)
		if _, err := s.AdjustCredits(ctx, identity.Session{}, invalid); !errors.Is(err, kernel.ErrInvalid) || m.posts != 1 {
			t.Fatal("unsupported signed/source combination posted", invalid, err)
		}
	}
}
