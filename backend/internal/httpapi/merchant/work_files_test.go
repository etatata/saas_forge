package merchant

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"dianying.local/backend/internal/application"
)

func TestWorkFileTransportServesExactRangeAndPurposeDisposition(t *testing.T) {
	raw := []byte("test-only verified bytes")
	for _, test := range []struct {
		use         application.WorkFilePurpose
		byteRange   string
		status      int
		disposition string
		content     []byte
	}{
		{application.WorkReviewPlayback, "bytes=2-6", 206, "inline", raw[2:7]},
		{application.WorkOriginalDownload, "", 200, `attachment; filename="work.mp4"`, raw},
		{application.WorkExport, "", 200, `attachment; filename="work.mp4"`, raw},
	} {
		req := httptest.NewRequest(http.MethodGet, "/work", nil)
		if test.byteRange != "" {
			req.Header.Set("Range", test.byteRange)
		}
		out := httptest.NewRecorder()
		serveWorkBytes(out, req, test.use, raw)
		if out.Code != test.status || !bytes.Equal(out.Body.Bytes(), test.content) ||
			out.Header().Get("Content-Type") != "video/mp4" || out.Header().Get("Content-Disposition") != test.disposition ||
			out.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("unexpected response for %s: %d %v", test.use, out.Code, out.Header())
		}
		if test.byteRange != "" && out.Header().Get("Content-Range") != "bytes 2-6/24" {
			t.Fatalf("wrong byte range: %s", out.Header().Get("Content-Range"))
		}
	}
}

func TestWorkFileTransportKeepsPrivateCachePolicyOnInvalidRange(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/work", nil)
	req.Header.Set("Range", "bytes=10-20")
	res := httptest.NewRecorder()
	serveWorkBytes(res, req, application.WorkOriginalDownload, []byte("small"))
	if res.Code != 416 || res.Header().Get("Cache-Control") != "private, no-store" || res.Header().Get("Content-Disposition") != "" {
		t.Fatalf("invalid range status or cache policy: %d %v", res.Code, res.Header())
	}
}
