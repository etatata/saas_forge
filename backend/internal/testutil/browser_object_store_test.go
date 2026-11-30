package testutil

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"saasforge.local/backend/internal/filevault/port"
)

func TestBrowserObjectStoreWire(t *testing.T) {
	const origin = "http://127.0.0.1:3001"
	ctx := context.Background()
	bucket := NewBrowserObjectStore(t, origin)
	const key = "workspaces/w/file/1"
	p, err := bucket.SignPut(ctx, key, "text/plain", 5, time.Minute)
	require.NoError(t, err)
	do := func(method, address, body, site string, headers map[string]string) (int, http.Header, string) {
		req, e := http.NewRequest(method, address, strings.NewReader(body))
		require.NoError(t, e)
		if site != "" {
			req.Header.Set("Origin", site)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, e := http.DefaultClient.Do(req)
		require.NoError(t, e)
		defer resp.Body.Close()
		data, e := io.ReadAll(resp.Body)
		require.NoError(t, e)
		return resp.StatusCode, resp.Header, string(data)
	}
	status, h, _ := do("OPTIONS", p.URL, "", origin, nil)
	require.Equal(t, 204, status)
	require.Equal(t, origin, h.Get("Access-Control-Allow-Origin"))
	require.Contains(t, h.Get("Access-Control-Expose-Headers"), "ETag")
	status, _, _ = do("PUT", p.URL, "short", origin, p.Headers)
	require.Equal(t, 200, status)
	status, _, _ = do("PUT", p.URL, "again", origin, p.Headers)
	require.Equal(t, 412, status)
	require.ErrorIs(t, bucket.Create(ctx, key, bytes.NewReader([]byte("again")), 5, "text/plain"), port.ErrExists)
	require.ErrorIs(t, bucket.AnonymousRead(ctx, key), port.ErrDenied)
	g, err := bucket.SignGet(ctx, key, time.Second)
	require.NoError(t, err)
	status, h, body := do("GET", g.URL, "", origin, map[string]string{"Range": "bytes=1-3"})
	require.Equal(t, 206, status)
	require.Equal(t, "bytes 1-3/5", h.Get("Content-Range"))
	require.Equal(t, "hor", body)
	status, _, _ = do("GET", g.URL+"&extra=1", "", origin, nil)
	require.Equal(t, 403, status)
	_, h, _ = do("OPTIONS", g.URL, "", "https://other.example", nil)
	require.Empty(t, h.Get("Access-Control-Allow-Origin"))
	u, e := url.Parse(g.URL)
	require.NoError(t, e)
	require.Equal(t, "127.0.0.1", u.Hostname())
	for time.Now().Before(g.ExpiresAt) {
		time.Sleep(20 * time.Millisecond)
	}
	status, _, _ = do("GET", g.URL, "", origin, nil)
	require.Equal(t, 403, status)

	const movie = "workspaces/w/video/1"
	id, e := bucket.BeginMultipart(ctx, movie, "video/mp4")
	require.NoError(t, e)
	var parts []port.CompletedPart
	for i, b := range []string{"frame", "chunk"} {
		p, e := bucket.SignPart(ctx, movie, id, int32(i+1), int64(len(b)), time.Minute)
		require.NoError(t, e)
		status, h, _ := do("PUT", p.URL, b, origin, p.Headers)
		require.Equal(t, 200, status)
		require.NotEmpty(t, h.Get("ETag"))
		parts = append(parts, port.CompletedPart{Number: int32(i + 1), ETag: h.Get("ETag")})
	}
	require.NoError(t, bucket.CompleteMultipart(ctx, movie, id, parts))
	r, e := bucket.Open(ctx, movie)
	require.NoError(t, e)
	data, e := io.ReadAll(r)
	require.NoError(t, e)
	r.Close()
	require.Equal(t, "framechunk", string(data))
	id, e = bucket.BeginMultipart(ctx, movie, "video/mp4")
	require.NoError(t, e)
	require.NoError(t, bucket.AbortMultipart(ctx, movie, id))
	require.NoError(t, bucket.Delete(ctx, movie))
	_, e = bucket.Open(ctx, movie)
	require.True(t, errors.Is(e, port.ErrMissing))
}
func TestOperatorBucketPrefixes(t *testing.T) {
	store := NewLocalS3Store(t, "", "migration-first", "archive/old")
	g, e := store.SignGet(context.Background(), "workspaces/w/a", time.Minute)
	require.NoError(t, e)
	u, e := url.Parse(g.URL)
	require.NoError(t, e)
	require.Equal(t, "/migration-first/archive/old/workspaces/w/a", u.Path)
	store.SetAccess(false)
	count := store.RequestCount()
	_, e = store.Open(context.Background(), "workspaces/w/a")
	require.ErrorIs(t, e, port.ErrDenied)
	require.Equal(t, count+1, store.RequestCount())
}
