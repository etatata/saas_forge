package storage

import (
	"testing"
	"time"
)

func TestPresignerBindsUploadConstraints(t *testing.T) {
	cfg := Backend{ID: "s3", Provider: "aws_s3", Bucket: "test-bucket", Region: "us-east-1", Endpoint: "https://s3.us-east-1.amazonaws.com", PathStyle: true}
	cfg.Credentials.IDEnv, cfg.Credentials.SecretEnv = "ID", "SECRET"
	presigner, err := NewPresigner(cfg, func(string) string { return "credential" })
	if err != nil {
		t.Fatal(err)
	}
	result, err := presigner.Put("w1", "avatar", "v1", "0000000000000000000000000000000000000000000000000000000000000000", 12, time.Minute)
	if err != nil || result.URL == "" || result.Headers["x-amz-meta-workspace"] != "w1" || result.ExpiresAt.Before(time.Now()) {
		t.Fatalf("invalid presign result: %#v %v", result, err)
	}
	if _, err := presigner.Put("", "avatar", "v1", "hash", 12, time.Minute); err == nil {
		t.Fatal("missing workspace accepted")
	}
}
