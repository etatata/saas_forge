package ai

import (
	"context"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestReferenceBindingPinsExactBytesAndSafeSourceAndRejectsRetargeting(t *testing.T) {
	raw := []byte("synthetic exact image bytes")
	source := ReferenceBinding{Position: 0, Kind: "file", EntityID: "00000000-0000-4000-8000-000000000001", VersionID: "00000000-0000-4000-8000-000000000002", FileVersionID: "00000000-0000-4000-8000-000000000002", MediaKind: "image", Role: "first_frame", Purpose: "marketing", Region: "CN", Digest: RequestPromptDigest(string(raw))}
	p := ReferencePolicy{Rule: ReferenceBindingV1, ScopeDigest: strings.Repeat("a", 64), Bindings: []ReferenceBinding{source}}
	media := MediaInput{Kind: "image", Role: "first_frame", URL: "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw), SourceVersionID: source.VersionID, ContentDigest: source.Digest}
	if e := ValidateReferenceBindings("first_frame_video", p, []MediaInput{media}); e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*MediaInput){func(x *MediaInput) { x.SourceVersionID = "00000000-0000-4000-8000-000000000003" }, func(x *MediaInput) {
		x.URL = "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("changed"))
	}, func(x *MediaInput) { x.URL = "https://example.test/unverified.png" }, func(x *MediaInput) { x.Role = "last_frame" }} {
		bad := media
		mutate(&bad)
		if e := ValidateReferenceBindings("first_frame_video", p, []MediaInput{bad}); e == nil {
			t.Fatal("retargeted reference accepted")
		}
	}
	text, e := CanonicalReferenceBindings(p.Bindings)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(text, "synthetic") || strings.Contains(text, "data:") || strings.Contains(text, "example.test") {
		t.Fatal("private media entered safe provenance")
	}
	if _, e = ParseReferenceBindings(strings.Replace(text, `"role":"first_frame"`, `"role":"first_frame","url":"https://secret.test"`, 1)); e == nil {
		t.Fatal("unknown private field accepted")
	}
}

func TestReferenceBindingRejectsChangedVersionBytesOrSlotBeforeHTTP(t *testing.T) {
	for _, kind := range []string{"version", "bytes", "slot", "unbound-url"} {
		t.Run(kind, func(t *testing.T) {
			raw := []byte("synthetic source bytes")
			b := ReferenceBinding{Position: 0, Kind: "file", EntityID: "00000000-0000-4000-8000-000000000001", VersionID: "00000000-0000-4000-8000-000000000002", FileVersionID: "00000000-0000-4000-8000-000000000002", Digest: RequestPromptDigest(string(raw)), MediaKind: "image", Role: "first_frame", Purpose: "marketing", Region: "CN"}
			policy := ReferencePolicy{Rule: ReferenceBindingV1, ScopeDigest: strings.Repeat("a", 64), Bindings: []ReferenceBinding{b}}
			model, prompt := "synthetic-video-model", "synthetic cup motion"
			constraints := requestPolicyFixture("first_frame_video", model, prompt)
			constraints.ReferenceDigest = ReferencePolicyDigest(policy)
			calls := 0
			a, e := NewBailianAdapter(BailianConfig{BaseURL: "https://fixture.cn-beijing.maas.aliyuncs.com/api/v1", APIKey: "synthetic", Model: model, Constraints: constraints, References: &policy, Capture: func(context.Context, EvidenceDirection, EvidenceMetadata) error { return nil }, CaptureTimeout: time.Second, HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { calls++; return generationResponse(`{}`), nil })}})
			if e != nil {
				t.Fatal(e)
			}
			media := MediaInput{Kind: "image", Role: "first_frame", URL: "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw), SourceVersionID: b.VersionID, ContentDigest: b.Digest}
			switch kind {
			case "version":
				media.SourceVersionID = b.EntityID
			case "bytes":
				media.URL = "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("changed"))
			case "slot":
				media.Role = "last_frame"
			case "unbound-url":
				media.URL = "https://example.test/changed.png"
			}
			if _, e = a.Submit(context.Background(), SubmitRequest{Prompt: prompt, Duration: 6, Resolution: "720P", References: []MediaInput{media}}); e == nil || calls != 0 {
				t.Fatal("unbound media sent", e, calls)
			}
		})
	}
}
