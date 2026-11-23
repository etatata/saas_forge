package ai

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
)

const ReferenceBindingV1 = "reference-binding-v1"

var referenceLicenseRegion = regexp.MustCompile(`^[A-Z]{2}$`)

type ReferenceBinding struct {
	Position      int    `json:"position"`
	Kind          string `json:"kind"`
	EntityID      string `json:"entityId"`
	VersionID     string `json:"versionId"`
	FileVersionID string `json:"fileVersionId,omitempty"`
	MediaKind     string `json:"mediaKind,omitempty"`
	Role          string `json:"role"`
	Purpose       string `json:"purpose"`
	Region        string `json:"region"`
	Digest        string `json:"digest"`
}
type ReferencePolicy struct {
	Rule, ScopeDigest string
	Bindings          []ReferenceBinding
}

func ReferencePolicyDigest(p ReferencePolicy) string {
	raw, _ := json.Marshal(p)
	return RequestPromptDigest(string(raw))
}
func validReferenceBindings(items []ReferenceBinding) bool {
	if len(items) > 256 {
		return false
	}
	seen := map[string]bool{}
	versions := map[string]string{}
	for n, b := range items {
		if b.Position != n || !attemptUUID.MatchString(b.EntityID) || !attemptUUID.MatchString(b.VersionID) || b.FileVersionID != "" && !attemptUUID.MatchString(b.FileVersionID) || b.Purpose != "marketing" || !referenceLicenseRegion.MatchString(b.Region) || b.Digest == "" || !validMetadataHex(b.Digest, 64) {
			return false
		}
		if !slices.Contains([]string{"product", "store", "brand", "character", "file", "validation_artifact"}, b.Kind) || !slices.Contains([]string{"facts", "first_frame", "product_image", "store_photo", "brand_logo", "brand_light_logo", "brand_dark_logo", "character_image", "character_voice", "attachment", "last_frame"}, b.Role) {
			return false
		}
		if b.Role == "facts" {
			if b.FileVersionID != "" || b.MediaKind != "" || !slices.Contains([]string{"product", "store", "brand"}, b.Kind) {
				return false
			}
		} else if !slices.Contains([]string{"image", "audio", "video"}, b.MediaKind) {
			return false
		}
		key := b.Kind + ":" + b.EntityID
		if v, ok := versions[key]; ok && v != b.VersionID {
			return false
		}
		versions[key] = b.VersionID
		key += ":" + b.VersionID + ":" + b.Role + ":" + b.FileVersionID
		if seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}
func CanonicalReferenceBindings(items []ReferenceBinding) (string, error) {
	if items == nil {
		items = []ReferenceBinding{}
	}
	if !validReferenceBindings(items) {
		return "", requestConstraintError()
	}
	raw, _ := json.Marshal(items)
	return string(raw), nil
}
func ParseReferenceBindings(raw string) ([]ReferenceBinding, error) {
	if len(raw) > 131072 || strings.TrimSpace(raw) == "null" {
		return nil, requestConstraintError()
	}
	var items []ReferenceBinding
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&items) != nil {
		return nil, requestConstraintError()
	}
	if e := d.Decode(new(any)); e != io.EOF || !validReferenceBindings(items) {
		return nil, requestConstraintError()
	}
	return items, nil
}
func cloneReferencePolicy(p *ReferencePolicy) *ReferencePolicy {
	if p == nil {
		return nil
	}
	out := *p
	out.Bindings = slices.Clone(p.Bindings)
	return &out
}
func ValidateReferenceBindings(mode string, p ReferencePolicy, media []MediaInput) error {
	if p.Rule != ReferenceBindingV1 || p.ScopeDigest == "" || !validMetadataHex(p.ScopeDigest, 64) || !validReferenceBindings(p.Bindings) {
		return requestConstraintError()
	}
	frames := []ReferenceBinding{}
	for _, b := range p.Bindings {
		if b.Role == "facts" {
			continue
		}
		if mode != "first_frame_video" || b.Role != "first_frame" || b.MediaKind != "image" || b.Kind != "file" && b.Kind != "validation_artifact" {
			return requestConstraintError()
		}
		frames = append(frames, b)
	}
	switch mode {
	case "text_json", "text_image":
		if len(media) != 0 || len(frames) != 0 {
			return requestConstraintError()
		}
	case "first_frame_video":
		if len(frames) != 1 || len(media) != 1 {
			return requestConstraintError()
		}
		f, m := frames[0], media[0]
		if f.Kind == "file" && (f.FileVersionID == "" || f.FileVersionID != f.VersionID) || m.Kind != "image" || m.Role != "first_frame" || m.SourceVersionID != f.VersionID || m.ContentDigest != f.Digest {
			return requestConstraintError()
		}
		prefix := "data:image/png;base64,"
		if strings.HasPrefix(m.URL, "data:image/jpeg;base64,") {
			prefix = "data:image/jpeg;base64,"
		}
		if !strings.HasPrefix(m.URL, prefix) {
			return requestConstraintError()
		}
		raw, e := base64.StdEncoding.DecodeString(strings.TrimPrefix(m.URL, prefix))
		if e != nil || len(raw) > 20<<20 || len(raw) == 0 || !bytes.Equal([]byte(RequestPromptDigest(string(raw))), []byte(f.Digest)) {
			return requestConstraintError()
		}
	default:
		return requestConstraintError()
	}
	return nil
}

func ReferencePolicyFromMetadata(m AttemptMetadata) (ReferencePolicy, bool, error) {
	var p ReferencePolicy
	if m.ReferenceRule == "" && m.ReferenceScopeDigest == "" && m.ReferenceDigest == "" && m.ReferenceBindings == "" {
		return p, false, nil
	}
	if !compilationRule.MatchString(m.ReferenceRule) || m.ReferenceScopeDigest == "" || !validMetadataHex(m.ReferenceScopeDigest, 64) || m.ReferenceDigest == "" || !validMetadataHex(m.ReferenceDigest, 64) {
		return p, false, requestConstraintError()
	}
	items, e := ParseReferenceBindings(m.ReferenceBindings)
	if e != nil {
		return p, false, e
	}
	p = ReferencePolicy{Rule: m.ReferenceRule, ScopeDigest: m.ReferenceScopeDigest, Bindings: items}
	if ReferencePolicyDigest(p) != m.ReferenceDigest {
		return p, false, requestConstraintError()
	}
	return p, true, nil
}
