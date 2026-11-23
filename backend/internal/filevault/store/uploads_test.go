package filevaultstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/filevault"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/testutil"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestUploadAdapterPreservesNullableFactsAndErrors(t *testing.T) {
	db := testutil.MigratedDatabase(t)
	ctx := context.Background()
	wid, uid := kernel.NewID(), kernel.NewID()
	if _, err := db.Exec(`INSERT INTO workspaces(id,name) VALUES($1,'adapter')`, wid); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO merchant_users(id,email,password_hash) VALUES($1,'adapter@example.test','!fixture')`, uid); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	store := NewUploadStore(tx, nil, nil, nil)
	at := time.Date(2026, 11, 12, 1, 0, 0, 0, time.UTC)
	in := filevault.UploadCreation{ID: kernel.NewID(), WorkspaceID: wid, UserID: uid, FileID: kernel.NewID(), VersionID: kernel.NewID(), Key: "adapter", Fingerprint: strings.Repeat("b", 64), Input: filevault.Input{Name: "fixture.png", ContentType: "image/png", RightsBasis: "synthetic", SHA256: strings.Repeat("a", 64), ByteSize: 12}, CreatedAt: at, ExpiresAt: at.Add(30 * time.Minute)}
	if err := store.InsertUpload(ctx, in); err != nil {
		t.Fatal(err)
	}
	got, err := store.LockUpload(ctx, uid, wid, in.ID)
	if err != nil || got.LeaseUntil != nil || got.Token != "" || got.StagingKey != "" || got.SHA256 != nil || got.ByteSize != nil || got.Media != nil || got.FailureCode != nil || got.ExpectedSHA != in.Input.SHA256 || got.ExpectedSize != 12 || got.ContentType != "image/png" || !got.ExpiresAt.Equal(in.ExpiresAt) {
		t.Fatalf("nullable facts lost: %+v %v", got, err)
	}
	if _, err := store.LockUpload(ctx, uid, kernel.NewID(), in.ID); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("foreign upload read: %v", err)
	}
	if id, hash, found, err := store.FindUpload(ctx, wid, uid, in.Key); err != nil || !found || id != in.ID || hash != in.Fingerprint {
		t.Fatalf("receipt mapping: %s %s %v %v", id, hash, found, err)
	}
	if _, _, found, err := store.FindUpload(ctx, wid, uid, "missing"); err != nil || found {
		t.Fatalf("missing receipt: %v %v", found, err)
	}
	metadataFailure := errors.New("metadata unavailable")
	withFailure := NewUploadStore(tx, nil, func(context.Context, string, string, *filevault.Upload) error { return metadataFailure }, nil)
	if _, err := withFailure.LockUpload(ctx, uid, wid, in.ID); !errors.Is(err, metadataFailure) {
		t.Fatalf("metadata error lost: %v", err)
	}
	if err := store.ReceiveUpload(ctx, in.ID, kernel.NewID()); err != nil {
		t.Fatal(err)
	}
	until := at.Add(time.Minute)
	token := kernel.NewID()
	if err := store.StartValidation(ctx, in.ID, in.VersionID, token, until); err != nil {
		t.Fatal(err)
	}
	got, err = store.LockUpload(ctx, uid, wid, in.ID)
	if err != nil || got.LeaseUntil == nil || !got.LeaseUntil.Equal(until) || got.Token != token || got.State != "validating" {
		t.Fatalf("lease facts lost: %+v %v", got, err)
	}
	hash, size, media := in.Input.SHA256, int64(12), filevault.Media{Kind: "image", ContentType: "image/png", Width: 8, Height: 8, Streams: 1}
	if err := store.SaveVersion(ctx, in.VersionID, filevault.VersionResult{State: "ready", SHA256: &hash, ByteSize: &size, Media: &media}); err != nil {
		t.Fatal(err)
	}
	got, err = store.LockUpload(ctx, uid, wid, in.ID)
	if err != nil || got.SHA256 == nil || *got.SHA256 != hash || got.ByteSize == nil || *got.ByteSize != size || got.Media == nil || *got.Media != media {
		t.Fatalf("stored media facts lost: %+v %v", got, err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LockUpload(ctx, uid, wid, in.ID); !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("query failure became not-found: %v", err)
	}
	if _, _, _, err := store.FindUpload(ctx, wid, uid, in.Key); !errors.Is(err, sql.ErrTxDone) {
		t.Fatalf("receipt query failure lost: %v", err)
	}
}
