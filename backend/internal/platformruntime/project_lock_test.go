package platformruntime

import (
	"context"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	files "saasforge.local/backend/internal/filevault/usecase"
)

// Both API and worker may query the business database while holding an upload
// lock. Even a pool with one connection must permit that nested operation.
func TestProjectLockLeavesBusinessPoolAvailable(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	query := u.Query()
	query.Set("pool_max_conns", "1")
	u.RawQuery = query.Encode()
	makeRuntime := func() *Runtime {
		rt, e := NewRuntime(t.Context(), Config{ServiceName: "user-api", DatabaseURL: u.String()})
		require.NoError(t, e)
		t.Cleanup(rt.Close)
		return rt
	}
	first, second := makeRuntime(), makeRuntime()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	repo := first.Modules.fileService().Repo
	other := second.Modules.fileService().Repo
	require.NoError(t, repo.WithUpload(ctx, "one-file-lock", func() error {
		err := first.DB.Ping(ctx)
		if err != nil {
			return err
		}
		returnErr := other.WithUpload(ctx, "one-file-lock", func() error { t.Error("another instance obtained the same upload lock"); return nil })
		require.ErrorIs(t, returnErr, files.ErrConflict)
		return nil
	}))
	require.NoError(t, other.WithUpload(ctx, "one-file-lock", func() error { return second.DB.Ping(ctx) }))
}
