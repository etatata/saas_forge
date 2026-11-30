package storage

import (
	"context"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"saasforge.local/backend/internal/filevault/port"
)

func (b *ProjectBackend) grant(key string, ttl time.Duration) (port.Location, error) {
	if ttl < time.Second || ttl > 15*time.Minute {
		return port.Location{}, ErrInvalidPresign
	}
	return b.Location(key)
}

func (b *ProjectBackend) signOSS(ctx context.Context, req any, ttl time.Duration) (port.SignedRequest, error) {
	r, e := b.oss.Presign(ctx, req, oss.PresignExpires(ttl))
	if e != nil {
		return port.SignedRequest{}, projectError(e)
	}
	h := map[string]string{}
	for k, v := range r.SignedHeaders {
		if !strings.EqualFold(k, "Host") {
			h[k] = v
		}
	}
	return port.SignedRequest{URL: r.URL, Headers: h, ExpiresAt: r.Expiration}, nil
}

func s3Grant(r *v4.PresignedHTTPRequest, e error, expires time.Time) (port.SignedRequest, error) {
	if e != nil {
		return port.SignedRequest{}, projectError(e)
	}
	h := map[string]string{}
	for k, v := range r.SignedHeader {
		if !strings.EqualFold(k, "Host") {
			h[http.CanonicalHeaderKey(k)] = strings.Join(v, ",")
		}
	}
	return port.SignedRequest{URL: r.URL, Headers: h, ExpiresAt: expires}, nil
}

func s3TTL(ttl time.Duration) func(*s3.PresignOptions) {
	return func(o *s3.PresignOptions) { o.Expires = ttl }
}

func (b *ProjectBackend) SignGet(ctx context.Context, key string, ttl time.Duration) (port.SignedRequest, error) {
	return b.signGet(ctx, key, ttl, nil)
}
func (b *ProjectBackend) SignDownload(ctx context.Context, key, filename string, ttl time.Duration) (port.SignedRequest, error) {
	if strings.TrimSpace(filename) == "" {
		return port.SignedRequest{}, ErrInvalidPresign
	}
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": filename})
	return b.signGet(ctx, key, ttl, &disposition)
}
func (b *ProjectBackend) signGet(ctx context.Context, key string, ttl time.Duration, disposition *string) (port.SignedRequest, error) {
	l, e := b.grant(key, ttl)
	if e != nil {
		return port.SignedRequest{}, e
	}
	if b.oss != nil {
		return b.signOSS(ctx, &oss.GetObjectRequest{Bucket: &l.Bucket, Key: &l.Key, ResponseContentDisposition: disposition}, ttl)
	}
	expires := time.Now().Add(ttl)
	r, e := s3.NewPresignClient(b.s3).PresignGetObject(ctx, &s3.GetObjectInput{Bucket: &l.Bucket, Key: &l.Key, ResponseContentDisposition: disposition}, s3TTL(ttl))
	return s3Grant(r, e, expires)
}

func (b *ProjectBackend) SignPut(ctx context.Context, key, contentType string, size int64, ttl time.Duration) (port.SignedRequest, error) {
	l, e := b.grant(key, ttl)
	if e != nil {
		return port.SignedRequest{}, e
	}
	if size <= 0 || contentType == "" {
		return port.SignedRequest{}, ErrInvalidPresign
	}
	if b.oss != nil {
		if e = b.checkOSSOverwrite(ctx); e != nil {
			return port.SignedRequest{}, e
		}
		return b.signOSS(ctx, &oss.PutObjectRequest{Bucket: &l.Bucket, Key: &l.Key, ContentLength: &size, ContentType: &contentType, ForbidOverwrite: oss.Ptr("true"), Acl: oss.ObjectACLPrivate}, ttl)
	}
	expires := time.Now().Add(ttl)
	r, e := s3.NewPresignClient(b.s3).PresignPutObject(ctx, &s3.PutObjectInput{Bucket: &l.Bucket, Key: &l.Key, ContentLength: &size, ContentType: &contentType, IfNoneMatch: aws.String("*")}, s3TTL(ttl))
	return s3Grant(r, e, expires)
}

func (b *ProjectBackend) SignPart(ctx context.Context, key, id string, number int32, size int64, ttl time.Duration) (port.SignedRequest, error) {
	l, e := b.grant(key, ttl)
	if e != nil {
		return port.SignedRequest{}, e
	}
	if id == "" || number < 1 || number > 10000 || size <= 0 {
		return port.SignedRequest{}, ErrInvalidPresign
	}
	if b.oss != nil {
		return b.signOSS(ctx, &oss.UploadPartRequest{Bucket: &l.Bucket, Key: &l.Key, UploadId: &id, PartNumber: number, ContentLength: &size}, ttl)
	}
	expires := time.Now().Add(ttl)
	r, e := s3.NewPresignClient(b.s3).PresignUploadPart(ctx, &s3.UploadPartInput{Bucket: &l.Bucket, Key: &l.Key, UploadId: &id, PartNumber: &number, ContentLength: &size}, s3TTL(ttl))
	return s3Grant(r, e, expires)
}
