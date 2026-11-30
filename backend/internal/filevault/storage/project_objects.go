package storage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"saasforge.local/backend/internal/filevault/port"
)

var _ port.ProjectStore = (*ProjectBackend)(nil)

func projectError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	var ossError *oss.ServiceError
	var s3Error *smithyhttp.ResponseError
	switch {
	case errors.As(err, &ossError):
		return projectStatus(ossError.StatusCode)
	case errors.As(err, &s3Error):
		return projectStatus(s3Error.HTTPStatusCode())
	default:
		return port.ErrUnavailable
	}
}

func projectStatus(status int) error {
	switch status {
	case 401, 403:
		return port.ErrDenied
	case 404:
		return port.ErrMissing
	case 409, 412:
		return port.ErrExists
	}
	return port.ErrUnavailable
}

func (b *ProjectBackend) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	l, e := b.Location(key)
	if e != nil {
		return nil, e
	}
	if b.oss != nil {
		r, e := b.oss.GetObject(ctx, &oss.GetObjectRequest{Bucket: &l.Bucket, Key: &l.Key})
		if e != nil {
			return nil, projectError(e)
		}
		return r.Body, nil
	}
	r, e := b.s3.GetObject(ctx, &s3.GetObjectInput{Bucket: &l.Bucket, Key: &l.Key})
	if e != nil {
		return nil, projectError(e)
	}
	return r.Body, nil
}

// OSS ignores forbid-overwrite on a versioned bucket; refuse writes and new grants there.
func (b *ProjectBackend) checkOSSOverwrite(ctx context.Context) error {
	if b.oss == nil {
		return nil
	}
	r, e := b.oss.GetBucketVersioning(ctx, &oss.GetBucketVersioningRequest{Bucket: &b.bucket})
	if e != nil {
		return projectError(e)
	}
	if r.VersionStatus != nil && *r.VersionStatus != "" {
		return ErrWriteDisabled
	}
	return nil
}

func (b *ProjectBackend) Create(ctx context.Context, key string, reader io.ReadSeeker, size int64, contentType string) error {
	l, e := b.Location(key)
	if e != nil {
		return e
	}
	if reader == nil || size < 0 || contentType == "" {
		return ErrConfig
	}
	if b.oss != nil {
		if e = b.checkOSSOverwrite(ctx); e != nil {
			return e
		}
		_, e = b.oss.PutObject(ctx, &oss.PutObjectRequest{Bucket: &l.Bucket, Key: &l.Key, Body: reader, ContentLength: &size, ContentType: &contentType, ForbidOverwrite: oss.Ptr("true"), Acl: oss.ObjectACLPrivate})
	} else {
		_, e = b.s3.PutObject(ctx, &s3.PutObjectInput{Bucket: &l.Bucket, Key: &l.Key, Body: reader, ContentLength: &size, ContentType: &contentType, IfNoneMatch: aws.String("*")})
	}
	return projectError(e)
}

func (b *ProjectBackend) Delete(ctx context.Context, key string) error {
	l, e := b.Location(key)
	if e != nil {
		return e
	}
	if b.oss != nil {
		_, e = b.oss.DeleteObject(ctx, &oss.DeleteObjectRequest{Bucket: &l.Bucket, Key: &l.Key})
	} else {
		_, e = b.s3.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &l.Bucket, Key: &l.Key})
	}
	return projectError(e)
}

func (b *ProjectBackend) AnonymousRead(ctx context.Context, key string) error {
	signed, e := b.SignGet(ctx, key, time.Minute)
	if e != nil {
		return e
	}
	u, e := url.Parse(signed.URL)
	if e != nil {
		return ErrConfig
	}
	u.RawQuery = ""
	r, e := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if e != nil {
		return ErrConfig
	}
	r.Header.Set("Range", "bytes=0-0")
	resp, e := b.http.Do(r)
	if e != nil {
		return port.ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return projectStatus(resp.StatusCode)
}
