package testutil

import (
	"context"
	"crypto/md5" // S3 exposes a part ETag independent of the application's SHA-256 check.
	"crypto/rand"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"saasforge.local/backend/internal/filevault/port"
	"saasforge.local/backend/internal/filevault/storage"
)

// NewBrowserObjectStore uses the production S3 adapter with an isolated loopback
// bucket. Only this test transport rewrites its validated endpoint.
func NewBrowserObjectStore(t *testing.T, origin string) port.ProjectStore {
	t.Helper()
	return NewLocalS3Store(t, origin, "browser-files", "project")
}

// NewLocalS3Store keeps the supplied physical bucket and prefix in each SDK request.
func NewLocalS3Store(t *testing.T, origin, bucket, prefix string) *LocalS3Bucket {
	t.Helper()
	b := &LocalS3Bucket{bucket: bucket, origin: origin, root: t.TempDir(), grants: map[string]browserGrant{}, uploads: map[string]*browserUpload{}, types: map[string]string{}, transportToken: rand.Text()}
	srv := httptest.NewServer(http.HandlerFunc(b.serve))
	t.Cleanup(srv.Close)
	b.endpoint, _ = url.Parse(srv.URL)
	cfg := port.ProjectConfig{Provider: "s3", Region: "us-east-1", Endpoint: "https://s3.us-east-1.amazonaws.com", Bucket: bucket, Prefix: prefix, PathStyle: true, AccessKeyID: "test-fixture", SecretAccessKey: rand.Text()}
	sdk, err := storage.NewProjectStore(cfg, &http.Client{Transport: b})
	if err != nil {
		t.Fatal(err)
	}
	b.ProjectStore = sdk
	return b
}

// LocalS3Bucket exposes operator controls only to local object-store tests.
type LocalS3Bucket struct {
	revoked  bool
	requests int
	port.ProjectStore
	endpoint                             *url.URL
	origin, root, transportToken, bucket string
	mu                                   sync.Mutex
	grants                               map[string]browserGrant
	uploads                              map[string]*browserUpload
	types                                map[string]string
}

func (b *LocalS3Bucket) SetAccess(enabled bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.revoked = !enabled
}
func (b *LocalS3Bucket) RequestCount() int { b.mu.Lock(); defer b.mu.Unlock(); return b.requests }

type browserGrant struct {
	method  string
	request port.SignedRequest
}
type browserUpload struct {
	key, contentType, dir string
	etags                 map[int]string
}

// SDK traffic must pass through the private transport; all other requests are
// matched against the exact URL, method, headers and expiry issued by the SDK.
func (b *LocalS3Bucket) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.URL.Scheme = b.endpoint.Scheme
	req.URL.Host = b.endpoint.Host
	req.Host = b.endpoint.Host
	if strings.HasPrefix(req.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
		req.Header.Set("X-Local-Transport", b.transportToken)
	}
	return http.DefaultTransport.RoundTrip(req)
}
func (b *LocalS3Bucket) grant(method string, p port.SignedRequest, err error) (port.SignedRequest, error) {
	if err != nil {
		return port.SignedRequest{}, err
	}
	u, err := url.Parse(p.URL)
	if err != nil {
		return port.SignedRequest{}, err
	}
	u.Scheme = b.endpoint.Scheme
	u.Host = b.endpoint.Host
	p.URL = u.String()
	headers := make(map[string]string, len(p.Headers))
	for k, v := range p.Headers {
		headers[k] = v
	}
	b.mu.Lock()
	b.grants[u.RequestURI()] = browserGrant{method, port.SignedRequest{Headers: headers, ExpiresAt: p.ExpiresAt}}
	b.mu.Unlock()
	return p, nil
}
func (b *LocalS3Bucket) SignGet(ctx context.Context, key string, ttl time.Duration) (port.SignedRequest, error) {
	p, e := b.ProjectStore.SignGet(ctx, key, ttl)
	return b.grant("GET", p, e)
}
func (b *LocalS3Bucket) SignDownload(ctx context.Context, key, filename string, ttl time.Duration) (port.SignedRequest, error) {
	p, e := b.ProjectStore.SignDownload(ctx, key, filename, ttl)
	return b.grant("GET", p, e)
}
func (b *LocalS3Bucket) SignPut(ctx context.Context, key, mime string, size int64, ttl time.Duration) (port.SignedRequest, error) {
	p, e := b.ProjectStore.SignPut(ctx, key, mime, size, ttl)
	return b.grant("PUT", p, e)
}
func (b *LocalS3Bucket) SignPart(ctx context.Context, key, id string, n int32, size int64, ttl time.Duration) (port.SignedRequest, error) {
	p, e := b.ProjectStore.SignPart(ctx, key, id, n, size, ttl)
	return b.grant("PUT", p, e)
}
func (b *LocalS3Bucket) authorized(r *http.Request) bool {
	if r.Header.Get("X-Local-Transport") == b.transportToken {
		return true
	}
	g, ok := b.grants[r.URL.RequestURI()]
	if !ok || r.Method != g.method || !time.Now().Before(g.request.ExpiresAt) {
		return false
	}
	for k, want := range g.request.Headers {
		got := r.Header.Get(k)
		if strings.EqualFold(k, "Content-Length") {
			got = strconv.FormatInt(r.ContentLength, 10)
		}
		if got != want {
			return false
		}
	}
	return true
}
func (b *LocalS3Bucket) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") == b.origin && b.origin != "" {
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Origin", b.origin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, PUT, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, If-None-Match, Range")
		w.Header().Set("Access-Control-Expose-Headers", "ETag, Content-Length, Content-Range, Accept-Ranges")
	}
	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.requests++
	if b.revoked || !b.authorized(r) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	prefix := "/" + b.bucket + "/"
	key := strings.TrimPrefix(r.URL.Path, prefix)
	if key == r.URL.Path || !port.ValidLogicalKey(key) {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	path := filepath.Join(b.root, "objects", filepath.FromSlash(key))
	q := r.URL.Query()
	switch {
	case r.Method == "POST" && q.Has("uploads"):
		dir, err := os.MkdirTemp(b.root, "parts-")
		if err != nil {
			w.WriteHeader(500)
			return
		}
		id := rand.Text()
		b.uploads[id] = &browserUpload{key: key, contentType: r.Header.Get("Content-Type"), dir: dir, etags: map[int]string{}}
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprintf(w, "<InitiateMultipartUploadResult><UploadId>%s</UploadId></InitiateMultipartUploadResult>", id)
	case q.Has("uploadId"):
		b.multipart(w, r, key, path)
	case r.Method == "PUT":
		if r.Header.Get("If-None-Match") != "*" {
			w.WriteHeader(400)
			return
		}
		if _, ok := b.types[key]; ok {
			w.WriteHeader(412)
			return
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			w.WriteHeader(500)
			return
		}
		if _, err := savePart(path, r.Body); err != nil {
			w.WriteHeader(500)
			return
		}
		b.types[key] = r.Header.Get("Content-Type")
		w.WriteHeader(200)
	case r.Method == "GET":
		f, err := os.Open(path)
		if os.IsNotExist(err) {
			w.WriteHeader(404)
			return
		}
		if err != nil {
			w.WriteHeader(500)
			return
		}
		defer f.Close()
		if disposition := q.Get("response-content-disposition"); disposition != "" {
			w.Header().Set("Content-Disposition", disposition)
		}
		w.Header().Set("Content-Type", b.types[key])
		http.ServeContent(w, r, key, time.Time{}, f)
	case r.Method == "DELETE":
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			w.WriteHeader(500)
			return
		}
		delete(b.types, key)
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}

