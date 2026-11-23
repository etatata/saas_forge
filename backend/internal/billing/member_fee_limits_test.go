package billing

import (
	"context"
	"dianying.local/backend/internal/kernel"
	"errors"
	"testing"
	"time"
)

type memberFeeMemory struct {
	MemberFeeLimitStore
	current MemberFeeLimitReceipt
	facts   []MemberFeeLimitReceipt
}

func (m *memberFeeMemory) LockMemberFeeLimit(context.Context, string, string) error { return nil }
func (m *memberFeeMemory) FindMemberFeeLimitAction(_ context.Context, wid, actor, action string) (MemberFeeLimitReceipt, bool, error) {
	for _, r := range m.facts {
		if r.WorkspaceID == wid && r.ActorID == actor && r.Command.ActionID == action {
			return r, true, nil
		}
	}
	return MemberFeeLimitReceipt{}, false, nil
}
func (m *memberFeeMemory) CurrentMemberFeeLimit(context.Context, string, string) (MemberFeeLimitReceipt, bool, error) {
	return m.current, m.current.Revision > 0, nil
}
func (m *memberFeeMemory) AppendMemberFeeLimit(_ context.Context, r MemberFeeLimitReceipt, expected int64) error {
	if m.current.Revision != expected {
		return kernel.ErrConflict
	}
	m.current = r
	m.facts = append(m.facts, r)
	return nil
}
func feeLimitNumber(v int64) *int64 { return &v }
func memberFeeCommand() MemberFeeLimitCommand {
	return MemberFeeLimitCommand{WorkspaceID: kernel.NewID(), UserID: kernel.NewID(), ActionID: kernel.NewID(), ExpectedMemberRevision: "3", Single: feeLimitNumber(300), Monthly: feeLimitNumber(2000), Reason: "缩小普通成员的新报价授权范围"}
}
func TestMemberFeeLimitRequiresCurrentOwnerAndMemberRevision(t *testing.T) {
	ctx := context.Background()
	in := memberFeeCommand()
	at := time.Date(2026, 11, 14, 1, 0, 0, 0, time.UTC)
	for _, role := range []string{"admin", "member", ""} {
		m := &memberFeeMemory{}
		_, err := RecordMemberFeeLimitTx(ctx, m, in, at, func(context.Context) (MemberFeeLimitAccess, error) {
			return MemberFeeLimitAccess{ActorID: kernel.NewID(), ActorRole: role, TargetRole: "member", MemberRevision: "3"}, nil
		})
		if !errors.Is(err, kernel.ErrForbidden) || len(m.facts) != 0 {
			t.Fatal("non-owner changed financial authority", role, err)
		}
	}
	m := &memberFeeMemory{}
	for _, target := range []struct{ role, revision string }{{"admin", "3"}, {"owner", "3"}, {"member", "4"}} {
		_, err := RecordMemberFeeLimitTx(ctx, m, in, at, func(context.Context) (MemberFeeLimitAccess, error) {
			return MemberFeeLimitAccess{ActorID: kernel.NewID(), ActorRole: "owner", TargetRole: target.role, MemberRevision: target.revision}, nil
		})
		if err == nil || len(m.facts) != 0 {
			t.Fatal("stale/incorrect target accepted", target, err)
		}
	}
	if _, err := RecordMemberFeeLimitTx(ctx, m, in, at, nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal("missing verifier accepted", err)
	}
}
func TestMemberFeeLimitAppendsBeforeAfterAndPreservesExactReplay(t *testing.T) {
	ctx := context.Background()
	m := &memberFeeMemory{}
	in := memberFeeCommand()
	actor := kernel.NewID()
	memberRevision := "3"
	at := time.Date(2026, 11, 14, 1, 0, 0, 123456789, time.UTC)
	verify := func(context.Context) (MemberFeeLimitAccess, error) {
		return MemberFeeLimitAccess{ActorID: actor, ActorRole: "owner", TargetRole: "member", MemberRevision: memberRevision}, nil
	}
	first, err := RecordMemberFeeLimitTx(ctx, m, in, at, verify)
	if err != nil || first.Revision != 1 || first.ActorID != actor || first.PreviousID != "" || first.PreviousSingle != nil || *first.Command.Single != 300 || first.RecordedAt.Nanosecond() != 123456000 {
		t.Fatal(first, err)
	}
	*in.Single = 999
	if *first.Command.Single != 300 {
		t.Fatal("caller rewrote frozen authority")
	}
	in.Single = feeLimitNumber(300)
	replay, err := RecordMemberFeeLimitTx(ctx, m, in, at.Add(time.Minute), verify)
	if err != nil || replay.ID != first.ID || len(m.facts) != 1 {
		t.Fatal("same action appended authority", replay, err)
	}
	in.Monthly = feeLimitNumber(3000)
	if _, err := RecordMemberFeeLimitTx(ctx, m, in, at, verify); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("same action changed meaning", err)
	}
	in.ActionID = kernel.NewID()
	if _, err := RecordMemberFeeLimitTx(ctx, m, in, at, verify); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("stale configuration baseline accepted", err)
	}
	in.ExpectedRevision = 1
	in.Single = nil
	in.Monthly = feeLimitNumber(0)
	second, err := RecordMemberFeeLimitTx(ctx, m, in, at, verify)
	if err != nil || second.Revision != 2 || second.PreviousID != first.ID || *second.PreviousSingle != 300 || *second.PreviousMonthly != 2000 || second.Command.Single != nil || *second.Command.Monthly != 0 || *m.facts[0].Command.Monthly != 2000 {
		t.Fatal("default reset/explicit zero/history lost", second, err)
	}
	memberRevision = "4"
	if replay, err := RecordMemberFeeLimitTx(ctx, m, first.Command, at, verify); err != nil || replay.ID != first.ID || m.current.ID != second.ID || len(m.facts) != 2 {
		t.Fatal("historical replay was lost or restored old authority", replay, err)
	}
}
func TestMemberFeeLimitRejectsNegativeAndInvalidSourcesBeforeWriting(t *testing.T) {
	for _, change := range []func(*MemberFeeLimitCommand){func(c *MemberFeeLimitCommand) { c.Single = feeLimitNumber(-1) }, func(c *MemberFeeLimitCommand) { c.Monthly = feeLimitNumber(-1) }, func(c *MemberFeeLimitCommand) { c.ExpectedMemberRevision = "-1" }, func(c *MemberFeeLimitCommand) { c.ActionID = "not-an-action" }, func(c *MemberFeeLimitCommand) { c.Reason = "" }} {
		in := memberFeeCommand()
		change(&in)
		m := &memberFeeMemory{}
		_, err := RecordMemberFeeLimitTx(context.Background(), m, in, time.Now(), func(context.Context) (MemberFeeLimitAccess, error) {
			t.Fatal("invalid input reached authorization")
			return MemberFeeLimitAccess{}, nil
		})
		if !errors.Is(err, kernel.ErrInvalid) || len(m.facts) != 0 {
			t.Fatal("invalid authority recorded", err)
		}
	}
}
