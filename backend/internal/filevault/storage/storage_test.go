package storage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

type wireFunc func(*http.Request) (*http.Response, error)

func (f wireFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Removing the provider-specific conditional header must allow the second write
// on the wire and fail this test. The actual SDK and its signer are exercised.
func TestIndependentProvidersRejectOverwriteAndReadFixedBytes(t *testing.T) {
	for _, provider := range []string{"aliyun_oss", "cloudflare_r2"} {
		t.Run(provider, func(t *testing.T) {
			var mu sync.Mutex
			var stored []byte
			client := &http.Client{Transport: wireFunc(func(r *http.Request) (*http.Response, error) {
				mu.Lock()
				defer mu.Unlock()
				auth := r.Header.Get("Authorization")
				wantAuth := "AWS4-HMAC-SHA256"
				if provider == "aliyun_oss" {
					wantAuth = "OSS4-HMAC-SHA256"
				}
				if !strings.HasPrefix(auth, wantAuth) {
					t.Errorf("wrong provider signing protocol")
				}
				status := 200
				body := ""
				h := make(http.Header)
				if r.Method == "PUT" {
					if provider == "aliyun_oss" && (r.Header.Get("x-oss-forbid-overwrite") != "true" || r.Header.Get("x-oss-object-acl") != "private") {
						t.Error("OSS missing immutable/private write constraints")
					}
					if provider == "cloudflare_r2" && r.Header.Get("If-None-Match") != "*" {
						t.Error("R2 missing conditional write")
					}
					if stored != nil {
						status = 412
						body = "<Error><Code>PreconditionFailed</Code><Message>secret-must-not-escape</Message></Error>"
					} else {
						stored, _ = io.ReadAll(r.Body)
						h.Set("ETag", `"etag"`)
					}
				} else if r.Method == "GET" && r.URL.Query().Has("versioning") {
					body = `<VersioningConfiguration xmlns="http://doc.oss-cn-hangzhou.aliyuncs.com"></VersioningConfiguration>`
				} else if r.Method == "GET" {
					body = string(stored)
				}
				return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			})}
			cfg := Backend{ID: "test", Provider: provider, Bucket: "test-bucket", Region: "cn-beijing", Endpoint: "https://oss-cn-beijing.aliyuncs.com", OSSWriteMode: "cloud_test"}
			if provider == "cloudflare_r2" {
				cfg.Region = "auto"
				cfg.Endpoint = "https://account.r2.cloudflarestorage.com"
			}
			cfg.Credentials.IDEnv = "TEST_ID"
			cfg.Credentials.SecretEnv = "TEST_SECRET"
			remote, err := NewRemote(cfg, func(k string) string { return "test-credential" }, "verification/test-run/", client)
			if err != nil {
				t.Fatal(err)
			}
			key := "00000000-0000-0000-0000-000000000001"
			receipt, err := remote.PutNew(context.Background(), key, []byte("abc"))
			if err != nil || receipt.SHA256 != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
				t.Fatalf("write failed: %v", err)
			}
			if _, err = remote.PutNew(context.Background(), key, []byte("replacement")); !errors.Is(err, ErrExists) {
				t.Fatalf("overwrite was not rejected: %v", err)
			}
			raw, _, err := remote.Get(context.Background(), key)
			if err != nil || string(raw) != "abc" {
				t.Fatalf("final bytes changed: %v", err)
			}
		})
	}
}

