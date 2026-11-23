package billing

import (
	"context"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"dianying.local/backend/internal/kernel"
)

const M1SettlementPolicy = "credits-policy-m1-internal-r3-cumulative-v1"

type SettlementFact struct {
	RepairScopeID                                                                                                            string
	Kind, Reason, LogicalUnitID, OutputID, OutputDigest, Quantity, OriginalActionID, AuthorizationID, PolicyVersion, ProofID string
	Credits                                                                                                                  int64
}
type SettlementReceipt struct {
	ActionID, UnitID, ReservationID, LineKey        string
	Fact                                            SettlementFact
	Charged, Released, Returned                     int64
	WaivedCredits                                   int64
	MeteredQuantity                                 string
	ChargeLedgerID, ReleaseLedgerID, ReturnLedgerID string
	GrantPostings                                   []SettlementGrantPosting `json:",omitempty"`
	CreatedAt                                       time.Time
}

// PlanSettlement uses gross consumed authority: compensation never makes a
// confirmed quantity or charge available for a second billable intent.
func PlanSettlement(line QuoteLineSnapshot, history []SettlementReceipt, fact SettlementFact) (SettlementReceipt, error) {
	out := SettlementReceipt{Fact: fact, LineKey: line.Key, MeteredQuantity: "0"}
	if fact.PolicyVersion != M1SettlementPolicy || !quoteIdentity.MatchString(fact.ProofID) {
		return out, kernel.ErrInvalid
	}
	for _, id := range []string{fact.LogicalUnitID, fact.OutputID, fact.OriginalActionID, fact.AuthorizationID, fact.RepairScopeID} {
		if id != "" && !quoteIdentity.MatchString(id) {
			return out, kernel.ErrInvalid
		}
	}
	if fact.OutputDigest != "" && (len(fact.OutputDigest) != 64 || strings.Trim(fact.OutputDigest, "0123456789abcdef") != "") {
		return out, kernel.ErrInvalid
	}
	if fact.Quantity != "" {
		if _, e := positiveQuantity(fact.Quantity); e != nil {
			return out, e
		}
	}
	if fact.Credits < 0 {
		return out, kernel.ErrInvalid
	}
	maximum, err := positiveQuantity(line.MaxQuantity)
	if err != nil {
		return out, kernel.ErrConflict
	}
	price, ok := new(big.Int).SetString(line.CreditsPerUnit, 10)
	if !ok || price.Sign() <= 0 || !price.IsInt64() {
		return out, kernel.ErrConflict
	}
	cap, err := strconv.ParseInt(line.MaxCredits, 10, 64)
	if err != nil || cap < 0 {
		return out, kernel.ErrConflict
	}
	offset := new(big.Int)
	if line.CoveredCredits != "" {
		if _, ok = offset.SetString(line.CoveredCredits, 10); !ok || offset.Sign() < 0 {
			return out, kernel.ErrConflict
		}
	}
	used, err := taskWaitCarriedQuantity(line.QuoteLineSpec, maximum, price)
	if err != nil {
		return out, err
	}
	gross, returned, repairs := int64(0), int64(0), 0
	closed := false
	units := map[string]SettlementReceipt{}
	actions := map[string]SettlementReceipt{}
	for _, r := range history {
		actions[r.ActionID] = r
		if r.Charged < 0 || r.Charged > cap-gross {
			return out, kernel.ErrConflict
		}
		gross += r.Charged
		if r.WaivedCredits < 0 || r.WaivedCredits > cap-gross {
			return out, kernel.ErrConflict
		}
		gross += r.WaivedCredits
		if r.Fact.Kind == "close" {
			closed = true
		}
		if r.Fact.Kind == "repair" {
			repairs++
		}
		if r.MeteredQuantity != "" && r.MeteredQuantity != "0" {
			q, e := positiveQuantity(r.MeteredQuantity)
			if e != nil {
				return out, kernel.ErrConflict
			}
			used.Add(used, q)
			units[r.Fact.LogicalUnitID] = r
		}
		if r.Fact.Kind == "return" && r.Fact.OriginalActionID == fact.OriginalActionID {
			if r.Returned < 0 || r.Returned > cap-returned {
				return out, kernel.ErrConflict
			}
			returned += r.Returned
		}
	}
	switch fact.Kind {
	case "complete":
		if !quoteIdentity.MatchString(fact.RepairScopeID) || !quoteIdentity.MatchString(fact.LogicalUnitID) || !quoteIdentity.MatchString(fact.OutputID) || len(fact.OutputDigest) != 64 || strings.Trim(fact.OutputDigest, "0123456789abcdef") != "" || fact.Credits != 0 {
			return out, kernel.ErrInvalid
		}
		q, e := positiveQuantity(fact.Quantity)
		if e != nil {
			return out, e
		}
		if line.TaskWaitCarry != nil {
			if _, metered := slices.BinarySearch(line.TaskWaitCarry.LogicalUnitIDs, fact.LogicalUnitID); metered {
				return out, kernel.ErrConflict
			}
		}
		prior, exists := units[fact.LogicalUnitID]
		if fact.Reason == "new_creative" {
			return out, ErrAdditionalQuoteRequired
		}
		if exists {
			if fact.RepairScopeID != prior.Fact.RepairScopeID {
				return out, kernel.ErrConflict
			}
			switch fact.Reason {
			case "initial":
				if prior.Fact.OutputID != fact.OutputID || prior.Fact.OutputDigest != fact.OutputDigest || prior.Fact.Quantity != fact.Quantity {
					return out, kernel.ErrConflict
				}
			case "platform_retry", "included_regeneration":
			case "quality_repair":
				auth, ok := actions[fact.AuthorizationID]
				if !ok || auth.Fact.Kind != "repair" || auth.Fact.OriginalActionID != prior.ActionID {
					return out, kernel.ErrConflict
				}
				for _, r := range history {
					if r.Fact.Kind == "complete" && r.Fact.AuthorizationID == fact.AuthorizationID && (r.Fact.OutputID != fact.OutputID || r.Fact.OutputDigest != fact.OutputDigest) {
						return out, kernel.ErrConflict
					}
				}
			default:
				return out, kernel.ErrInvalid
			}
			return out, nil
		}
		if fact.Reason != "initial" {
			return out, kernel.ErrConflict
		}
		if closed {
			return out, kernel.ErrConflict
		}
		used.Add(used, q)
		if used.Cmp(maximum) > 0 {
			return out, ErrAdditionalQuoteRequired
		}
		amount := roundedCredits(price, used)
		amount.Sub(amount, offset)
		if amount.Sign() < 0 {
			amount.SetInt64(0)
		}
		if !amount.IsInt64() || amount.Int64() > cap || amount.Int64() < gross {
			return out, kernel.ErrConflict
		}
		out.Charged = amount.Int64() - gross
		out.MeteredQuantity = canonicalQuantity(q.FloatString(18))
	case "close":
		if fact.Reason != "unused" && fact.Reason != "no_delivery" && fact.Reason != "technical_failure" && fact.Reason != "canceled" {
			return out, kernel.ErrInvalid
		}
		if fact.Credits != 0 {
			return out, kernel.ErrInvalid
		}
		if !closed {
			out.Released = cap - gross
		}
	case "return", "repair", "appeal":
		if fact.Reason != "objective_defect" && fact.Reason != "content_review" && fact.Reason != "not_accepted" && fact.Reason != "technical_failure" {
			return out, kernel.ErrInvalid
		}
		original, ok := actions[fact.OriginalActionID]
		if !ok || original.Fact.Kind != "complete" || original.MeteredQuantity == "0" || original.MeteredQuantity == "" {
			return out, kernel.ErrConflict
		}
		if fact.Kind == "return" {
			if fact.Credits <= 0 || fact.Credits > original.Charged-returned {
				return out, kernel.ErrConflict
			}
			out.Returned = fact.Credits
		} else {
			if fact.Kind == "repair" && (!quoteIdentity.MatchString(fact.RepairScopeID) || fact.RepairScopeID != original.Fact.RepairScopeID) {
				return out, kernel.ErrConflict
			}
			if fact.Credits != 0 {
				return out, kernel.ErrInvalid
			}
			if fact.Kind == "repair" && repairs >= 2 {
				return out, kernel.ErrConflict
			}
		}
	default:
		return out, kernel.ErrInvalid
	}
	return out, nil
}

