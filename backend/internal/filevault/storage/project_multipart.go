package storage

import (
	"context"
	"errors"
	"strings"

	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"saasforge.local/backend/internal/filevault/port"
)

func (b *ProjectBackend) BeginMultipart(ctx context.Context, key, contentType string) (string, error) {
	l, e := b.Location(key)
	if e != nil {
		return "", e
	}
	if contentType == "" {
		return "", ErrConfig
	}
	var id *string
	if b.oss != nil {
		if e = b.checkOSSOverwrite(ctx); e != nil {
			return "", e
		}
		r, e := b.oss.InitiateMultipartUpload(ctx, &oss.InitiateMultipartUploadRequest{Bucket: &l.Bucket, Key: &l.Key, ContentType: &contentType})
		if e != nil {
			return "", projectError(e)
		}
		id = r.UploadId
	} else {
		r, e := b.s3.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: &l.Bucket, Key: &l.Key, ContentType: &contentType})
		if e != nil {
			return "", projectError(e)
		}
		id = r.UploadId
	}
	if id == nil || *id == "" {
		return "", port.ErrUnavailable
	}
	return *id, nil
}

func (b *ProjectBackend) CompleteMultipart(ctx context.Context, key, id string, parts []port.CompletedPart) error {
	l, e := b.Location(key)
	if e != nil {
		return e
	}
	if id == "" || len(parts) == 0 || len(parts) > 10000 {
		return ErrConfig
	}
	var previous int32
	for _, part := range parts {
		if part.Number <= previous || part.Number > 10000 || strings.TrimSpace(part.ETag) == "" {
			return ErrConfig
		}
		previous = part.Number
	}
	if b.oss != nil {
		if e = b.checkOSSOverwrite(ctx); e != nil {
			return e
		}
		p := make([]oss.UploadPart, len(parts))
		for i, part := range parts {
			p[i] = oss.UploadPart{PartNumber: part.Number, ETag: &part.ETag}
		}
		_, e = b.oss.CompleteMultipartUpload(ctx, &oss.CompleteMultipartUploadRequest{Bucket: &l.Bucket, Key: &l.Key, UploadId: &id, ForbidOverwrite: oss.Ptr("true"), CompleteMultipartUpload: &oss.CompleteMultipartUpload{Parts: p}})
	} else {
		p := make([]types.CompletedPart, len(parts))
		for i, part := range parts {
			p[i] = types.CompletedPart{PartNumber: &part.Number, ETag: &part.ETag}
		}
		_, e = b.s3.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{Bucket: &l.Bucket, Key: &l.Key, UploadId: &id, IfNoneMatch: aws.String("*"), MultipartUpload: &types.CompletedMultipartUpload{Parts: p}})
	}
	var serviceError interface{ ErrorCode() string }
	if errors.As(e, &serviceError) {
		switch serviceError.ErrorCode() {
		case "InvalidPart", "InvalidPartOrder", "EntityTooSmall":
			return port.ErrInvalidParts
		}
	}
	return projectError(e)
}

func (b *ProjectBackend) AbortMultipart(ctx context.Context, key, id string) error {
	l, e := b.Location(key)
	if e != nil {
		return e
	}
	if id == "" {
		return ErrConfig
	}
	if b.oss != nil {
		_, e = b.oss.AbortMultipartUpload(ctx, &oss.AbortMultipartUploadRequest{Bucket: &l.Bucket, Key: &l.Key, UploadId: &id})
	} else {
		_, e = b.s3.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{Bucket: &l.Bucket, Key: &l.Key, UploadId: &id})
	}
	return projectError(e)
}
