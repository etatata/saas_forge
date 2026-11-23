package application

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"dianying.local/backend/internal/billing"
	billingstore "dianying.local/backend/internal/billing/store"
	"dianying.local/backend/internal/identity"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workspace"
	workspacestore "dianying.local/backend/internal/workspace/store"
)

type MemberFeeSettingTransactions interface {
	WorkspaceTransactions
	RevalidateWorkspaceFreshTx(context.Context, *sql.Tx, identity.Session, string) error
}
type MemberFeeSettings struct {
	transactions MemberFeeSettingTransactions
	now          kernel.Clock
}

type MemberFeeLimitView struct {
	Revision       string  `json:"revision"`
	MemberRevision string  `json:"memberRevision"`
	Single         *string `json:"single"`
	Monthly        *string `json:"monthly"`
}

func memberFeeLimitView(r billing.MemberFeeLimitReceipt, memberRevision string) MemberFeeLimitView {
	format := func(n *int64) *string {
		if n == nil {
			return nil
		}
		value := strconv.FormatInt(*n, 10)
		return &value
	}
	return MemberFeeLimitView{Revision: strconv.FormatInt(r.Revision, 10), MemberRevision: memberRevision,
		Single: format(r.Command.Single), Monthly: format(r.Command.Monthly)}
}

func (s *MemberFeeSettings) Read(ctx context.Context, session identity.Session, wid, member string) (MemberFeeLimitView, error) {
	var view MemberFeeLimitView
	if s == nil || s.transactions == nil {
		return view, billing.ErrUnavailable
	}
	if !resourceIDForOutcome(wid, member) {
		return view, kernel.ErrInvalid
	}
	err := s.transactions.WithWorkspaceTx(ctx, session, wid, func(tx *sql.Tx) error {
		members := workspacestore.New(tx)
		_, role, err := workspace.NameAndRole(ctx, members, session.UserID, wid, false)
		if err != nil {
			return err
		}
		if role != "owner" {
			return identity.ErrForbidden
		}
		var targetRole, revision string
		if err := members.MemberRoleRevision(ctx, wid, member, &targetRole, &revision); err != nil {
			return err
		}
		if targetRole != "member" {
			return identity.ErrNotFound
		}
		limit, _, err := billingstore.New(tx).CurrentMemberFeeLimit(ctx, wid, member)
		if err != nil {
			return err
		}
		view = memberFeeLimitView(limit, revision)
		return s.transactions.RevalidateWorkspaceTx(ctx, tx, session, wid)
	})
	return view, err
}

func (s *MemberFeeSettings) Save(ctx context.Context, session identity.Session, in billing.MemberFeeLimitCommand) (MemberFeeLimitView, error) {
	receipt, err := s.Update(ctx, session, in)
	if err != nil {
		return MemberFeeLimitView{}, err
	}
	return memberFeeLimitView(receipt, receipt.Command.ExpectedMemberRevision), nil
}

func NewMemberFeeSettings(transactions MemberFeeSettingTransactions, now kernel.Clock) (*MemberFeeSettings, error) {
	if transactions == nil {
		return nil, kernel.ErrInvalid
	}
	if now == nil {
		now = time.Now
	}
	return &MemberFeeSettings{transactions: transactions, now: now}, nil
}

// Update changes only new member-confirmation limits. It grants no role, does
// not confirm a quote and does not mutate the wallet or period consumption.
func (s *MemberFeeSettings) Update(ctx context.Context, session identity.Session, in billing.MemberFeeLimitCommand) (billing.MemberFeeLimitReceipt, error) {
	if s == nil || s.transactions == nil {
		return billing.MemberFeeLimitReceipt{}, billing.ErrUnavailable
	}
	var out billing.MemberFeeLimitReceipt
	err := s.transactions.WithWorkspaceTx(ctx, session, in.WorkspaceID, func(tx *sql.Tx) error {
		verify := func(ctx context.Context) (billing.MemberFeeLimitAccess, error) {
			if err := s.transactions.RevalidateWorkspaceFreshTx(ctx, tx, session, in.WorkspaceID); err != nil {
				return billing.MemberFeeLimitAccess{}, err
			}
			queries := workspacestore.New(tx)
			_, role, err := workspace.NameAndRole(ctx, queries, session.UserID, in.WorkspaceID, false)
			if err != nil {
				return billing.MemberFeeLimitAccess{}, err
			}
			if role != "owner" {
				return billing.MemberFeeLimitAccess{}, identity.ErrForbidden
			}
			var targetRole, revision string
			if err := queries.MemberRoleRevision(ctx, in.WorkspaceID, in.UserID, &targetRole, &revision); err != nil {
				return billing.MemberFeeLimitAccess{}, err
			}
			return billing.MemberFeeLimitAccess{ActorID: session.UserID, ActorRole: role, TargetRole: targetRole, MemberRevision: revision}, nil
		}
		var err error
		out, err = billing.RecordMemberFeeLimitTx(ctx, billingstore.New(tx), in, s.now(), verify)
		if err != nil {
			return err
		}
		return s.transactions.RevalidateWorkspaceFreshTx(ctx, tx, session, in.WorkspaceID)
	})
	if err != nil {
		return billing.MemberFeeLimitReceipt{}, err
	}
	return out, nil
}
