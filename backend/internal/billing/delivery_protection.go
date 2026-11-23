package billing

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"encoding/json"
	"errors"
	"time"
)

const M1DeliveryProtectionPolicy = "delivery-protection-m1-24h-v1"

type DeliveryResource struct{ WorkVersionID, FileID, FileVersionID, SHA256 string }
type DeliverySource struct {
	QuoteID, UnitID, LineKey string
	Fact                     SettlementFact
}
type PendingDelivery struct {
	ID, WorkspaceID, QuoteID, UnitID, ReservationID, LineKey, State, OriginalActionID string
	Sequence                                                                          int64
	Expected                                                                          SettlementReceipt
	CreatedAt, Deadline                                                               time.Time
}
type DeliveryBindingVerifier func(context.Context, string, DeliveryResource, DeliverySource) error
type DeliveryClosureEvidence struct{ ActorID, ProofID, PolicyVersion string }
type DeliveryClosureVerifier func(context.Context, string, PendingDelivery) (DeliveryClosureEvidence, error)
type DeliveryProtectionStore interface {
	SettlementStore
	DBNow(context.Context) (time.Time, error)
	FindDeliveryProof(context.Context, string, string) (PendingDelivery, bool, error)
	InsertPendingDelivery(context.Context, string, PendingDelivery, []SettlementPosting) (PendingDelivery, error)
	PendingDeliveriesForLine(context.Context, string, string, string) ([]PendingDelivery, error)
	BindDeliveryResource(context.Context, string, string, DeliveryResource) error
	HasDeliveryResource(context.Context, string, string, DeliveryResource) (bool, error)
	ProtectedPostings(context.Context, string, string) ([]SettlementPosting, error)
	BlockedAllocations(context.Context, string, string) (map[string]int64, error)
	SetDeliveryState(context.Context, string, string, string) error
	AppendDeliveryClosure(context.Context, string, PendingDelivery, string, DeliveryClosureEvidence, time.Time) error
}