func TestConfigurationRejectsMissingSecretsWrongRegionAndLocalTestCloudWrites(t *testing.T) {
	cfg := Backend{ID: "test", Provider: "aliyun_oss", Bucket: "test-bucket", Region: "cn-beijing", Endpoint: "https://oss-cn-beijing.aliyuncs.com", OSSWriteMode: "local_test"}
	cfg.Credentials.IDEnv = "TEST_ID"
	cfg.Credentials.SecretEnv = "TEST_SECRET"
	if _, err := NewRemote(cfg, func(string) string { return "" }, "verification/test/", nil); err == nil {
		t.Fatal("missing secrets accepted")
	}
	remote, err := NewRemote(cfg, func(string) string { return "synthetic" }, "verification/test/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := remote.PutNew(context.Background(), "00000000-0000-0000-0000-000000000001", []byte("abc")); !errors.Is(err, ErrWriteDisabled) {
		t.Fatalf("local_test enabled cloud writes: %v", err)
	}
	if err := remote.Delete(context.Background(), "00000000-0000-0000-0000-000000000001"); !errors.Is(err, ErrWriteDisabled) {
		t.Fatalf("local_test enabled cloud deletion: %v", err)
	}
	cfg.Endpoint = "https://oss-cn-hangzhou.aliyuncs.com"
	if _, err = NewRemote(cfg, func(string) string { return "synthetic" }, "verification/test/", nil); err == nil {
		t.Fatal("mismatched OSS region accepted")
	}
	cfg.Endpoint = "https://oss-cn-beijing.aliyuncs.com"
	if _, err = NewRemote(cfg, func(string) string { return "synthetic" }, "../escape/", nil); err == nil {
		t.Fatal("unsafe prefix accepted")
	}
}

func TestAWSS3RemoteUsesRegionAndConditionalWrites(t *testing.T) {
	var putSeen bool
	client := &http.Client{Transport: wireFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method == "PUT" {
			putSeen = true
			if r.Header.Get("If-None-Match") != "*" {
				t.Error("AWS S3 missing immutable write condition")
			}
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("abc")), Request: r}, nil
	})}
	cfg := Backend{ID: "s3", Provider: "aws_s3", Bucket: "test-bucket", Region: "us-east-1", Endpoint: "https://s3.us-east-1.amazonaws.com", PathStyle: true}
	cfg.Credentials.IDEnv, cfg.Credentials.SecretEnv = "ID", "SECRET"
	remote, err := NewRemote(cfg, func(string) string { return "credential" }, "verification/test/", client)
	if err != nil {
		t.Fatal(err)
	}
	if remote.Provider() != "s3" {
		t.Fatalf("provider = %q", remote.Provider())
	}
	if _, err := remote.PutNew(context.Background(), "00000000-0000-0000-0000-000000000001", []byte("abc")); err != nil || !putSeen {
		t.Fatalf("AWS S3 write failed: %v", err)
	}
}

func TestOSSVersionedOrUncheckableBucketNeverReceivesPut(t *testing.T) {
	for _, state := range []string{"Enabled", "Suspended", "denied"} {
		t.Run(state, func(t *testing.T) {
			puts := 0
			client := &http.Client{Transport: wireFunc(func(r *http.Request) (*http.Response, error) {
				status := 200
				body := "<VersioningConfiguration><Status>" + state + "</Status></VersioningConfiguration>"
				if state == "denied" {
					status = 403
					body = "<Error><Code>AccessDenied</Code><Message>never-log-secret</Message></Error>"
				}
				if r.Method == "PUT" {
					puts++
				}
				return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			})}
			cfg := Backend{ID: "oss-test", Provider: "aliyun_oss", Bucket: "test-bucket", Region: "cn-beijing", Endpoint: "https://oss-cn-beijing.aliyuncs.com", OSSWriteMode: "cloud_test"}
			cfg.Credentials.IDEnv = "ID"
			cfg.Credentials.SecretEnv = "SECRET"
			remote, err := NewRemote(cfg, func(string) string { return "test-secret" }, "verification/run/", client)
			if err != nil {
				t.Fatal(err)
			}
			_, err = remote.PutNew(context.Background(), "00000000-0000-0000-0000-000000000001", []byte("abc"))
			if err == nil || puts != 0 {
				t.Fatalf("unsafe write reached bucket: puts=%d err=%v", puts, err)
			}
			if strings.Contains(err.Error(), "never-log-secret") {
				t.Fatal("provider body escaped error redaction")
			}
		})
	}
}
