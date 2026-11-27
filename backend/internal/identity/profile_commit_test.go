package identity

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"

	"saasforge.local/backend/internal/testutil"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Keep the real PostgreSQL commit; lose only the client acknowledgement after it.
type lostCommitConnector struct {
	base driver.Connector
	fail *atomic.Bool
}

func (c lostCommitConnector) Driver() driver.Driver { return c.base.Driver() }
func (c lostCommitConnector) Connect(ctx context.Context) (driver.Conn, error) {
	v, e := c.base.Connect(ctx)
	if e != nil {
		return nil, e
	}
	return &lostCommitConn{Conn: v, fail: c.fail}, nil
}

type lostCommitConn struct {
	driver.Conn
	fail *atomic.Bool
}

func (c *lostCommitConn) BeginTx(ctx context.Context, o driver.TxOptions) (driver.Tx, error) {
	tx, e := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, o)
	if e != nil {
		return nil, e
	}
	return lostCommitTx{Tx: tx, fail: c.fail}, nil
}
func (c *lostCommitConn) ExecContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Result, error) {
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, q, a)
}
func (c *lostCommitConn) QueryContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Rows, error) {
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, q, a)
}
func (c *lostCommitConn) CheckNamedValue(v *driver.NamedValue) error {
	if check, ok := c.Conn.(driver.NamedValueChecker); ok {
		return check.CheckNamedValue(v)
	}
	return driver.ErrSkip
}

type lostCommitTx struct {
	driver.Tx
	fail *atomic.Bool
}

func (tx lostCommitTx) Commit() error {
	if e := tx.Tx.Commit(); e != nil {
		return e
	}
	if tx.fail.Swap(false) {
		return errors.New("fixture: commit acknowledgement lost")
	}
	return nil
}
func TestAvatarSurvivesACommittedTransactionWithLostAcknowledgement(t *testing.T) {
	s, _ := fixture(t)
	owner := merchantSession(t, s)
	ctx := context.Background()
	original := fixtureDB(t, s)
	var schema string
	if e := original.QueryRow("SELECT current_schema()").Scan(&schema); e != nil {
		t.Fatal(e)
	}
	cfg, e := pgx.ParseConfig(testutil.ReconnectURL(t, original))
	if e != nil {
		t.Fatal(e)
	}
	cfg.RuntimeParams["search_path"] = schema
	flag := &atomic.Bool{}
	proxy := sql.OpenDB(lostCommitConnector{base: stdlib.GetConnector(*cfg), fail: flag})
	defer proxy.Close()
	store, e := NewLocalAvatarStore(filepath.Join(t.TempDir(), "avatars"))
	if e != nil {
		t.Fatal(e)
	}
	s.cfg.AvatarStore = store
	bindFixtureDB(t, s, proxy)
	flag.Store(true)
	if _, e = s.UploadAvatar(ctx, owner, "0", bytes.NewReader(avatarPNG(t))); e == nil {
		t.Fatal("lost acknowledgement was not exposed")
	}
	bindFixtureDB(t, s, original)
	p, e := s.GetProfile(ctx, owner)
	if e != nil || p.AvatarVersion == nil {
		t.Fatal("real transaction did not commit", e)
	}
	if _, e = s.ReadAvatar(ctx, owner, *p.AvatarVersion); e != nil {
		t.Fatal("uncertain commit deleted the current committed avatar", e)
	}
}