func validDeliveryRef(ref DeliveryResource) bool {
	return quoteIdentity.MatchString(ref.WorkVersionID) && quoteIdentity.MatchString(ref.FileID) && quoteIdentity.MatchString(ref.FileVersionID) && len(ref.SHA256) == 64 && isDigest(ref.SHA256)
}
func isDigest(s string) bool {
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
func settlementTarget(ctx context.Context, store SettlementStore, wid, quoteID, lineKey string) (QuoteRecord, QuoteLineSnapshot, Reservation, error) {
	var line QuoteLineSnapshot
	var reservation Reservation
	q, e := store.ReadQuote(ctx, wid, quoteID, false)
	if e != nil {
		return q, line, reservation, e
	}
	if q.Status != "confirmed" {
		return q, line, reservation, kernel.ErrConflict
	}
	if _, e = frozenQuoteMaximum(q.Snapshot); e != nil {
		return q, line, reservation, e
	}
	var frozen struct {
		Lines []QuoteLineSnapshot `json:"lines"`
	}
	if json.Unmarshal(q.Snapshot, &frozen) != nil {
		return q, line, reservation, kernel.ErrConflict
	}
	for _, l := range frozen.Lines {
		if l.Key == lineKey {
			line = l
		}
	}
	if line.Key == "" {
		return q, line, reservation, kernel.ErrNotFound
	}
	r, found, e := store.FindReservation(ctx, wid, q.Key, "generation")
	if e != nil {
		return q, line, r, e
	}
	if !found || r.UnitID != q.ID {
		return q, line, r, kernel.ErrConflict
	}
	for _, suffix := range []string{":settle", ":release"} {
		if _, found, e := store.FindLedger(ctx, q.Key+suffix); e != nil {
			return q, line, r, e
		} else if found {
			return q, line, r, kernel.ErrConflict
		}
	}
	return q, line, r, nil
}
func deliverySource(p PendingDelivery) DeliverySource {
	return DeliverySource{QuoteID: p.QuoteID, UnitID: p.UnitID, LineKey: p.LineKey, Fact: p.Expected.Fact}
}

type deliveryHold struct {
	reservation Reservation
	amount      int64
}

func validateHeldDelivery(ctx context.Context, s DeliveryProtectionStore, p PendingDelivery) error {
	_, err := validatedDeliveryHolds(ctx, s, p)
	return err
}

func validatedDeliveryHolds(ctx context.Context, s DeliveryProtectionStore, p PendingDelivery) ([]deliveryHold, error) {
	own, err := s.ProtectedPostings(ctx, p.WorkspaceID, p.Expected.Fact.ProofID)
	if err != nil {
		return nil, err
	}
	grouped := make(map[string][]SettlementPosting)
	var sum int64
	for _, a := range own {
		if a.Amount <= 0 || a.Amount > p.Expected.Charged-sum {
			return nil, kernel.ErrConflict
		}
		grouped[a.ReservationID] = append(grouped[a.ReservationID], a)
		sum += a.Amount
	}
	if sum != p.Expected.Charged {
		return nil, kernel.ErrConflict
	}
	if len(grouped) == 0 {
		return nil, nil
	}
	q, line, base, err := settlementTarget(ctx, s, p.WorkspaceID, p.QuoteID, p.LineKey)
	if err != nil {
		return nil, err
	}
	if q.ID != p.UnitID || base.ID != p.ReservationID {
		return nil, kernel.ErrConflict
	}
	_, targets, _, err := marketingSettlementTargets(ctx, s, q, line, base)
	if err != nil {
		return nil, err
	}
	if len(targets) == 0 {
		targets = []Reservation{base}
	}
	holds := make([]deliveryHold, 0, len(grouped))
	for _, target := range targets {
		postings := grouped[target.ID]
		if len(postings) == 0 {
			continue
		}
		amount, err := validateReservationHold(ctx, s, target.ID, postings)
		if err != nil {
			return nil, err
		}
		holds = append(holds, deliveryHold{reservation: target, amount: amount})
	}
	if len(holds) != len(grouped) {
		return nil, kernel.ErrConflict
	}
	return holds, nil
}

func validateReservationHold(ctx context.Context, s SettlementStore, reservation string, postings []SettlementPosting) (int64, error) {
	blocked, err := s.BlockedAllocations(ctx, reservation, "")
	if err != nil {
		return 0, err
	}
	rows, err := s.ReadAllocations(ctx, reservation)
	if err != nil {
		return 0, err
	}
	byID := make(map[string]Allocation, len(rows))
	for _, a := range rows {
		byID[a.ID] = a
		if blocked[a.ID] > a.Amount-a.Settled-a.Released {
			return 0, kernel.ErrConflict
		}
	}
	var total int64
	for _, p := range postings {
		a, found := byID[p.AllocationID]
		if !found || a.LotID != p.LotID || blocked[p.AllocationID] < p.Amount {
			return 0, kernel.ErrConflict
		}
		total += p.Amount
	}
	return total, nil
}

func reserveDeliveryPostings(ctx context.Context, s SettlementStore, reservation string, amount int64) ([]SettlementPosting, error) {
	rows, err := s.ReadAllocations(ctx, reservation)
	if err != nil {
		return nil, err
	}
	blocked, err := s.BlockedAllocations(ctx, reservation, "")
	if err != nil {
		return nil, err
	}
	var posts []SettlementPosting
	for _, a := range rows {
		take := min(amount, a.Amount-a.Settled-a.Released-blocked[a.ID])
		if take < 0 {
			return nil, kernel.ErrConflict
		}
		if take != 0 {
			posts = append(posts, SettlementPosting{ReservationID: reservation, AllocationID: a.ID, LotID: a.LotID, Amount: take})
			amount -= take
		}
	}
	if amount != 0 {
		return nil, kernel.ErrConflict
	}
	return posts, nil
}
func (s *Service) ProtectDeliveryTx(ctx context.Context, store DeliveryProtectionStore, wid string, ref DeliveryResource, quote, line, action, proof string, fees SettlementVerifier, binding DeliveryBindingVerifier) (PendingDelivery, error) {
	var p PendingDelivery
	if s == nil || store == nil || fees == nil || binding == nil {
		return p, ErrUnavailable
	}
	if !validDeliveryRef(ref) || !quoteIdentity.MatchString(wid) || !quoteIdentity.MatchString(action) || !quoteIdentity.MatchString(proof) {
		return p, kernel.ErrInvalid
	}
	if e := lockWallet(ctx, store, wid); e != nil {
		return p, e
	}
	q, l, r, e := settlementTarget(ctx, store, wid, quote, line)
	if e != nil {
		return p, e
	}
	if directIncrementSettlement(q) {
		return p, kernel.ErrConflict
	}
	fact, e := fees(ctx, wid, q.ID, line, proof)
	if e != nil {
		return p, e
	}
	if fact.Kind != "complete" || fact.ProofID != proof {
		return p, kernel.ErrConflict
	}
	if e = requireOriginalDeliveryLiability(ctx, store, wid, q.ID, line, fact); e != nil {
		return p, e
	}
	source := DeliverySource{QuoteID: quote, UnitID: q.ID, LineKey: line, Fact: fact}
	if e = binding(ctx, wid, ref, source); e != nil {
		return p, e
	}
	if e = checkSettlementActionIdentity(ctx, store, SettlementActionIdentity{ActionID: action, WorkspaceID: wid, UnitID: q.ID, LineKey: line, ProofID: proof}); e != nil {
		return p, e
	}
	old, found, e := store.FindDeliveryProof(ctx, wid, proof)
	if e != nil {
		return p, e
	}
	if found {
		if old.UnitID != q.ID || old.LineKey != line || old.Expected.Fact != fact {
			return p, kernel.ErrConflict
		}
		if old.State == "pending" {
			at, e := store.DBNow(ctx)
			if e != nil {
				return p, e
			}
			if !at.Before(old.Deadline) {
				return p, kernel.ErrConflict
			}
			if e = validateHeldDelivery(ctx, store, old); e != nil {
				return p, e
			}
		}
		if e = store.BindDeliveryResource(ctx, wid, old.ID, ref); e != nil {
			return p, e
		}
		if e = checkPendingDeadline(ctx, store, old); e != nil {
			return p, e
		}
		return old, nil
	}
	at, e := store.DBNow(ctx)
	if e != nil {
		return p, e
	}
	if at.IsZero() {
		return p, kernel.ErrConflict
	}
	history, e := store.ReadSettlementHistory(ctx, wid, q.ID, line)
	if e != nil {
		return p, e
	}
	p = PendingDelivery{ID: kernel.NewID(), WorkspaceID: wid, QuoteID: quote, UnitID: q.ID, ReservationID: r.ID, LineKey: line, State: "pending", OriginalActionID: action, CreatedAt: at.UTC(), Deadline: at.UTC().Add(24 * time.Hour)}
	closedLogical, e := store.FindClosedDeliveryLogical(ctx, wid, q.ID, line, fact.LogicalUnitID)
	if e != nil {
		return p, e
	}
	if closedLogical {
		return p, kernel.ErrConflict
	}
	committed, done, e := store.ReadSettlementProof(ctx, wid, proof)
	if e != nil {
		return p, e
	}
	var posts []SettlementPosting
	if done {
		if committed.UnitID != q.ID || committed.LineKey != line || !sameSettlementFact(committed, fact) {
			return p, kernel.ErrConflict
		}
		p.Expected = committed
		p.OriginalActionID = committed.ActionID
		p.State = "settled"
		if committed.Fact.Kind == "waive" {
			p.State = "closed"
		}
	} else {
		if old, found, e := store.ReadSettlementAction(ctx, wid, action); e != nil {
			return p, e
		} else if found && (!sameSettlementFact(old, fact) || old.UnitID != q.ID || old.LineKey != line) {
			return p, kernel.ErrConflict
		}
		pending, e := store.PendingDeliveriesForLine(ctx, wid, q.ID, line)
		if e != nil {
			return p, e
		}
		for _, previous := range pending {
			if previous.Expected.Fact.LogicalUnitID == fact.LogicalUnitID {
				return p, kernel.ErrConflict
			}
			if !at.Before(previous.Deadline) {
				return p, kernel.ErrConflict
			}
			history = append(history, previous.Expected)
		}
		line, targets, bands, err := marketingSettlementTargets(ctx, store, q, l, r)
		if err != nil {
			return p, err
		}
		p.Expected, e = PlanSettlement(line, history, fact)
		if e != nil {
			return p, e
		}
		p.Expected.ActionID = action
		p.Expected.UnitID = q.ID
		p.Expected.ReservationID = r.ID
		p.Expected.CreatedAt = at
		amounts := []int64{p.Expected.Charged}
		if len(targets) == 0 {
			targets = []Reservation{r}
		} else {
			gross := settlementGross(history)
			amounts = postingAmounts(bands, gross, gross+p.Expected.Charged)
		}
		remaining := p.Expected.Charged
		for i, amount := range amounts {
			if amount != 0 {
				reserved, err := reserveDeliveryPostings(ctx, store, targets[i].ID, amount)
				if err != nil {
					return p, err
				}
				posts = append(posts, reserved...)
				remaining -= amount
			}
		}
		if remaining != 0 {
			return p, kernel.ErrConflict
		}
	}
	p, e = store.InsertPendingDelivery(ctx, wid, p, posts)
	if e != nil {
		return PendingDelivery{}, e
	}
	if e = store.BindDeliveryResource(ctx, wid, p.ID, ref); e != nil {
		return PendingDelivery{}, e
	}
	if e = binding(ctx, wid, ref, source); e != nil {
		return PendingDelivery{}, e
	}
	final, e := store.DBNow(ctx)
	if e != nil {
		return PendingDelivery{}, e
	}
	if p.State == "pending" && !final.Before(p.Deadline) {
		return PendingDelivery{}, kernel.ErrConflict
	}
	return p, nil
}
func (s *Service) DeliveryCoverageTx(ctx context.Context, store DeliveryProtectionStore, wid string, ref DeliveryResource, proof string, binding DeliveryBindingVerifier) (PendingDelivery, error) {
	var p PendingDelivery
	if s == nil || store == nil || binding == nil {
		return p, ErrUnavailable
	}
	if !validDeliveryRef(ref) || !quoteIdentity.MatchString(proof) {
		return p, kernel.ErrInvalid
	}
	if e := lockWallet(ctx, store, wid); e != nil {
		return p, e
	}
	return deliveryCoverageLocked(ctx, store, wid, ref, proof, binding)
}

func deliveryCoverageLocked(ctx context.Context, store DeliveryProtectionStore, wid string, ref DeliveryResource, proof string, binding DeliveryBindingVerifier) (PendingDelivery, error) {
	p, found, e := store.FindDeliveryProof(ctx, wid, proof)
	if e != nil {
		return p, e
	}
	if !found {
		return p, kernel.ErrNotFound
	}
	if e = requireOriginalDeliveryLiability(ctx, store, wid, p.UnitID, p.LineKey, p.Expected.Fact); e != nil {
		return p, e
	}
	if e = binding(ctx, wid, ref, deliverySource(p)); e != nil {
		return p, e
	}
	bound, e := store.HasDeliveryResource(ctx, wid, p.ID, ref)
	if e != nil {
		return p, e
	}
	if !bound {
		return p, kernel.ErrConflict
	}
	at, e := store.DBNow(ctx)
	if e != nil {
		return p, e
	}
	if p.State == "pending" {
		if !at.Before(p.Deadline) {
			return p, kernel.ErrConflict
		}
		if e = validateHeldDelivery(ctx, store, p); e != nil {
			return p, e
		}
	}
	if p.State == "settled" {
		history, e := store.ReadSettlementHistory(ctx, wid, p.UnitID, p.LineKey)
		if e != nil {
			return p, e
		}
		for _, r := range history {
			if r.Fact.Kind == "return" && r.Fact.OriginalActionID == p.OriginalActionID && r.Returned > 0 {
				return p, kernel.ErrConflict
			}
		}
	}
	if e = checkPendingDeadline(ctx, store, p); e != nil {
		return p, e
	}
	return p, nil
}

// RequireDeliveryFundingTx authorizes the original liability for one exact
// file use under the wallet lock. It reads committed settlement or an existing
// current protection. The binding must be rederived by the caller in this tx.
func (s *Service) RequireDeliveryFundingTx(ctx context.Context, store DeliveryProtectionStore, wid string, ref DeliveryResource, quoteID, line, proof string, binding DeliveryBindingVerifier) error {
	if s == nil || store == nil || binding == nil {
		return ErrUnavailable
	}
	if !quoteIdentity.MatchString(wid) || !validDeliveryRef(ref) || !quoteIdentity.MatchString(proof) || !quoteKey.MatchString(line) {
		return kernel.ErrInvalid
	}
	if err := lockWallet(ctx, store, wid); err != nil {
		return err
	}
	receipt, settled, err := store.ReadSettlementProof(ctx, wid, proof)
	if err != nil {
		return err
	}
	if !settled {
		covered, err := deliveryCoverageLocked(ctx, store, wid, ref, proof, binding)
		if err != nil {
			return err
		}
		if covered.QuoteID != quoteID || covered.LineKey != line || covered.State != "pending" {
			return kernel.ErrConflict
		}
		return nil
	}

	q, _, reservation, err := settlementTarget(ctx, store, wid, quoteID, line)
	if err != nil {
		return err
	}
	fact := receipt.Fact
	if receipt.UnitID != q.ID || receipt.ReservationID != reservation.ID || receipt.LineKey != line ||
		fact.Kind != "complete" || fact.ProofID != proof || receipt.WaivedCredits != 0 {
		return kernel.ErrConflict
	}
	if err := requireOriginalDeliveryLiability(ctx, store, wid, q.ID, line, fact); err != nil {
		return err
	}
	return binding(ctx, wid, ref, DeliverySource{QuoteID: quoteID, UnitID: q.ID, LineKey: line, Fact: fact})
}

// EnsureDeliveryFundingTx is the write path for an authorized file read.
// Committed receipts and existing protection keep their original identities.
func (s *Service) EnsureDeliveryFundingTx(ctx context.Context, store DeliveryProtectionStore, wid string, ref DeliveryResource, quote, line, proof string, fees SettlementVerifier, binding DeliveryBindingVerifier) error {
	err := s.RequireDeliveryFundingTx(ctx, store, wid, ref, quote, line, proof, binding)
	if err == nil || (!errors.Is(err, kernel.ErrNotFound) && !errors.Is(err, kernel.ErrConflict)) {
		return err
	}
	if errors.Is(err, kernel.ErrConflict) {
		// A second work can contain the same original completion. Confirm
		// that only the resource binding is missing before reusing the hold.
		p, found, e := store.FindDeliveryProof(ctx, wid, proof)
		if e != nil {
			return e
		}
		if !found || p.State != "pending" || p.QuoteID != quote || p.LineKey != line {
			return err
		}
		bound, e := store.HasDeliveryResource(ctx, wid, p.ID, ref)
		if e != nil {
			return e
		}
		if bound {
			return err
		}
	}
	_, err = s.ProtectDeliveryTx(ctx, store, wid, ref, quote, line, proof, proof, fees, binding)
	return err
}

func (s *Service) ReconcileDeliveryTx(ctx context.Context, store DeliveryProtectionStore, wid, proof string, fees SettlementVerifier) (SettlementReceipt, error) {
	if s == nil || store == nil || fees == nil {
		return SettlementReceipt{}, ErrUnavailable
	}
	if e := lockWallet(ctx, store, wid); e != nil {
		return SettlementReceipt{}, e
	}
	p, found, e := store.FindDeliveryProof(ctx, wid, proof)
	if e != nil {
		return SettlementReceipt{}, e
	}
	if !found {
		return SettlementReceipt{}, kernel.ErrNotFound
	}
	return s.ApplySettlementTx(ctx, store, wid, p.QuoteID, p.LineKey, p.OriginalActionID, proof, fees)
}
func (s *Service) CloseDeliveryProtectionTx(ctx context.Context, store DeliveryProtectionStore, wid, proof, action string, authorize DeliveryClosureVerifier) (PendingDelivery, error) {
	var p PendingDelivery
	if s == nil || store == nil || authorize == nil {
		return p, ErrUnavailable
	}
	if !quoteIdentity.MatchString(action) {
		return p, kernel.ErrInvalid
	}
	if e := lockWallet(ctx, store, wid); e != nil {
		return p, e
	}
	p, found, e := store.FindDeliveryProof(ctx, wid, proof)
	if e != nil {
		return p, e
	}
	if !found {
		return p, kernel.ErrNotFound
	}
	evidence, e := authorize(ctx, wid, p)
	if e != nil {
		return p, e
	}
	if !quoteIdentity.MatchString(evidence.ActorID) || !quoteIdentity.MatchString(evidence.ProofID) || evidence.PolicyVersion != M1DeliveryProtectionPolicy {
		return p, kernel.ErrInvalid
	}
	if p.State == "closed" {
		return p, nil
	}
	if p.State != "pending" {
		return p, kernel.ErrConflict
	}
	at, e := store.DBNow(ctx)
	if e != nil {
		return p, e
	}
	if at.Before(p.Deadline) {
		return p, kernel.ErrConflict
	}
	pending, e := store.PendingDeliveriesForLine(ctx, wid, p.UnitID, p.LineKey)
	if e != nil {
		return p, e
	}
	if len(pending) == 0 || pending[0].ID != p.ID {
		return p, kernel.ErrConflict
	}
	holds, e := validatedDeliveryHolds(ctx, store, p)
	if e != nil {
		return p, e
	}
	r := p.Expected
	r.ActionID = p.OriginalActionID
	r.CreatedAt = at
	r.Fact.Kind = "waive"
	r.WaivedCredits = r.Charged
	r.Charged = 0
	r.Released = r.WaivedCredits
	for _, hold := range holds {
		reservation := hold.reservation
		key := "protection-close:" + action
		if reservation.ID != p.ReservationID {
			key = "settlement:" + r.ActionID + ":" + reservation.UnitID
		}
		ledger, err := s.postSettlement(ctx, store, wid, reservation, key, "generation_release", hold.amount, proof)
		if err != nil {
			return p, err
		}
		if reservation.ID == p.ReservationID {
			r.ReleaseLedgerID = ledger
		} else {
			r.GrantPostings = append(r.GrantPostings, SettlementGrantPosting{reservation.UnitID, reservation.ID, ledger, hold.amount})
		}
	}
	if e = store.InsertSettlementAction(ctx, wid, r); e != nil {
		return p, e
	}
	if e = store.SetDeliveryState(ctx, wid, p.ID, "closed"); e != nil {
		return p, e
	}
	again, e := authorize(ctx, wid, p)
	if e != nil {
		return p, e
	}
	if again != evidence {
		return p, kernel.ErrConflict
	}
	if e = store.AppendDeliveryClosure(ctx, wid, p, action, evidence, at); e != nil {
		return p, e
	}
	p.State = "closed"
	return p, nil
}

func checkSettlementProtection(ctx context.Context, s SettlementStore, wid, unit, line, action string, f SettlementFact) (string, error) {
	closed, e := s.FindClosedDeliveryLogical(ctx, wid, unit, line, f.LogicalUnitID)
	if e != nil {
		return action, e
	}
	if closed && f.Kind == "complete" {
		return action, kernel.ErrConflict
	}
	bound, found, e := s.FindDeliveryProof(ctx, wid, f.ProofID)
	if e != nil {
		return action, e
	}
	if found && (bound.UnitID != unit || bound.LineKey != line || bound.Expected.Fact != f) {
		return action, kernel.ErrConflict
	}
	pending, e := s.PendingDeliveriesForLine(ctx, wid, unit, line)
	if e != nil {
		return action, e
	}
	if len(pending) == 0 {
		return action, nil
	}
	for i, p := range pending {
		if p.Expected.Fact.ProofID == f.ProofID {
			if i != 0 || p.Expected.Fact != f {
				return action, kernel.ErrConflict
			}
			at, e := s.DBNow(ctx)
			if e != nil {
				return action, e
			}
			if !at.Before(p.Deadline) {
				return action, kernel.ErrConflict
			}
			return p.OriginalActionID, nil
		}
	}
	if f.Kind == "close" || f.Kind == "complete" && f.Reason == "initial" {
		return action, kernel.ErrConflict
	}
	return action, nil
}
func resolveProtectedSettlement(ctx context.Context, s SettlementStore, wid, proof string, r SettlementReceipt) error {
	p, found, e := s.FindDeliveryProof(ctx, wid, proof)
	if e != nil || !found {
		return e
	}
	if p.State != "pending" {
		return kernel.ErrConflict
	}
	if p.OriginalActionID != r.ActionID || p.Expected.Charged != r.Charged || p.Expected.Fact != r.Fact {
		return kernel.ErrConflict
	}
	at, e := s.DBNow(ctx)
	if e != nil {
		return e
	}
	if !at.Before(p.Deadline) {
		return kernel.ErrConflict
	}
	return s.SetDeliveryState(ctx, wid, p.ID, "settled")
}

func checkPendingDeadline(ctx context.Context, s SettlementStore, p PendingDelivery) error {
	if p.State != "pending" {
		return nil
	}
	at, e := s.DBNow(ctx)
	if e != nil {
		return e
	}
	if !at.Before(p.Deadline) {
		return kernel.ErrConflict
	}
	return nil
}

// Duplicate initial observations cannot manufacture a fresh financial basis.
// An approved new repair output is independently verified by the caller.
func requireOriginalDeliveryLiability(ctx context.Context, s SettlementStore, wid, unit, line string, f SettlementFact) error {
	history, e := s.ReadSettlementHistory(ctx, wid, unit, line)
	if e != nil {
		return e
	}
	for _, original := range history {
		if original.Fact.LogicalUnitID != f.LogicalUnitID || original.MeteredQuantity == "" || original.MeteredQuantity == "0" {
			continue
		}
		if f.Reason == "initial" && original.Fact.ProofID != f.ProofID {
			return kernel.ErrConflict
		}
		if original.Fact.OutputID == f.OutputID && original.Fact.OutputDigest == f.OutputDigest {
			for _, r := range history {
				if r.Fact.Kind == "return" && r.Fact.OriginalActionID == original.ActionID && r.Returned > 0 {
					return kernel.ErrConflict
				}
			}
		}
	}
	return nil
}
