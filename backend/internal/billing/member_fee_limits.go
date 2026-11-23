package billing

import (
	"context"
	"math"
	"reflect"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"dianying.local/backend/internal/kernel"
)

// Nil limits use the platform defaults in effect at the next new confirmation.
// Explicit zero prohibits a new paid confirmation; it does not alter old facts.
type MemberFeeLimitCommand struct {
	WorkspaceID, UserID, ActionID string
	ExpectedMemberRevision        string
	ExpectedRevision              int64
	Single, Monthly               *int64
	Reason                        string
}
type MemberFeeLimitAccess struct {
	ActorID, ActorRole, TargetRole, MemberRevision string
}
type MemberFeeLimitReceipt struct {
	ID, WorkspaceID, UserID, ActorID, PreviousID string
	Revision                                     int64
	PreviousSingle, PreviousMonthly              *int64
	Command                                      MemberFeeLimitCommand
	RecordedAt                                   time.Time
}
type MemberFeeLimitStore interface {
	LockMemberFeeLimit(context.Context, string, string) error
	FindMemberFeeLimitAction(context.Context, string, string, string) (MemberFeeLimitReceipt, bool, error)
	CurrentMemberFeeLimit(context.Context, string, string) (MemberFeeLimitReceipt, bool, error)
	AppendMemberFeeLimit(context.Context, MemberFeeLimitReceipt, int64) error
}

var memberFeeRevision = regexp.MustCompile(`^(0|[1-9][0-9]{0,17})$`)

func cloneFeeLimit(n *int64) *int64 {
	if n == nil {
		return nil
	}
	v := *n
	return &v
}
func cloneMemberFeeCommand(c MemberFeeLimitCommand) MemberFeeLimitCommand {
	c.Single = cloneFeeLimit(c.Single)
	c.Monthly = cloneFeeLimit(c.Monthly)
	return c
}
func cloneMemberFeeReceipt(r MemberFeeLimitReceipt) MemberFeeLimitReceipt {
	r.Command = cloneMemberFeeCommand(r.Command)
	r.PreviousSingle = cloneFeeLimit(r.PreviousSingle)
	r.PreviousMonthly = cloneFeeLimit(r.PreviousMonthly)
	return r
}
func RecordMemberFeeLimitTx(ctx context.Context, store MemberFeeLimitStore, in MemberFeeLimitCommand, at time.Time, verify func(context.Context) (MemberFeeLimitAccess, error)) (MemberFeeLimitReceipt, error) {
	in = cloneMemberFeeCommand(in)
	in.Reason = strings.TrimSpace(in.Reason)
	if !quoteIdentity.MatchString(in.WorkspaceID) || !quoteIdentity.MatchString(in.UserID) || !quoteIdentity.MatchString(in.ActionID) || !memberFeeRevision.MatchString(in.ExpectedMemberRevision) || in.ExpectedRevision < 0 || in.ExpectedRevision == math.MaxInt64 || at.IsZero() || in.Single != nil && *in.Single < 0 || in.Monthly != nil && *in.Monthly < 0 || !utf8.ValidString(in.Reason) || utf8.RuneCountInString(in.Reason) < 1 || utf8.RuneCountInString(in.Reason) > 500 {
		return MemberFeeLimitReceipt{}, kernel.ErrInvalid
	}
	for _, r := range in.Reason {
		if unicode.IsControl(r) {
			return MemberFeeLimitReceipt{}, kernel.ErrInvalid
		}
	}
	if store == nil || verify == nil {
		return MemberFeeLimitReceipt{}, ErrUnavailable
	}
	if err := store.LockMemberFeeLimit(ctx, in.WorkspaceID, in.UserID); err != nil {
		return MemberFeeLimitReceipt{}, err
	}
	access, err := verify(ctx)
	if err != nil {
		return MemberFeeLimitReceipt{}, err
	}
	if !quoteIdentity.MatchString(access.ActorID) || access.ActorRole != "owner" || access.TargetRole != "member" {
		return MemberFeeLimitReceipt{}, kernel.ErrForbidden
	}
	old, found, err := store.FindMemberFeeLimitAction(ctx, in.WorkspaceID, access.ActorID, in.ActionID)
	if err != nil {
		return MemberFeeLimitReceipt{}, err
	}
	if found {
		if old.WorkspaceID != in.WorkspaceID || old.UserID != in.UserID || old.ActorID != access.ActorID || !reflect.DeepEqual(old.Command, in) {
			return MemberFeeLimitReceipt{}, kernel.ErrConflict
		}
		return cloneMemberFeeReceipt(old), nil
	}
	if access.MemberRevision != in.ExpectedMemberRevision {
		return MemberFeeLimitReceipt{}, kernel.ErrConflict
	}
	current, found, err := store.CurrentMemberFeeLimit(ctx, in.WorkspaceID, in.UserID)
	if err != nil {
		return MemberFeeLimitReceipt{}, err
	}
	if found && (current.WorkspaceID != in.WorkspaceID || current.UserID != in.UserID || current.Revision < 1) {
		return MemberFeeLimitReceipt{}, kernel.ErrConflict
	}
	if !found {
		current = MemberFeeLimitReceipt{}
	}
	if current.Revision != in.ExpectedRevision {
		return MemberFeeLimitReceipt{}, kernel.ErrConflict
	}
	receipt := MemberFeeLimitReceipt{ID: kernel.NewID(), WorkspaceID: in.WorkspaceID, UserID: in.UserID, ActorID: access.ActorID, PreviousID: current.ID, Revision: current.Revision + 1, PreviousSingle: cloneFeeLimit(current.Command.Single), PreviousMonthly: cloneFeeLimit(current.Command.Monthly), Command: in, RecordedAt: at.UTC().Truncate(time.Microsecond)}
	if err := store.AppendMemberFeeLimit(ctx, cloneMemberFeeReceipt(receipt), in.ExpectedRevision); err != nil {
		return MemberFeeLimitReceipt{}, err
	}
	return cloneMemberFeeReceipt(receipt), nil
}
