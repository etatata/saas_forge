package opsstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/ops"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

type AdminTransactions interface {
	WithFreshAdminTx(context.Context, identity.Session, string, func(*sql.Tx, string) error) error
}
type Store struct {
	tx     *sql.Tx
	spaces workspace.ExistenceReader
}

func New(tx *sql.Tx) *Store { return &Store{tx: tx, spaces: workspacestore.New(tx)} }
func NewService(auth AdminTransactions, now kernel.Clock) (*ops.Service, error) {
	if auth == nil {
		return nil, ops.ErrUnavailable
	}
	if now == nil {
		now = time.Now
	}
	return ops.New(func(ctx context.Context, session identity.Session, permission string, fn func(ops.CreditStore, string, ops.CreditPoster) error) error {
		return auth.WithFreshAdminTx(ctx, session, permission, func(tx *sql.Tx, actor string) error {
			store := New(tx)
			return fn(store, actor, func(ctx context.Context, r ops.CreditRequest) (ops.CreditPosting, error) {
				posting, err := billing.ApplyOperationalCreditTx(ctx, billingstore.New(tx), r.Input.WorkspaceID, r.ID, now, func(ctx context.Context, id string) (billing.OperationalCreditProof, error) {
					source, found, err := store.readCreditRequestID(ctx, id)
					if err != nil {
						return billing.OperationalCreditProof{}, err
					}
					if !found || source != r {
						return billing.OperationalCreditProof{}, kernel.ErrConflict
					}
					amount, err := strconv.ParseInt(source.Input.Credits, 10, 64)
					if err != nil {
						return billing.OperationalCreditProof{}, kernel.ErrConflict
					}
					proof := billing.OperationalCreditProof{RequestID: source.ID, WorkspaceID: source.Input.WorkspaceID, Kind: source.Input.Kind, Amount: amount}
					if amount < 0 {
						origin, found, err := store.readNonpurchaseGrant(ctx, source.Input.WorkspaceID, source.Input.SourceLotID)
						if err != nil {
							return billing.OperationalCreditProof{}, err
						}
						if !found {
							return billing.OperationalCreditProof{}, ops.ErrCreditSourceUnavailable
						}
						proof.Source = &origin
					}
					return proof, nil
				})
				if err != nil {
					return ops.CreditPosting{}, err
				}
				posted := posting.Amount
				if posting.Kind == "adjustment_debit" {
					posted = -posted
				} else if posting.Kind != "grant" {
					return ops.CreditPosting{}, kernel.ErrConflict
				}
				return ops.CreditPosting{RequestID: r.ID, WorkspaceID: r.Input.WorkspaceID, LedgerID: posting.ID, LotID: posting.LotID, Credits: strconv.FormatInt(posted, 10)}, nil
			})
		})
	}, now)
}
func (s *Store) RequireCreditWorkspace(ctx context.Context, wid string) error {
	exists, err := s.spaces.WorkspaceExists(ctx, wid)
	if err != nil {
		return err
	}
	if !exists {
		return kernel.ErrNotFound
	}
	return nil
}
func (s *Store) LockCreditBusiness(ctx context.Context, business string) error {
	key, _ := json.Marshal([]string{"ops-credit-business", business})
	_, err := s.tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, string(key))
	return err
}
func decodeRequest(raw []byte, err error) (ops.CreditRequest, bool, error) {
	var out ops.CreditRequest
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if json.Unmarshal(raw, &out) != nil {
		return out, false, kernel.ErrConflict
	}
	return out, true, nil
}
func (s *Store) FindCreditRequest(ctx context.Context, business string) (ops.CreditRequest, bool, error) {
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT document FROM ops_credit_requests WHERE business_ref=$1`, business).Scan(&raw)
	return decodeRequest(raw, err)
}
func (s *Store) readCreditRequestID(ctx context.Context, id string) (ops.CreditRequest, bool, error) {
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT document FROM ops_credit_requests WHERE id=$1`, id).Scan(&raw)
	return decodeRequest(raw, err)
}
func (s *Store) FindCreditReceipt(ctx context.Context, id string) (ops.CreditReceipt, bool, error) {
	var out ops.CreditReceipt
	var raw []byte
	err := s.tx.QueryRowContext(ctx, `SELECT document FROM ops_credit_receipts WHERE request_id=$1`, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	if err != nil {
		return out, false, err
	}
	if json.Unmarshal(raw, &out) != nil {
		return out, false, kernel.ErrConflict
	}
	return out, true, nil
}
func (s *Store) InsertCreditRequest(ctx context.Context, r ops.CreditRequest) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.tx.ExecContext(ctx, `INSERT INTO ops_credit_requests(id,business_ref,workspace_id,kind,credits,reason,evidence_ref,actor_id,created_at,document,source_lot_id) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NULLIF($11,'')::uuid)`, r.ID, r.Input.BusinessRef, r.Input.WorkspaceID, r.Input.Kind, r.Input.Credits, r.Input.Reason, r.Input.EvidenceRef, r.ActorID, r.CreatedAt, raw, r.Input.SourceLotID)
	return err
}

func (s *Store) readNonpurchaseGrant(ctx context.Context, wid, lot string) (billing.OperationalNonpurchaseGrant, bool, error) {
	var out billing.OperationalNonpurchaseGrant
	err := s.tx.QueryRowContext(ctx, `SELECT request_id::text,ledger_id::text,lot_id::text,kind,credits FROM ops_nonpurchase_grant_facts WHERE workspace_id=$1 AND lot_id=$2`, wid, lot).Scan(&out.RequestID, &out.LedgerID, &out.LotID, &out.Kind, &out.Amount)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, err == nil, err
}
func (s *Store) InsertCreditReceipt(ctx context.Context, r ops.CreditReceipt) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.tx.ExecContext(ctx, `INSERT INTO ops_credit_receipts(id,request_id,workspace_id,ledger_id,lot_id,credits,recorded_at,document) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, r.ID, r.Request.ID, r.Posting.WorkspaceID, r.Posting.LedgerID, r.Posting.LotID, r.Posting.Credits, r.RecordedAt, raw)
	return err
}

var _ ops.CreditStore = (*Store)(nil)
