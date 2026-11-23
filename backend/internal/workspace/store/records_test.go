package workspacestore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/testutil"
	"dianying.local/backend/internal/workspace"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWorkspaceAdapterOptionalFactsAndQueryErrors(t *testing.T) {
	db := testutil.MigratedDatabase(t)
	ctx := context.Background()
	uid, wid := kernel.NewID(), kernel.NewID()
	if _, err := db.Exec(`INSERT INTO merchant_users(id,email,password_hash,email_verified_at) VALUES($1,'owner@example.test','!fixture',now())`, uid); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO workspaces(id,name) VALUES($1,'first')`, wid); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	store := New(tx)
	if err := store.InsertOwner(ctx, wid, uid); err != nil {
		t.Fatal(err)
	}
	sentinel := "stale-value"
	next := &sentinel
	if err := store.AlternateSpace(ctx, uid, wid, &next); err != nil || next != nil {
		t.Fatalf("NULL alternate did not clear value: %v %v", next, err)
	}
	other := kernel.NewID()
	if err := store.InsertSpace(ctx, other, "second"); err != nil {
		t.Fatal(err)
	}
	if err := store.InsertOwner(ctx, other, uid); err != nil {
		t.Fatal(err)
	}
	if err := store.AlternateSpace(ctx, uid, wid, &next); err != nil || next == nil || *next != other {
		t.Fatalf("alternate lost: %v %v", next, err)
	}
	at := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	first, second := kernel.NewID(), kernel.NewID()
	if err := store.InsertInvitation(ctx, first, "first@example.test", strings.Repeat("a", 64), "fixture", at, at.Add(time.Hour), wid, uid, "member"); err != nil {
		t.Fatal(err)
	}
	if err := store.InsertInvitation(ctx, second, "second@example.test", strings.Repeat("b", 64), "fixture", at, at.Add(time.Hour), wid, uid, "member"); err != nil {
		t.Fatal(err)
	}
	var role string
	var accepted, revoked *time.Time
	if err := store.LockInvitationRevocation(ctx, first, wid, &role, &accepted, &revoked); err != nil || role != "member" || accepted != nil || revoked != nil {
		t.Fatalf("NULL invitation facts: %q %v %v %v", role, accepted, revoked, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE registration_invitations SET delivered_at=$1 WHERE id=$2`, at, first); err != nil {
		t.Fatal(err)
	}
	var issuer string
	acceptedUID := &sentinel
	if err := store.LockInvitationAcceptance(ctx, first, "first@example.test", strings.Repeat("a", 64), at, &role, &issuer, &acceptedUID); err != nil || issuer != uid || acceptedUID != nil {
		t.Fatalf("NULL accepted user: %v %v", acceptedUID, err)
	}
	if err := store.AcceptInvitation(ctx, at, uid, wid, "fixture-mac", "fixture-key", first); err != nil {
		t.Fatal(err)
	}
	if err := store.LockInvitationRevocation(ctx, first, wid, &role, &accepted, &revoked); err != nil || accepted == nil || !accepted.Equal(at) || revoked != nil {
		t.Fatalf("accepted timestamp lost: %v %v %v", accepted, revoked, err)
	}
	if err := store.LockInvitationAcceptance(ctx, first, "first@example.test", strings.Repeat("a", 64), at, &role, &issuer, &acceptedUID); err != nil || acceptedUID == nil || *acceptedUID != uid {
		t.Fatalf("accepted user lost: %v %v", acceptedUID, err)
	}
	if err := store.RevokeInvitation(ctx, at, second); err != nil {
		t.Fatal(err)
	}
	if err := store.LockInvitationRevocation(ctx, second, wid, &role, &accepted, &revoked); err != nil || accepted != nil || revoked == nil || !revoked.Equal(at) {
		t.Fatalf("revoked timestamp lost: %v %v %v", accepted, revoked, err)
	}
	if err := store.MemberRole(ctx, wid, kernel.NewID(), &role); !errors.Is(err, workspace.ErrNotFound) {
		t.Fatalf("not-found mapping: %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := store.MemberRole(ctx, wid, uid, &role); !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("query failure changed to not-found: %v", err)
	}
	if err := store.AlternateSpace(ctx, uid, wid, &next); !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("alternate query failure lost: %v", err)
	}
}