// SettlementVerifier is a server-registered, transaction-bound fact reader. It
// must verify current authorization, technical specifications and any covered
// replacement/disposition authority. It performs no external I/O.
type SettlementVerifier func(context.Context, string, string, string, string) (SettlementFact, error)
type SettlementPosting struct {
	AllocationID, LotID, ReservationID string
	Amount, Returned                   int64
}
type SettlementStore interface {
	Store
	ReadSettlementActionIdentity(context.Context, string) (SettlementActionIdentity, bool, error)
	DBNow(context.Context) (time.Time, error)
	FindDeliveryProof(context.Context, string, string) (PendingDelivery, bool, error)
	PendingDeliveriesForLine(context.Context, string, string, string) ([]PendingDelivery, error)
	FindClosedDeliveryLogical(context.Context, string, string, string, string) (bool, error)
	ProtectedPostings(context.Context, string, string) ([]SettlementPosting, error)
	BlockedAllocations(context.Context, string, string) (map[string]int64, error)
	SetDeliveryState(context.Context, string, string, string) error
	ReadRepairUsage(context.Context, string, string, string) (int, error)
	ReadMarketingSettlementGrants(context.Context, string, string) (MarketingBudget, []MarketingSettlementGrant, error)
	ReadSettlementHistory(context.Context, string, string, string) ([]SettlementReceipt, error)
	ReadSettlementProof(context.Context, string, string) (SettlementReceipt, bool, error)
	ReadSettlementAction(context.Context, string, string) (SettlementReceipt, bool, error)
	InsertSettlementAction(context.Context, string, SettlementReceipt) error
	AppendSettlementLedger(context.Context, string, LedgerWrite, []SettlementPosting) error
	ReadSettlementPostings(context.Context, string, string) ([]SettlementPosting, error)
	ReturnAllocation(context.Context, string, int64) error
	LinkSettlementReturn(context.Context, string, string, string, []SettlementPosting) error
}

