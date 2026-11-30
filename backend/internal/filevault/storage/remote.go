package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
	osscredentials "github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss/credentials"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"saasforge.local/backend/internal/filevault/port"
)

type Receipt = port.Receipt

// Location identifies a physical object independently of its content version.
// It never contains credentials, signed URLs, or a local staging path.
type Location = port.Location

// SDK errors may embed request URLs and provider response bodies. Only the
// protocol status and a bounded code are safe to surface to operators.
type OperationError struct {
	Status int
	Code   string
}

func (e OperationError) Error() string {
	return fmt.Sprintf("storage operation unavailable (status=%d code=%s)", e.Status, e.Code)
}
func (e OperationError) Unwrap() error { return ErrUnavailable }

func receipt(data []byte) Receipt {
	sum := sha256.Sum256(data)
	return Receipt{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))}
}

type Remote = port.Remote

// WriteGuard rechecks a caller's current authorization immediately before PUT,
// after provider preflight. It must release its database locks before returning.
type WriteGuard = port.WriteGuard

func allowWrite(ctx context.Context, guards []WriteGuard) error {
	if len(guards) > 1 {
		return ErrConfig
	}
	if err := ctx.Err(); err != nil {
		return ErrUnavailable
	}
	if len(guards) == 1 {
		if guards[0] == nil {
			return ErrConfig
		}
		if err := guards[0](ctx); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return ErrUnavailable
	}
	return nil
}

type remoteBase struct {
	bucket, prefix string
	writes         bool
	location       Location
}

func (b remoteBase) Location(key string) (Location, error) {
	object, err := b.key(key)
	if err != nil {
		return Location{}, err
	}
	location := b.location
	location.Key = object
	return location, nil
}

func (b remoteBase) key(key string) (string, error) {
	if !keyPattern.MatchString(key) {
		return "", ErrConfig
	}
	return b.prefix + key, nil
}
func bounded(reader io.ReadCloser) ([]byte, Receipt, error) {
	defer reader.Close()
	raw, e := io.ReadAll(io.LimitReader(reader, MaxBytes+1))
	if e != nil {
		return nil, Receipt{}, ErrUnavailable
	}
	if int64(len(raw)) > MaxBytes {
		return nil, Receipt{}, ErrIntegrity
	}
	return raw, receipt(raw), nil
}
func NewRemote(cfg Backend, getenv func(string) string, prefix string, httpClient *http.Client) (Remote, error) {
	if cfg.validate() != nil || !validatePrefix(prefix) || getenv == nil {
		return nil, ErrConfig
	}
	id, secret := getenv(cfg.Credentials.IDEnv), getenv(cfg.Credentials.SecretEnv)
	if id == "" || secret == "" {
		return nil, ErrConfig
	}
	client := safeHTTP(httpClient)
	base := remoteBase{bucket: cfg.Bucket, prefix: prefix, writes: cfg.Provider == "cloudflare_r2" || cfg.Provider == "aws_s3" || cfg.OSSWriteMode == "cloud_test"}
	provider := "s3"
	if cfg.Provider == "cloudflare_r2" {
		provider = "r2"
	}
	if cfg.Provider == "aliyun_oss" {
		provider = "oss"
	}
	base.location = Location{Provider: provider, BackendID: cfg.ID, Bucket: cfg.Bucket, Region: cfg.Region}
	if cfg.Provider == "aliyun_oss" {
		sdk := oss.LoadDefaultConfig().WithRegion(cfg.Region).WithEndpoint(cfg.Endpoint).WithCredentialsProvider(osscredentials.NewStaticCredentialsProvider(id, secret)).WithHttpClient(client).WithRetryMaxAttempts(1)
		return &ossRemote{remoteBase: base, client: oss.NewClient(sdk), region: cfg.Region}, nil
	}
	region := cfg.Region
	providerName := "s3"
	if cfg.Provider == "cloudflare_r2" {
		region, providerName = "auto", "r2"
	}
	sdk := s3.New(s3.Options{Region: region, BaseEndpoint: aws.String(cfg.Endpoint), UsePathStyle: cfg.PathStyle || cfg.Provider == "cloudflare_r2", Credentials: credentials.NewStaticCredentialsProvider(id, secret, ""), HTTPClient: client, RetryMaxAttempts: 1, RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired, ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired})
	return &r2Remote{remoteBase: base, client: sdk, provider: providerName}, nil
}
func safeError(err error) error {
	if err == nil {
		return nil
	}
	var oe *oss.ServiceError
	if errors.As(err, &oe) {
		if oe.StatusCode == 409 || oe.StatusCode == 412 {
			return ErrExists
		}
		code := "provider_error"
		if purposeCode.MatchString(oe.Code) {
			code = oe.Code
		}
		return OperationError{Status: oe.StatusCode, Code: code}
	}
	var se *smithyhttp.ResponseError
	if errors.As(err, &se) && (se.HTTPStatusCode() == 409 || se.HTTPStatusCode() == 412) {
		return ErrExists
	}
	return ErrUnavailable
}

