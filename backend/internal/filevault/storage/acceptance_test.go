package storage

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"image"
	"image/png"
	"net/http"
	"os"
	"testing"
	"time"
)

// Never runs from ordinary CI. Uses a unique, synthetic-only prefix and removes
// only the exact object whose first conditional write returned success.
func TestLivePrivateImmutableRoundTrip(t *testing.T) {
	path := os.Getenv("STORAGE_ACCEPTANCE_CONFIG")
	if path == "" || os.Getenv("ALLOW_CLOUD_TEST_WRITES") != "true" {
		t.Skip("explicit controlled cloud acceptance configuration required")
	}
	config, e := LoadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	var data bytes.Buffer
	if e = png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 240, 240))); e != nil {
		t.Fatal(e)
	}
	ids := []string{config.Replication.OSSID, config.Replication.R2ID}
	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			cfg, e := config.Backend(id)
			if e != nil {
				t.Fatal(e)
			}
			// This override is local to the explicit acceptance test. The configuration
			// file and production runtime mode are never changed.
			if cfg.Provider == "aliyun_oss" {
				cfg.OSSWriteMode = "cloud_test"
			}
			var random [16]byte
			if _, e = rand.Read(random[:]); e != nil {
				t.Fatal(e)
			}
			token := hex.EncodeToString(random[:])
			prefix := "verification/saasforge-4-1/" + token + "/"
			key := "00000000-0000-0000-0000-000000000001"
			remote, e := NewRemote(cfg, os.Getenv, prefix, nil)
			if e != nil {
				t.Fatal(e)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			if e = remote.Probe(ctx); e != nil {
				t.Fatalf("read-only bucket checks: %v", e)
			}
			expected, e := remote.PutNew(ctx, key, data.Bytes())
			if e != nil {
				t.Fatalf("conditional first write: %v", e)
			}
			t.Cleanup(func() {
				cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				if err := remote.Delete(cleanup, key); err != nil {
					t.Errorf("cleanup failed for own object prefix=%s key=%s: %v", prefix, key, err)
				} else {
					t.Log("own test object deleted")
				}
			})
			got, actual, e := remote.Get(ctx, key)
			if e != nil || !bytes.Equal(got, data.Bytes()) || actual != expected {
				t.Fatalf("readback integrity: %v", e)
			}
			if _, e = remote.PutNew(ctx, key, []byte("must not overwrite")); !errors.Is(e, ErrExists) {
				t.Fatalf("overwrite not rejected: %v", e)
			}
			got, actual, e = remote.Get(ctx, key)
			if e != nil || !bytes.Equal(got, data.Bytes()) || actual != expected {
				t.Fatalf("overwrite changed bytes: %v", e)
			}
			address := cfg.Endpoint + "/" + cfg.Bucket + "/" + prefix + key
			if cfg.Provider == "aliyun_oss" {
				address = "https://" + cfg.Bucket + ".oss-" + cfg.Region + ".aliyuncs.com/" + prefix + key
			}
			request, e := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
			if e != nil {
				t.Fatal("invalid anonymous probe")
			}
			resp, e := safeHTTP(nil).Do(request)
			if e != nil {
				t.Fatal("anonymous probe unavailable")
			}
			resp.Body.Close()
			if resp.StatusCode != 403 && resp.StatusCode != 404 {
				t.Fatalf("anonymous access was not denied: status=%d", resp.StatusCode)
			}
			t.Logf("provider=%s prefix=%s sha256=%s bytes=%d immutable=true anonymous_status=%d", remote.Provider(), prefix, actual.SHA256, actual.Size, resp.StatusCode)
		})
	}
}
