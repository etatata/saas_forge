package user

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

type siteDesignReaderStub struct {
	request PublicSiteDesignRequest
}

func (s *siteDesignReaderStub) ReadPublished(_ context.Context, request PublicSiteDesignRequest) (PublicSiteDesign, bool, error) {
	s.request = request
	return PublicSiteDesign{Locale: request.Locale, ThemeKey: "saasforge-default", TemplateKey: "default", Version: 1}, true, nil
}

func TestPublicSiteDesignDefaultsToEnglish(t *testing.T) {
	reader := &siteDesignReaderStub{}
	router := NewRouter(Dependencies{SiteDesign: reader})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/site-design", nil))

	if recorder.Code != http.StatusOK || reader.request.Locale != "en-US" {
		t.Fatalf("status=%d locale=%q", recorder.Code, reader.request.Locale)
	}
	var response map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["locale"] != "en-US" {
		t.Fatalf("response locale=%v", response["locale"])
	}
}

func TestPublicSiteDesignInvalidLocaleFallsBackToEnglish(t *testing.T) {
	reader := &siteDesignReaderStub{}
	router := NewRouter(Dependencies{SiteDesign: reader})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/site-design?locale=fr-FR", nil))

	if recorder.Code != http.StatusOK || reader.request.Locale != "en-US" {
		t.Fatalf("status=%d locale=%q", recorder.Code, reader.request.Locale)
	}
}

func TestPublicSiteDesignPreservesExplicitChineseLocale(t *testing.T) {
	reader := &siteDesignReaderStub{}
	router := NewRouter(Dependencies{SiteDesign: reader})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/site-design?locale=zh-CN", nil))

	if recorder.Code != http.StatusOK || reader.request.Locale != "zh-CN" {
		t.Fatalf("status=%d locale=%q", recorder.Code, reader.request.Locale)
	}
}