// ApplySettlementTx participates in the caller's existing authorized short
// transaction. The caller commits nothing unless both the receipt and postings
// succeed. It is intentionally not a browser endpoint or a worker loop.
func (s *Service) ApplySettlementTx(ctx context.Context, store SettlementStore, wid, quoteID, lineKey, actionID, proofID string, verify SettlementVerifier) (SettlementReceipt, error) {
	var out SettlementReceipt
	if s == nil || store == nil || verify == nil {
		return out, ErrUnavailable
	}
	if !quoteIdentity.MatchString(wid) || !quoteIdentity.MatchString(actionID) || !quoteIdentity.MatchString(proofID) || !quoteKey.MatchString(lineKey) {
		return out, kernel.ErrInvalid
	}
	if err := lockWallet(ctx, store, wid); err != nil {
		return out, err
	}
	// Quotes are immutable; no reverse quote lock while holding the wallet.
	quote, line, reservation, err := settlementTarget(ctx, store, wid, quoteID, lineKey)
	if err != nil {
		return out, err
	}
	if directIncrementSettlement(quote) {
		return out, kernel.ErrConflict
	}
	fact, err := verify(ctx, wid, quote.ID, lineKey, proofID)
	if err != nil {
		return out, err
	}
	if fact.ProofID != proofID {
		return out, kernel.ErrConflict
	}
	if err = checkSettlementActionIdentity(ctx, store, SettlementActionIdentity{ActionID: actionID, WorkspaceID: wid, UnitID: quote.ID, LineKey: lineKey, ProofID: proofID}); err != nil {
		return out, err
	}
	old, found, err := store.ReadSettlementAction(ctx, wid, actionID)
	if err != nil {
		return out, err
	}
	if found {
		if old.UnitID != quote.ID || old.LineKey != lineKey || !sameSettlementFact(old, fact) {
			return out, kernel.ErrConflict
		}
		return old, nil
	}
	original, byProof, e := store.ReadSettlementProof(ctx, wid, proofID)
	if e != nil {
		return out, e
	}
	if byProof {
		if original.UnitID != quote.ID || original.LineKey != lineKey || !sameSettlementFact(original, fact) {
			return out, kernel.ErrConflict
		}
		return original, nil
	}
	actionID, e = checkSettlementProtection(ctx, store, wid, quote.ID, lineKey, actionID, fact)
	if e != nil {
		return out, e
	}

	if fact.Kind == "repair" {
		used, e := store.ReadRepairUsage(ctx, wid, fact.RepairScopeID, line.CapabilityCode)
		if e != nil {
			return out, e
		}
		if used >= 2 {
			return out, kernel.ErrConflict
		}
	}
	history, err := store.ReadSettlementHistory(ctx, wid, quote.ID, lineKey)
	if err != nil {
		return out, err
	}
	line, targets, bands, err := marketingSettlementTargets(ctx, store, quote, line, reservation)
	if err != nil {
		return out, err
	}
	out, err = PlanSettlement(line, history, fact)
	if err != nil {
		return SettlementReceipt{}, err
	}
	out.ActionID = actionID
	out.UnitID = quote.ID
	out.ReservationID = reservation.ID
	out.CreatedAt = s.now().UTC()
	if len(targets) > 0 {
		if err = s.postMarketingSettlement(ctx, store, wid, &out, history, targets, bands); err != nil {
			return SettlementReceipt{}, err
		}
	} else if err = s.postSingleSettlement(ctx, store, wid, reservation, &out, history); err != nil {
		return SettlementReceipt{}, err
	}
	if err = store.InsertSettlementAction(ctx, wid, out); err != nil {
		return SettlementReceipt{}, err
	}
	if err = resolveProtectedSettlement(ctx, store, wid, proofID, out); err != nil {
		return SettlementReceipt{}, err
	}
	return out, nil
}