func savePart(path string, r io.Reader) (string, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return "", err
	}
	h := md5.New()
	_, err = io.Copy(io.MultiWriter(f, h), r)
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("\"%x\"", h.Sum(nil)), closeErr
}
func (b *LocalS3Bucket) multipart(w http.ResponseWriter, r *http.Request, key, path string) {
	id := r.URL.Query().Get("uploadId")
	up := b.uploads[id]
	if up == nil || up.key != key {
		w.WriteHeader(404)
		return
	}
	switch r.Method {
	case "PUT":
		n, err := strconv.Atoi(r.URL.Query().Get("partNumber"))
		if err != nil || n < 1 || n > 10000 {
			w.WriteHeader(400)
			return
		}
		tag, err := savePart(filepath.Join(up.dir, strconv.Itoa(n)), r.Body)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		up.etags[n] = tag
		w.Header().Set("ETag", tag)
		w.WriteHeader(200)
	case "POST":
		if r.Header.Get("If-None-Match") != "*" {
			w.WriteHeader(400)
			return
		}
		if _, ok := b.types[key]; ok {
			w.WriteHeader(412)
			return
		}
		var req struct {
			Parts []struct {
				Number int    `xml:"PartNumber"`
				Tag    string `xml:"ETag"`
			} `xml:"Part"`
		}
		if err := xml.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Parts) == 0 {
			w.WriteHeader(400)
			return
		}
		prev := 0
		for _, p := range req.Parts {
			if p.Number <= prev || p.Tag == "" || up.etags[p.Number] != p.Tag {
				w.WriteHeader(400)
				return
			}
			prev = p.Number
		}
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			w.WriteHeader(500)
			return
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		for _, p := range req.Parts {
			part, e := os.Open(filepath.Join(up.dir, strconv.Itoa(p.Number)))
			if e == nil {
				_, e = io.Copy(f, part)
				part.Close()
			}
			if e != nil {
				f.Close()
				os.Remove(path)
				w.WriteHeader(500)
				return
			}
		}
		if err := f.Close(); err != nil {
			os.Remove(path)
			w.WriteHeader(500)
			return
		}
		b.types[key] = up.contentType
		delete(b.uploads, id)
		os.RemoveAll(up.dir)
		w.Header().Set("Content-Type", "application/xml")
		io.WriteString(w, "<CompleteMultipartUploadResult/>")
	case "DELETE":
		delete(b.uploads, id)
		os.RemoveAll(up.dir)
		w.WriteHeader(204)
	default:
		w.WriteHeader(405)
	}
}
