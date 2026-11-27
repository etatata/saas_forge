package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"saasforge.local/backend/internal/identity/facts"
	"saasforge.local/backend/internal/kernel"
	"saasforge.local/backend/internal/testutil"
)

func TestIdentityAdapterOptionalFactsAndQueryErrors(t *testing.T) {
	db := testutil.MigratedDatabase(t)
	ctx := context.Background()
	uid := kernel.NewID()
	if _, err := db.Exec(`INSERT INTO merchant_users(id,email,password_hash) VALUES($1,'adapter@example.test','!fixture')`, uid); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	store := New(tx)
	account, err := store.ReadAccount(ctx, facts.Merchant, "id", uid, true)
	if err != nil || account.ID != uid || account.VerifiedAt != nil || account.MFACiphertext != nil || len(account.Permissions) != 0 {
		t.Fatal("nullable account facts changed", err)
	}
	profile, err := store.ReadProfile(ctx, uid)
	if err != nil || profile.AvatarVersion != nil || profile.Revision != "0" {
		t.Fatal("nullable profile facts changed", err)
	}
	at := time.Date(2026, 11, 12, 1, 2, 3, 123456000, time.UTC)
	if _, err := tx.ExecContext(ctx, `UPDATE merchant_users SET email_verified_at=$1 WHERE id=$2`, at, uid); err != nil {
		t.Fatal(err)
	}
	account, err = store.ReadAccount(ctx, facts.Merchant, "email", "adapter@example.test", false)
	if err != nil || account.VerifiedAt == nil || !account.VerifiedAt.Equal(at) {
		t.Fatal("verified timestamp lost", err)
	}
	avatar := kernel.NewID()
	if err := store.InsertAvatar(ctx, avatar, uid, strings.Repeat("a", 64), 100); err != nil {
		t.Fatal(err)
	}
	if err := store.SetAvatar(ctx, uid, avatar); err != nil {
		t.Fatal(err)
	}
	profile, err = store.ReadProfile(ctx, uid)
	if err != nil || profile.AvatarVersion == nil || *profile.AvatarVersion != avatar || profile.Revision != "1" {
		t.Fatal("avatar fact or revision lost", err)
	}
	token := strings.Repeat("b", 64)
	if err := store.CreateSession(ctx, facts.Merchant, token, uid, 1, at, at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	session, err := store.ReadSession(ctx, facts.Merchant, token, at)
	if err != nil || session.UserID != uid || session.ReauthenticatedAt != nil || !session.ExpiresAt.Equal(at.Add(time.Hour)) {
		t.Fatal("nullable session facts changed", err)
	}
	if ok, err := store.MarkReauthenticated(ctx, facts.Merchant, token, uid, 1, at); err != nil || !ok {
		t.Fatal("could not mark session fresh", err)
	}
	session, err = store.ReadSession(ctx, facts.Merchant, token, at)
	if err != nil || session.ReauthenticatedAt == nil || !session.ReauthenticatedAt.Equal(at) {
		t.Fatal("reauthentication timestamp lost", err)
	}
	if _, err := store.ReadAccount(ctx, facts.Merchant, "id", kernel.NewID(), false); !errors.Is(err, facts.ErrNotFound) {
		t.Fatalf("account not-found mapping: %v", err)
	}
	if _, err := store.ReadSession(ctx, facts.Merchant, strings.Repeat("c", 64), at); !errors.Is(err, facts.ErrNotFound) {
		t.Fatalf("session not-found mapping: %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() error{
		"account": func() error { _, err := store.ReadAccount(ctx, facts.Merchant, "id", uid, false); return err },
		"profile": func() error { _, err := store.ReadProfile(ctx, uid); return err },
		"session": func() error { _, err := store.ReadSession(ctx, facts.Merchant, token, at); return err },
	} {
		if err := call(); !errors.Is(err, sql.ErrTxDone) {
			t.Fatalf("%s query error changed to not-found: %v", name, err)
		}
	}
}
