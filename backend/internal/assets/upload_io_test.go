package assets

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"testing"
)

type checkedWriteStore struct {
	ObjectStore
	check func() error
}

func (s checkedWriteStore) Write(key string, data io.Reader) (string, int64, error) {
	if err := s.check(); err != nil {
		return "", 0, err
	}
	return s.ObjectStore.Write(key, data)
}

// Holding the workspace transaction across slow storage I/O would prevent
// another transaction from acquiring this lock and make the upload fail.
func TestUploadWritesStagingOutsideWorkspaceTransaction(t *testing.T) {
	f := fixture(t)
	u, raw := f.create(t)
	checked := false
	f.s.store = checkedWriteStore{ObjectStore: f.s.store, check: func() error {
		checked = true
		tx, err := f.db.BeginTx(context.Background(), &sql.TxOptions{})
		if err != nil {
			return err
		}
		defer tx.Rollback()
		_, err = tx.Exec("SELECT id FROM workspaces WHERE id=$1 FOR UPDATE NOWAIT", f.wid)
		return err
	}}
	if _, err := f.s.Put(context.Background(), f.session, f.wid, u.ID, bytes.NewReader(raw)); err != nil {
		t.Fatalf("staging I/O held the workspace lock: %v", err)
	}
	if !checked {
		t.Fatal("staging bytes were not written")
	}
}
