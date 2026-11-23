package ai

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func requestPolicyFixture(mode, model, prompt string) *RequestConstraints {
	p := &RequestConstraints{Version: 1, VerificationID: "00000000-0000-4000-8000-000000000001", SourceDigest: strings.Repeat("a", 64), Model: model, Mode: mode, PromptDigest: RequestPromptDigest(prompt)}
	switch mode {
	case "text_json":
		p.MaxOutputTokens = 4096
	case "text_image":
		p.Width = 928
		p.Height = 1664
	case "first_frame_video":
		p.Duration = 6
		p.Resolution = "720P"
	}
	return p
}
func TestRequestConstraintsRejectUnsupportedCombinationsBeforeAnyHTTP(t *testing.T) {
	for _, kind := range []string{"image-understanding", "image-reference", "multi-image", "video-reference", "audio-reference", "tail-frame", "unknown-mode", "over-prompt", "wrong-size", "wrong-duration", "wrong-resolution", "mutated-prompt"} {
		t.Run(kind, func(t *testing.T) {
			calls := 0
			capture := func(context.Context, EvidenceDirection, EvidenceMetadata) error { return nil }
			send := func(*http.Request) (*http.Response, error) { calls++; return generationResponse(`{}`), nil }
			model, prompt := "qwen-image-2.0-2026-03-03", "synthetic white ceramic cup"
			cfg := generationConfig(model, send, capture)
			cfg.Constraints = requestPolicyFixture("text_image", model, prompt)
			image := ImageGenerationRequest{Prompt: prompt, Width: 928, Height: 1664}
			switch kind {
			case "image-understanding":
				image.InputMode = "image_understanding"
			case "image-reference":
				image.References = []MediaInput{{Kind: "image", Role: "reference", URL: "https://example.test/a.png"}}
			case "multi-image":
				image.References = []MediaInput{{Kind: "image", Role: "reference", URL: "https://example.test/a.png"}, {Kind: "image", Role: "reference", URL: "https://example.test/b.png"}}
			case "unknown-mode":
				image.InputMode = "unknown-input-mode"
			case "over-prompt":
				image.Prompt = strings.Repeat("x", 3201)
			case "wrong-size":
				image.Width = 1024
			case "mutated-prompt":
				image.Prompt += " changed"
			}
			var e error
			if kind == "video-reference" || kind == "audio-reference" || kind == "tail-frame" || kind == "wrong-duration" || kind == "wrong-resolution" {
				model = "synthetic-video-model"
				bc := BailianConfig{BaseURL: "https://ws.cn-beijing.maas.aliyuncs.com/api/v1", Model: model, APIKey: "synthetic", HTTPClient: &http.Client{Transport: roundTripFunc(send)}, Capture: capture, CaptureTimeout: time.Second, Constraints: requestPolicyFixture("first_frame_video", model, prompt)}
				v, err := NewBailianAdapter(bc)
				if err != nil {
					t.Fatal(err)
				}
				req := SubmitRequest{Prompt: prompt, MediaURL: "https://example.test/a.png", Duration: 6, Resolution: "720P"}
				switch kind {
				case "video-reference":
					req.MediaURL = ""
					req.References = []MediaInput{{Kind: "video", Role: "reference", URL: "https://example.test/a.mp4"}}
				case "audio-reference":
					req.MediaURL = ""
					req.References = []MediaInput{{Kind: "audio", Role: "reference", URL: "https://example.test/a.wav"}}
				case "tail-frame":
					req.MediaURL = ""
					req.References = []MediaInput{{Kind: "image", Role: "last_frame", URL: "https://example.test/b.png"}}
				case "wrong-duration":
					req.Duration = 7
				case "wrong-resolution":
					req.Resolution = "1080P"
				}
				_, e = v.Submit(context.Background(), req)
			} else {
				a, err := NewBailianGenerationAdapter(cfg)
				if err != nil {
					t.Fatal(err)
				}
				_, e = a.GenerateImage(context.Background(), image)
			}
			if e == nil || calls != 0 {
				t.Fatal("unsupported input was sent", kind, e, calls)
			}
		})
	}
}
func TestRequestConstraintsAcceptExactTextAndSingleFirstFrameShapes(t *testing.T) {
	for _, mode := range []string{"text_json", "text_image", "first_frame_video"} {
		prompt := "synthetic JSON white cup"
		model := "synthetic-model"
		p := requestPolicyFixture(mode, model, prompt)
		s := RequestShape{Mode: mode, Prompt: prompt}
		switch mode {
		case "text_json":
			s.MaxOutputTokens = 4096
			p.Width = 0
			p.Height = 0
			p.Duration = 0
			p.Resolution = ""
		case "text_image":
			s.Width = 928
			s.Height = 1664
			p.Duration = 0
			p.Resolution = ""
			p.MaxOutputTokens = 0
		case "first_frame_video":
			s.Duration = 6
			s.Resolution = "720P"
			s.References = []MediaInput{{Kind: "image", Role: "first_frame", URL: "https://example.test/a.png"}}
			p.Width = 0
			p.Height = 0
			p.MaxOutputTokens = 0
		}
		if e := ValidateRequestShape(s, model, p); e != nil {
			t.Fatal(mode, e)
		}
		s.UnresolvedReferences = true
		if e := ValidateRequestShape(s, model, p); !errors.Is(e, ErrRequestConstraints) {
			t.Fatal("unresolved sources ignored", e)
		}
	}
}
