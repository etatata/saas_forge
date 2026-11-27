package identity

import (
	"context"
	"saasforge.local/backend/internal/identity/facts"
	"saasforge.local/backend/internal/workspace"
	"errors"
	"strings"
	"testing"
)

func TestWorkspaceCapabilityPreservesConfiguredFactory(t *testing.T) {
	store := &workspaceRunnerMemory{}
	want := &workspace.Service{}
	session := Session{IdentityDomain: Merchant, UserID: "configured-actor"}
	called := false
	s, err := New(Config{Store: store, Transact: func(context.Context, func(Store) error) error {
		t.Fatal("factory eagerly entered transaction")
		return nil
	}, Key: []byte(strings.Repeat("K", 32)), MerchantOrigin: "https://merchant.test", AdminOrigin: "https://admin.test", Workspace: func(actual Session, actualStore Store) *workspace.Service {
		called = true
		if actual.UserID != session.UserID || actual.IdentityDomain != session.IdentityDomain || actualStore != store {
			t.Fatal("configured factory lost session or store")
		}
		return want
	}})
	if err != nil {
		t.Fatal(err)
	}
	if s.WorkspaceService(session) != want || !called {
		t.Fatal("configured factory bypassed")
	}
}

func TestWorkspacePortEntersConfiguredTransactionBeforeIdentityRead(t *testing.T) {
	runnerError := errors.New("transaction unavailable")
	p := &workspaceRunnerMemory{}
	poolCalls := 0
	s, err := New(Config{Store: p, Transact: func(context.Context, func(Store) error) error { poolCalls++; return runnerError }, Key: []byte(strings.Repeat("K", 32)), MerchantOrigin: "https://merchant.test", AdminOrigin: "https://admin.test"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.WorkspaceService(Session{IdentityDomain: Merchant, UserID: "u"}).EnsureWorkspace(context.Background(), workspaceActor(Session{IdentityDomain: Merchant, UserID: "u"}))
	if !errors.Is(err, runnerError) || poolCalls != 1 {
		t.Fatalf("workspace skipped configured transaction runner: %v", err)
	}
}

type workspaceRunnerMemory struct {
	Store
	readError error
}

func (*workspaceRunnerMemory) WorkspaceData() facts.WorkspaceData { return nil }
func (p *workspaceRunnerMemory) ReadAccount(context.Context, Domain, string, string, bool) (AccountRecord, error) {
	if p.readError != nil {
		return AccountRecord{}, p.readError
	}
	return AccountRecord{}, errors.New("identity read outside runner")
}

func TestWorkspacePortBoundServiceReusesTransactionWithoutPoolRunner(t *testing.T) {
	readError := errors.New("bound account read")
	p := &workspaceRunnerMemory{readError: readError}
	poolCalls := 0
	s, err := New(Config{Store: p, Transact: func(context.Context, func(Store) error) error {
		poolCalls++
		return errors.New("unexpected pool transaction")
	}, Key: []byte(strings.Repeat("K", 32)), MerchantOrigin: "https://merchant.test", AdminOrigin: "https://admin.test"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Bind(p).WorkspaceService(Session{IdentityDomain: Merchant, UserID: "u"}).EnsureWorkspace(context.Background(), workspaceActor(Session{IdentityDomain: Merchant, UserID: "u"}))
	if !errors.Is(err, readError) || poolCalls != 0 {
		t.Fatalf("bound workspace opened pool transaction: calls=%d err=%v", poolCalls, err)
	}
}