func (s *Service) postSingleSettlement(ctx context.Context, store SettlementStore, wid string, reservation Reservation, out *SettlementReceipt, history []SettlementReceipt) error {
	var err error
	actionID, proofID := out.ActionID, out.Fact.ProofID
	if out.Charged > 0 {
		out.ChargeLedgerID, err = s.postSettlement(ctx, store, wid, reservation, "settlement:"+actionID, "generation_settle", out.Charged, proofID)
		if err != nil {
			return err
		}
	}
	if out.Released > 0 {
		out.ReleaseLedgerID, err = s.postSettlement(ctx, store, wid, reservation, "settlement:"+actionID, "generation_release", out.Released, proofID)
		if err != nil {
			return err
		}
	}
	if out.Returned > 0 {
		var original SettlementReceipt
		for _, r := range history {
			if r.ActionID == out.Fact.OriginalActionID {
				original = r
			}
		}
		out.ReturnLedgerID, err = s.returnSettlement(ctx, store, wid, reservation, "settlement:"+actionID, original.ChargeLedgerID, out.Returned)
		if err != nil {
			return err
		}
	}
	return nil
}
func (s *Service) postSettlement(ctx context.Context, store SettlementStore, wid string, r Reservation, key, kind string, amount int64, proof string) (string, error) {
	rows, err := store.ReadAllocations(ctx, r.ID)
	if err != nil {
		return "", err
	}
	blocked, err := store.BlockedAllocations(ctx, r.ID, proof)
	if err != nil {
		return "", err
	}
	var pinned []SettlementPosting
	if proof != "" {
		pinned, err = store.ProtectedPostings(ctx, wid, proof)
		if err != nil {
			return "", err
		}
	}

	pinnedByID := map[string]int64{}
	var pinnedAmount int64
	for _, p := range pinned {
		if p.ReservationID == r.ID {
			pinnedByID[p.AllocationID] = p.Amount
			pinnedAmount += p.Amount
		}
	}
	if len(pinned) > 0 && pinnedAmount != amount {
		return "", kernel.ErrConflict
	}
	remaining := amount
	posts := []SettlementPosting{}
	for _, a := range rows {
		take := a.Amount - a.Settled - a.Released - blocked[a.ID]
		if len(pinned) > 0 {
			held := pinnedByID[a.ID]
			if held > take {
				return "", kernel.ErrConflict
			}
			take = held
		}
		if take > remaining {
			take = remaining
		}
		if take <= 0 {
			continue
		}
		settled, released := int64(0), int64(0)
		if kind == "generation_settle" {
			settled = take
		} else {
			released = take
		}
		status := "partially_settled"
		if a.Settled+a.Released+take == a.Amount {
			status = "settled"
			if released > 0 {
				status = "released"
			}
		}
		if err = store.ChangeAllocation(ctx, a.ID, settled, released, status); err != nil {
			return "", err
		}
		if released > 0 {
			if err = store.ChangeLotAvailable(ctx, a.LotID, take); err != nil {
				return "", err
			}
		}
		posts = append(posts, SettlementPosting{AllocationID: a.ID, LotID: a.LotID, Amount: take})
		remaining -= take
	}
	if remaining != 0 {
		return "", kernel.ErrConflict
	}
	id := kernel.NewID()
	event := eventFor(kind, amount)
	if err = store.AppendSettlementLedger(ctx, wid, LedgerWrite{ID: id, Key: key, ReservationID: r.ID, Event: event, At: s.now().UTC()}, posts); err != nil {
		return "", err
	}
	if err = store.ChangeWallet(ctx, wid, event); err != nil {
		return "", err
	}
	left, err := store.AllocationRemainder(ctx, r.ID)
	if err != nil {
		return "", err
	}
	if left == 0 {
		if err = store.SetReservationStatus(ctx, r.ID, "settled"); err != nil {
			return "", err
		}
	}
	return id, nil
}
func (s *Service) returnSettlement(ctx context.Context, store settlementReturnStore, wid string, r Reservation, key, original string, amount int64) (string, error) {
	if original == "" || amount <= 0 {
		return "", kernel.ErrConflict
	}
	rows, err := store.ReadSettlementPostings(ctx, wid, original)
	if err != nil {
		return "", err
	}
	remaining := amount
	posts := []SettlementPosting{}
	for _, a := range rows {
		take := a.Amount - a.Returned
		if take > remaining {
			take = remaining
		}
		if take <= 0 {
			continue
		}
		if err = store.ReturnAllocation(ctx, a.AllocationID, take); err != nil {
			return "", err
		}
		if err = store.ChangeLotAvailable(ctx, a.LotID, take); err != nil {
			return "", err
		}
		posts = append(posts, SettlementPosting{AllocationID: a.AllocationID, LotID: a.LotID, Amount: take})
		remaining -= take
	}
	if remaining != 0 {
		return "", kernel.ErrConflict
	}
	id := kernel.NewID()
	event := eventFor("generation_refund", amount)
	if err = store.AppendSettlementLedger(ctx, wid, LedgerWrite{ID: id, Key: key, ReservationID: r.ID, Event: event, At: s.now().UTC()}, posts); err != nil {
		return "", err
	}
	if err = store.LinkSettlementReturn(ctx, wid, id, original, posts); err != nil {
		return "", err
	}
	if err = store.ChangeWallet(ctx, wid, event); err != nil {
		return "", err
	}
	return id, nil
}

func sameSettlementFact(receipt SettlementReceipt, fact SettlementFact) bool {
	original := receipt.Fact
	if original.Kind == "waive" {
		original.Kind = "complete"
	}
	return original == fact
}

type SettlementActionIdentity struct{ ActionID, WorkspaceID, UnitID, LineKey, ProofID string }

func checkSettlementActionIdentity(ctx context.Context, s SettlementStore, wanted SettlementActionIdentity) error {
	old, found, e := s.ReadSettlementActionIdentity(ctx, wanted.ActionID)
	if e != nil {
		return e
	}
	if found && old != wanted {
		return kernel.ErrConflict
	}
	return nil
}
