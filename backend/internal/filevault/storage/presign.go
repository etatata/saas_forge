package storage

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

var ErrInvalidPresign = errors.New("invalid presign request")

type PresignedObject struct {
	URL       string
	ExpiresAt time.Time
	Headers   map[string]string
}

type Presigner struct {
	client *s3.PresignClient
	clock  func() time.Time
	bucket string
}

func NewPresigner(cfg Backend, getenv func(string) string) (*Presigner, error) {
	if cfg.validate() != nil || getenv == nil {
		return nil, ErrConfig
	}
	id, secret := getenv(cfg.Credentials.IDEnv), getenv(cfg.Credentials.SecretEnv)
	if id == "" || secret == "" {
		return nil, ErrConfig
	}
	region := cfg.Region
	if cfg.Provider == "cloudflare_r2" {
		region = "auto"
	}
	client := s3.New(s3.Options{Region: region, BaseEndpoint: aws.String(cfg.Endpoint), UsePathStyle: cfg.PathStyle || cfg.Provider == "cloudflare_r2", Credentials: credentials.NewStaticCredentialsProvider(id, secret, "")})
	return &Presigner{client: s3.NewPresignClient(client), clock: time.Now, bucket: cfg.Bucket}, nil
}

func (p *Presigner) Put(workspace, purpose, version, digest string, size int64, lifetime time.Duration) (PresignedObject, error) {
	if p == nil || workspace == "" || purpose == "" || version == "" || len(digest) != 64 || size <= 0 || lifetime <= 0 || lifetime > 15*time.Minute {
		return PresignedObject{}, ErrInvalidPresign
	}
	return p.presign(workspace, purpose, version, digest, size, lifetime, true)
}

func (p *Presigner) Get(workspace, purpose, version, digest string, size int64, lifetime time.Duration) (PresignedObject, error) {
	if p == nil || workspace == "" || purpose == "" || version == "" || len(digest) != 64 || size < 0 || lifetime <= 0 || lifetime > 15*time.Minute {
		return PresignedObject{}, ErrInvalidPresign
	}
	return p.presign(workspace, purpose, version, digest, size, lifetime, false)
}

func (p *Presigner) presign(workspace, purpose, version, digest string, size int64, lifetime time.Duration, put bool) (PresignedObject, error) {
	when := p.clock().UTC()
	expires := when.Add(lifetime)
	key := strings.Join([]string{workspace, purpose, version}, "/")
	metadata := map[string]string{"workspace": workspace, "purpose": purpose, "version": version, "sha256": digest, "size": strconv.FormatInt(size, 10)}
	var signed *v4Presigned
	if put {
		result, err := p.client.PresignPutObject(context.Background(), &s3.PutObjectInput{Bucket: aws.String(p.bucket), Key: aws.String(key), Metadata: metadata}, func(options *s3.PresignOptions) { options.Expires = lifetime })
		if err != nil {
			return PresignedObject{}, err
		}
		signed = &v4Presigned{url: result.URL, headers: map[string]string{"x-amz-meta-workspace": workspace, "x-amz-meta-purpose": purpose, "x-amz-meta-version": version, "x-amz-meta-sha256": digest, "x-amz-meta-size": strconv.FormatInt(size, 10)}}
	} else {
		result, err := p.client.PresignGetObject(context.Background(), &s3.GetObjectInput{Bucket: aws.String(p.bucket), Key: aws.String(key)}, func(options *s3.PresignOptions) { options.Expires = lifetime })
		if err != nil {
			return PresignedObject{}, err
		}
		signed = &v4Presigned{url: result.URL, headers: map[string]string{}}
	}
	if _, err := url.Parse(signed.url); err != nil {
		return PresignedObject{}, ErrInvalidPresign
	}
	return PresignedObject{URL: signed.url, ExpiresAt: expires, Headers: signed.headers}, nil
}

type v4Presigned struct {
	url     string
	headers map[string]string
}
