package port

import (
	"context"
	"errors"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	ErrMissing       = errors.New("storage object not found")
	ErrExists        = errors.New("immutable storage object already exists")
	ErrDenied        = errors.New("storage access denied")
	ErrUnavailable   = errors.New("storage operation unavailable")
	ErrInvalidParts  = errors.New("storage rejected multipart receipts")
	ErrInvalidTarget = errors.New("invalid project storage configuration")
)

type ProjectConfig struct {
	Provider, Bucket, Region, Endpoint, Prefix string
	AccessKeyID, SecretAccessKey               string
	PathStyle                                  bool
}

type SignedRequest struct {
	URL       string
	Headers   map[string]string
	ExpiresAt time.Time
}
type CompletedPart struct {
	Number int32
	ETag   string
}
type ProjectStore interface {
	Provider() string
	Open(context.Context, string) (io.ReadCloser, error)
	Create(context.Context, string, io.ReadSeeker, int64, string) error
	Delete(context.Context, string) error
	AnonymousRead(context.Context, string) error
	SignGet(context.Context, string, time.Duration) (SignedRequest, error)
	SignDownload(context.Context, string, string, time.Duration) (SignedRequest, error)
	SignPut(context.Context, string, string, int64, time.Duration) (SignedRequest, error)
	BeginMultipart(context.Context, string, string) (string, error)
	SignPart(context.Context, string, string, int32, int64, time.Duration) (SignedRequest, error)
	CompleteMultipart(context.Context, string, string, []CompletedPart) error
	AbortMultipart(context.Context, string, string) error
}

var bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)
var regionName = regexp.MustCompile(`^[a-z][a-z0-9-]{1,60}$`)
var r2Endpoint = regexp.MustCompile(`^[a-z0-9]+(?:\.(?:eu|fedramp))?\.r2\.cloudflarestorage\.com$`)

func ValidateProjectTarget(provider, bucket, region, endpoint, prefix string, pathStyle bool) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Port() != "" || u.Path != "" && u.Path != "/" || !bucketName.MatchString(bucket) || !regionName.MatchString(region) {
		return ErrInvalidTarget
	}
	if prefix != "" && !ValidLogicalKey(strings.TrimSuffix(prefix, "/")) {
		return ErrInvalidTarget
	}
	switch provider {
	case "r2":
		if region == "auto" && r2Endpoint.MatchString(u.Host) {
			return nil
		}
	case "s3":
		if u.Host == "s3."+region+".amazonaws.com" || (strings.HasPrefix(region, "cn-") && u.Host == "s3."+region+".amazonaws.com.cn") || (region == "us-east-1" && u.Host == "s3.amazonaws.com") {
			return nil
		}
	case "oss":
		if u.Host == "oss-"+region+".aliyuncs.com" && !pathStyle {
			return nil
		}
	}
	return ErrInvalidTarget
}

// ValidLogicalKey preserves the stored spelling and rejects ambiguous path segments.
func ValidLogicalKey(key string) bool {
	if key == "" || len(key) > 1024 || strings.ContainsAny(key, "\\?#%") {
		return false
	}
	for _, r := range key {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	for _, seg := range strings.Split(key, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}
