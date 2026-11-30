package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"saasforge.local/backend/internal/filevault/port"
	"strings"
	"testing"
	"time"
)

func TestProjectSDKProtocol(t *testing.T) {
	for _, provider := range []string{"s3", "r2", "oss"} {
		t.Run(provider, func(t *testing.T) {
			key := "workspaces/abc/uploads/version1"
			var content []byte
			var completed bool
			client := &http.Client{Transport: wireFunc(func(r *http.Request) (*http.Response, error) {
				status, body := 200, ""
				q := r.URL.Query()
				headers := http.Header{}
				if q.Has("versioning") {
					body = "<VersioningConfiguration/>"
				} else {
					if !strings.HasSuffix(r.URL.Path, "/new/"+key) {
						t.Fatalf("wrong object path %q", r.URL.Path)
					}
					switch {
					case r.Header.Get("Authorization") == "":
						status = 403
					case r.Method == "PUT":
						if r.Header.Get("If-None-Match") != "*" && r.Header.Get("x-oss-forbid-overwrite") != "true" {
							t.Error("missing immutable create condition")
						}
						if content != nil {
							status = 412
							body = "<Error><Code>PreconditionFailed</Code></Error>"
						} else {
							content, _ = io.ReadAll(r.Body)
						}
					case r.Method == "GET":
						if content == nil {
							status = 404
							body = "<Error><Code>NoSuchKey</Code></Error>"
						} else {
							body = string(content)
						}
					case r.Method == "POST" && q.Has("uploads"):
						body = "<InitiateMultipartUploadResult><UploadId>upload-1</UploadId></InitiateMultipartUploadResult>"
					case r.Method == "POST" && q.Get("uploadId") == "upload-1":
						if r.Header.Get("If-None-Match") != "*" && r.Header.Get("x-oss-forbid-overwrite") != "true" {
							t.Error("missing immutable completion condition")
						}
						raw, _ := io.ReadAll(r.Body)
						if !strings.Contains(string(raw), "part-etag") {
							t.Error("missing completed part")
						}
						completed = true
						body = "<CompleteMultipartUploadResult><ETag>finished</ETag></CompleteMultipartUploadResult>"
					case r.Method == "DELETE":
						if q.Get("uploadId") == "" {
							content = nil
						}
						status = 204
					default:
						t.Errorf("unexpected SDK operation %s", r.Method)
					}
				}
				return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			})}
			b, e := NewProjectStore(projectConfig(provider), client)
			if e != nil {
				t.Fatal(e)
			}
			var storage port.ProjectStore = b
			ctx := context.Background()
			if e = storage.Create(ctx, key, bytes.NewReader([]byte("abc")), 3, "text/plain"); e != nil {
				t.Fatal(e)
			}
			if e = storage.Create(ctx, key, bytes.NewReader([]byte("DEF")), 3, "text/plain"); !errors.Is(e, port.ErrExists) {
				t.Fatal("repeat create", e)
			}
			reader, e := storage.Open(ctx, key)
			if e != nil {
				t.Fatal(e)
			}
			data, e := io.ReadAll(reader)
			reader.Close()
			if e != nil || string(data) != "abc" {
				t.Fatal("wrong bytes", e)
			}
			if e = storage.AnonymousRead(ctx, key); !errors.Is(e, port.ErrDenied) {
				t.Fatal("anonymous response", e)
			}
			signed, e := storage.SignPut(ctx, key, "text/plain", 3, time.Minute)
			if e != nil {
				t.Fatal(e)
			}
			granted := http.Header{}
			for k, v := range signed.Headers {
				granted.Set(k, v)
			}
			if granted.Get("Content-Length") != "3" || granted.Get("Content-Type") != "text/plain" || granted.Get("If-None-Match") != "*" && granted.Get("x-oss-forbid-overwrite") != "true" {
				t.Errorf("PUT signer omitted constraints: %v", granted)
			}
			u, _ := url.Parse(signed.URL)
			if !strings.HasSuffix(u.Path, "/new/"+key) || signed.ExpiresAt.Before(time.Now().Add(55*time.Second)) {
				t.Fatal("wrong PUT expiry or key")
			}
			if provider == "oss" {
				if u.Query().Get("x-oss-signature") == "" {
					t.Fatal("not an OSS signature")
				}
			} else if u.Query().Get("X-Amz-Signature") == "" {
				t.Fatal("not an AWS signature")
			}
			if _, e = storage.SignGet(ctx, key, 16*time.Minute); e == nil {
				t.Fatal("long grant accepted")
			}
			if _, e = storage.SignGet(ctx, key, time.Minute); e != nil {
				t.Fatal(e)
			}
			download, e := storage.SignDownload(ctx, key, "中文 \"report\".pdf", time.Minute)
			if e != nil {
				t.Fatal(e)
			}
			signedURL, _ := url.Parse(download.URL)
			disp, p, err := mime.ParseMediaType(signedURL.Query().Get("response-content-disposition"))
			if err != nil || disp != "attachment" || p["filename"] != "中文 \"report\".pdf" {
				t.Fatalf("download disposition invalid for %s", provider)
			}
			preview, e := storage.SignGet(ctx, key, time.Minute)
			if e != nil {
				t.Fatal(e)
			}
			previewURL, _ := url.Parse(preview.URL)
			if previewURL.Query().Has("response-content-disposition") {
				t.Fatal("preview forces download")
			}
			id, e := storage.BeginMultipart(ctx, key, "video/mp4")
			if e != nil || id != "upload-1" {
				t.Fatal(id, e)
			}
			part, e := storage.SignPart(ctx, key, id, 2, 8, time.Minute)
			if e != nil {
				t.Fatal(e)
			}
			length := http.Header{}
			for k, v := range part.Headers {
				length.Set(k, v)
			}
			if length.Get("Content-Length") != "8" {
				t.Errorf("part grant missing length: %v", length)
			}
			u, _ = url.Parse(part.URL)
			if u.Query().Get("partNumber") != "2" || u.Query().Get("uploadId") != id {
				t.Fatal("wrong signed multipart")
			}
			if e = storage.CompleteMultipart(ctx, key, id, []port.CompletedPart{{Number: 1, ETag: "part-etag"}}); e != nil || !completed {
				t.Fatal("completion", e)
			}
			if e = storage.AbortMultipart(ctx, key, id); e != nil {
				t.Fatal(e)
			}
			if e = storage.Delete(ctx, key); e != nil {
				t.Fatal(e)
			}
			if _, e = storage.Open(ctx, key); !errors.Is(e, port.ErrMissing) {
				t.Fatal("missing response", e)
			}
		})
	}
}