type ossRemote struct {
	remoteBase
	client *oss.Client
	region string
}

func (s *ossRemote) Provider() string { return "oss" }
func (s *ossRemote) checkVersioning(ctx context.Context) error {
	result, e := s.client.GetBucketVersioning(ctx, &oss.GetBucketVersioningRequest{Bucket: oss.Ptr(s.bucket)})
	if e != nil {
		return safeError(e)
	}
	if result.VersionStatus != nil && *result.VersionStatus != "" {
		return ErrWriteDisabled
	}
	return nil
}
func (s *ossRemote) Probe(ctx context.Context) error {
	location, e := s.client.GetBucketLocation(ctx, &oss.GetBucketLocationRequest{Bucket: oss.Ptr(s.bucket)})
	if e != nil {
		return safeError(e)
	}
	if location.LocationConstraint == nil || *location.LocationConstraint != "oss-"+s.region {
		return ErrConfig
	}
	acl, e := s.client.GetBucketAcl(ctx, &oss.GetBucketAclRequest{Bucket: oss.Ptr(s.bucket)})
	if e != nil {
		return safeError(e)
	}
	if acl.ACL == nil || *acl.ACL != "private" {
		return ErrConfig
	}
	return s.checkVersioning(ctx)
}
func (s *ossRemote) PutNew(ctx context.Context, key string, raw []byte, guards ...WriteGuard) (Receipt, error) {
	if !s.writes {
		return Receipt{}, ErrWriteDisabled
	}
	object, e := s.key(key)
	if e != nil {
		return Receipt{}, e
	}
	if len(raw) == 0 || int64(len(raw)) > MaxBytes {
		return Receipt{}, ErrIntegrity
	}
	if e = s.checkVersioning(ctx); e != nil {
		return Receipt{}, e
	}
	if e = allowWrite(ctx, guards); e != nil {
		return Receipt{}, e
	}
	_, e = s.client.PutObject(ctx, &oss.PutObjectRequest{Bucket: oss.Ptr(s.bucket), Key: oss.Ptr(object), Body: bytes.NewReader(raw), ContentType: oss.Ptr("application/octet-stream"), ForbidOverwrite: oss.Ptr("true"), Acl: oss.ObjectACLPrivate})
	if e != nil {
		return Receipt{}, safeError(e)
	}
	return receipt(raw), nil
}
func (s *ossRemote) Get(ctx context.Context, key string) ([]byte, Receipt, error) {
	object, e := s.key(key)
	if e != nil {
		return nil, Receipt{}, e
	}
	r, e := s.client.GetObject(ctx, &oss.GetObjectRequest{Bucket: oss.Ptr(s.bucket), Key: oss.Ptr(object)})
	if e != nil {
		return nil, Receipt{}, safeError(e)
	}
	return bounded(r.Body)
}
func (s *ossRemote) Delete(ctx context.Context, key string) error {
	if !s.writes {
		return ErrWriteDisabled
	}
	object, e := s.key(key)
	if e != nil {
		return e
	}
	_, e = s.client.DeleteObject(ctx, &oss.DeleteObjectRequest{Bucket: oss.Ptr(s.bucket), Key: oss.Ptr(object)})
	return safeError(e)
}

type r2Remote struct {
	remoteBase
	client   *s3.Client
	provider string
}

func (s *r2Remote) Provider() string { return s.provider }
func (s *r2Remote) Probe(ctx context.Context) error {
	_, e := s.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(s.bucket)})
	return safeError(e)
}
func (s *r2Remote) PutNew(ctx context.Context, key string, raw []byte, guards ...WriteGuard) (Receipt, error) {
	object, e := s.key(key)
	if e != nil {
		return Receipt{}, e
	}
	if len(raw) == 0 || int64(len(raw)) > MaxBytes {
		return Receipt{}, ErrIntegrity
	}
	if e = allowWrite(ctx, guards); e != nil {
		return Receipt{}, e
	}
	_, e = s.client.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(object), Body: bytes.NewReader(raw), ContentType: aws.String("application/octet-stream"), IfNoneMatch: aws.String("*")})
	if e != nil {
		return Receipt{}, safeError(e)
	}
	return receipt(raw), nil
}
func (s *r2Remote) Get(ctx context.Context, key string) ([]byte, Receipt, error) {
	object, e := s.key(key)
	if e != nil {
		return nil, Receipt{}, e
	}
	r, e := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(object)})
	if e != nil {
		return nil, Receipt{}, safeError(e)
	}
	return bounded(r.Body)
}
func (s *r2Remote) Delete(ctx context.Context, key string) error {
	object, e := s.key(key)
	if e != nil {
		return e
	}
	_, e = s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(object)})
	return safeError(e)
}
