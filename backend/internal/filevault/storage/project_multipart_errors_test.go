package storage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"saasforge.local/backend/internal/filevault/port"
)

func TestProjectMultipartProviderErrors(t *testing.T) {
	for _, provider := range []string{"s3", "r2", "oss"} {
		for _, c := range []struct {
			code   string
			status int
			want   error
		}{{"InvalidPart", 400, port.ErrInvalidParts}, {"InvalidPartOrder", 400, port.ErrInvalidParts}, {"EntityTooSmall", 400, port.ErrInvalidParts}, {"ServiceUnavailable", 503, port.ErrUnavailable}, {"AccessDenied", 403, port.ErrDenied}} {
			t.Run(provider+"/"+c.code, func(t *testing.T) {
				transport := wireFunc(func(r *http.Request) (*http.Response, error) {
					status, body := c.status, "<Error><Code>"+c.code+"</Code><Message>test response</Message></Error>"
					if r.URL.Query().Has("versioning") {
						status, body = 200, "<VersioningConfiguration/>"
					}
					return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/xml"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
				})
				store, e := NewProjectStore(projectConfig(provider), &http.Client{Transport: transport})
				if e != nil {
					t.Fatal(e)
				}
				e = store.CompleteMultipart(context.Background(), "workspaces/w/file", "id", []port.CompletedPart{{Number: 1, ETag: "stale"}})
				if !errors.Is(e, c.want) {
					t.Errorf("got %v, want %v", e, c.want)
				}
			})
		}
	}
}
