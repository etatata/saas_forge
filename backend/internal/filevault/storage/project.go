package storage

import (
	"net/http"
	"strings"

	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
	osscredentials "github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss/credentials"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"saasforge.local/backend/internal/filevault/port"
)

type ProjectConfig = port.ProjectConfig

type ProjectBackend struct {
	remoteBase
	s3   *s3.Client
	oss  *oss.Client
	http *http.Client
}

// NewProjectStore constructs exactly one SDK without touching its endpoint.
func NewProjectStore(c ProjectConfig, transport *http.Client) (*ProjectBackend, error) {
	if err := port.ValidateProjectTarget(c.Provider, c.Bucket, c.Region, c.Endpoint, c.Prefix, c.PathStyle); err != nil {
		return nil, err
	}
	if strings.TrimSpace(c.AccessKeyID) == "" || strings.TrimSpace(c.SecretAccessKey) == "" {
		return nil, ErrConfig
	}
	prefix := strings.TrimSuffix(c.Prefix, "/")
	if prefix != "" {
		prefix += "/"
	}
	client := safeHTTP(transport)
	// Body streaming is bounded by the caller's context, not a 30-second total upload timeout.
	client.Timeout = 0
	b := &ProjectBackend{remoteBase: remoteBase{bucket: c.Bucket, prefix: prefix, location: Location{Provider: c.Provider, Bucket: c.Bucket, Region: c.Region}}, http: client}
	if c.Provider == "oss" {
		cfg := oss.LoadDefaultConfig().WithRegion(c.Region).WithEndpoint(c.Endpoint).WithCredentialsProvider(osscredentials.NewStaticCredentialsProvider(c.AccessKeyID, c.SecretAccessKey)).WithHttpClient(client).WithAdditionalHeaders([]string{"Content-Length"}).WithRetryMaxAttempts(1)
		b.oss = oss.NewClient(cfg)
	} else {
		b.s3 = s3.New(s3.Options{Region: c.Region, BaseEndpoint: aws.String(c.Endpoint), UsePathStyle: c.PathStyle || c.Provider == "r2", Credentials: credentials.NewStaticCredentialsProvider(c.AccessKeyID, c.SecretAccessKey, ""), HTTPClient: client, RetryMaxAttempts: 1, RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired, ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired})
	}
	return b, nil
}
func (b *ProjectBackend) Provider() string { return b.location.Provider }

// Location derives the only physical key used by this project's SDK operations.
func (b *ProjectBackend) Location(key string) (port.Location, error) {
	if !port.ValidLogicalKey(key) || len(b.prefix)+len(key) > 1024 {
		return port.Location{}, ErrConfig
	}
	loc := b.location
	loc.Key = b.prefix + key
	return loc, nil
}
