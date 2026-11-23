package ai

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"
)

var ErrRequestConstraints = errors.New("request is outside verified execution constraints")

// MediaInput lives only in authorized execution memory; URLs never enter a
// constraint snapshot or safe evidence metadata.
type MediaInput struct{ Kind, Role, URL, SourceVersionID, ContentDigest string }
type RequestShape struct {
	Mode, Prompt, Resolution                 string
	Width, Height, Duration, MaxOutputTokens int
	References                               []MediaInput
	UnresolvedReferences                     bool
	Binding                                  *ReferencePolicy
}

// A resolved policy binds this exact allowed request to the original catalog
// facts. It contains safe identities/digests and numeric/enumerated values only.
type RequestConstraints struct {
	Version                                                 int
	VerificationID, SourceDigest, Model, Mode, PromptDigest string
	ReferenceDigest                                         string
	Width, Height, Duration, MaxOutputTokens                int
	Resolution                                              string
}

func RequestPromptDigest(prompt string) string {
	h := sha256.Sum256([]byte(prompt))
	return hex.EncodeToString(h[:])
}
func RequestConstraintsDigest(p RequestConstraints) string {
	raw, _ := json.Marshal(p)
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}
func requestConstraintError() error { return errors.Join(ErrInvalidConfig, ErrRequestConstraints) }
func validRequestPolicy(p RequestConstraints, model string) bool {
	if p.ReferenceDigest != "" && !validMetadataHex(p.ReferenceDigest, 64) {
		return false
	}
	if p.Version != 1 || !attemptUUID.MatchString(p.VerificationID) || !validMetadataHex(p.SourceDigest, 64) || p.SourceDigest == "" || !validMetadataHex(p.PromptDigest, 64) || p.PromptDigest == "" || p.Model != model {
		return false
	}
	switch p.Mode {
	case "text_json":
		return p.Width == 0 && p.Height == 0 && p.Duration == 0 && p.Resolution == "" && p.MaxOutputTokens >= 1 && p.MaxOutputTokens <= 16384
	case "text_image":
		return p.Width >= 1 && p.Width <= 4096 && p.Height >= 1 && p.Height <= 4096 && p.Duration == 0 && p.Resolution == "" && p.MaxOutputTokens == 0
	case "first_frame_video":
		return p.Width == 0 && p.Height == 0 && p.Duration >= 2 && p.Duration <= 15 && p.MaxOutputTokens == 0 && slices.Contains([]string{"480P", "720P", "1080P", "4K"}, p.Resolution)
	}
	return false
}
func validFirstFrame(raw string) bool {
	if !utf8.ValidString(raw) {
		return false
	}
	if strings.HasPrefix(raw, "data:") {
		for _, prefix := range []string{"data:image/png;base64,", "data:image/jpeg;base64,"} {
			if strings.HasPrefix(raw, prefix) {
				body := strings.TrimPrefix(raw, prefix)
				if len(body) < 4 || len(body) > ((20<<20)+2)/3*4 {
					return false
				}
				decoded, e := base64.StdEncoding.DecodeString(body)
				return e == nil && len(decoded) > 0 && len(decoded) <= 20<<20
			}
		}
		return false
	}
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == ""
}
func ValidateRequestShape(s RequestShape, model string, p *RequestConstraints) error {
	if !utf8.ValidString(s.Prompt) || strings.TrimSpace(s.Prompt) == "" || s.UnresolvedReferences {
		return requestConstraintError()
	}
	switch s.Mode {
	case "text_json":
		if len(s.Prompt) > 65536 || !strings.Contains(strings.ToLower(s.Prompt), "json") || s.MaxOutputTokens < 1 || s.MaxOutputTokens > 16384 || len(s.References) != 0 || s.Width != 0 || s.Height != 0 || s.Duration != 0 || s.Resolution != "" {
			return requestConstraintError()
		}
	case "text_image":
		if len(s.Prompt) > 3200 || s.Width < 1 || s.Width > 4096 || s.Height < 1 || s.Height > 4096 || len(s.References) != 0 || s.Duration != 0 || s.Resolution != "" || s.MaxOutputTokens != 0 {
			return requestConstraintError()
		}
	case "first_frame_video":
		if len(s.Prompt) > 3200 || s.Width != 0 || s.Height != 0 || s.MaxOutputTokens != 0 || s.Duration < 2 || s.Duration > 15 || !slices.Contains([]string{"480P", "720P", "1080P", "4K"}, s.Resolution) || len(s.References) != 1 {
			return requestConstraintError()
		}
		f := s.References[0]
		if f.Kind != "image" || f.Role != "first_frame" || !validFirstFrame(f.URL) {
			return requestConstraintError()
		}
	default:
		return requestConstraintError()
	}
	if p != nil {
		if p.ReferenceDigest != "" && (s.Binding == nil || ReferencePolicyDigest(*s.Binding) != p.ReferenceDigest || ValidateReferenceBindings(s.Mode, *s.Binding, s.References) != nil) {
			return requestConstraintError()
		}
		if !validRequestPolicy(*p, model) || s.Mode != p.Mode || RequestPromptDigest(s.Prompt) != p.PromptDigest || s.Width != p.Width || s.Height != p.Height || s.Duration != p.Duration || s.Resolution != p.Resolution || s.MaxOutputTokens != p.MaxOutputTokens {
			return requestConstraintError()
		}
	}
	return nil
}
