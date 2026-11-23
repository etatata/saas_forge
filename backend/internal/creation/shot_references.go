package creation

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"dianying.local/backend/internal/kernel"
)

const ReferenceCompilerV1 = "reference-binding-v1"

var ErrReferenceUnsupported = errors.New("reference mode unsupported")
var ErrReferenceAmbiguous = errors.New("reference identity ambiguous")

// Text and names stay in authorized memory. Safe provenance is derived from
// exact entity/version identities, never by searching names in ordinary prose.
type ReferenceSource struct {
	Kind, ID, VersionID, Revision, Name, Text               string
	FileVersionID, Digest, MediaKind, Role, Purpose, Region string
}
type ReferenceScope struct {
	RuleVersion, WorkspaceID, ProjectID, RequestID, ProjectRevision                       string
	DocumentDigest, CompilationRule, CompilationDigest, ConstraintDigest, ExecutionDigest string
	Region, Stage, ShotID                                                                 string
}
type ReferencePlan struct {
	RuleVersion, ScopeDigest, Digest, Legend string
	Sources                                  []ReferenceSource
}

func ReferenceRuleAvailable(rule string) bool { return rule == ReferenceCompilerV1 }
func referenceHash(value string) bool {
	return len(value) == 64 && strings.Trim(value, "0123456789abcdef") == "" && value != strings.Repeat("0", 64)
}
func CompileReferences(scope ReferenceScope, sources []ReferenceSource) (ReferencePlan, error) {
	var out ReferencePlan
	if !ReferenceRuleAvailable(scope.RuleVersion) {
		return out, ErrShotRuleUnavailable
	}
	if !validOutcomeIDs(scope.WorkspaceID, scope.ProjectID, scope.RequestID) || !ValidLicenseRegion(scope.Region) || !ShotRuleAvailable(scope.CompilationRule) {
		return out, kernel.ErrInvalid
	}
	rev, e := strconv.ParseInt(scope.ProjectRevision, 10, 64)
	if e != nil || rev < 0 || strconv.FormatInt(rev, 10) != scope.ProjectRevision {
		return out, kernel.ErrInvalid
	}
	for _, h := range []string{scope.DocumentDigest, scope.CompilationDigest, scope.ConstraintDigest, scope.ExecutionDigest} {
		if !referenceHash(h) {
			return out, kernel.ErrInvalid
		}
	}
	if len(sources) > 256 {
		return out, kernel.ErrInvalid
	}
	out = ReferencePlan{RuleVersion: scope.RuleVersion, ScopeDigest: shotDigest(scope), Sources: slices.Clone(sources)}
	slices.SortFunc(out.Sources, func(a, b ReferenceSource) int {
		return strings.Compare(a.Kind+":"+a.ID+":"+a.VersionID+":"+a.Role+":"+a.FileVersionID, b.Kind+":"+b.ID+":"+b.VersionID+":"+b.Role+":"+b.FileVersionID)
	})
	versions, seen := map[string]string{}, map[string]bool{}
	facts := []struct{ ID, Name, Text string }{}
	frames := 0
	for _, s := range out.Sources {
		if !validOutcomeIDs(s.ID, s.VersionID) || s.Purpose != "marketing" || s.Region != scope.Region || !utf8.ValidString(s.Name+s.Text) || len(s.Name) > 1024 || len(s.Text) > 32768 || containsInputControl(s.Name) || containsInputControl(s.Text) {
			return ReferencePlan{}, kernel.ErrInvalid
		}
		key := s.Kind + ":" + s.ID
		if previous, ok := versions[key]; ok && previous != s.VersionID {
			return ReferencePlan{}, ErrReferenceAmbiguous
		}
		versions[key] = s.VersionID
		identity := key + ":" + s.VersionID + ":" + s.Role + ":" + s.FileVersionID
		if seen[identity] {
			return ReferencePlan{}, ErrReferenceAmbiguous
		}
		seen[identity] = true
		switch s.Kind {
		case "product", "store", "brand", "character", "file", "validation_artifact":
		default:
			return ReferencePlan{}, kernel.ErrInvalid
		}
		if s.Role == "facts" {
			if s.Kind != "product" && s.Kind != "store" && s.Kind != "brand" {
				return ReferencePlan{}, ErrReferenceUnsupported
			}
			if s.MediaKind != "" || s.FileVersionID != "" || strings.TrimSpace(s.Name) == "" || !json.Valid([]byte(s.Text)) {
				return ReferencePlan{}, kernel.ErrInvalid
			}
			facts = append(facts, struct{ ID, Name, Text string }{s.ID, s.Name, s.Text})
		} else {
			if !referenceHash(s.Digest) || s.FileVersionID != "" && !validOutcomeIDs(s.FileVersionID) {
				return ReferencePlan{}, kernel.ErrInvalid
			}
			if scope.Stage != "video" || s.Role != "first_frame" || s.MediaKind != "image" || s.Kind != "file" && s.Kind != "validation_artifact" || s.Kind == "file" && s.FileVersionID != s.VersionID {
				return ReferencePlan{}, ErrReferenceUnsupported
			}
			frames++
		}
	}
	switch scope.Stage {
	case "script", "keyframe":
		if frames != 0 {
			return ReferencePlan{}, ErrReferenceUnsupported
		}
	case "video":
		if frames != 1 {
			return ReferencePlan{}, ErrReferenceUnsupported
		}
	default:
		return ReferencePlan{}, ErrReferenceUnsupported
	}
	if len(facts) > 0 {
		raw, _ := json.Marshal(facts)
		out.Legend = string(raw)
	}
	out.Digest = shotDigest(struct {
		Rule, Scope string
		Sources     []ReferenceSource
	}{out.RuleVersion, out.ScopeDigest, out.Sources})
	return out, nil
}

// Always assemble from the original body. No marker/name stripping or global
// replacement is used; generated material has a distinct, owned segment.
func AppendReferenceFacts(original string, plan ReferencePlan) (string, error) {
	if !ReferenceRuleAvailable(plan.RuleVersion) || !referenceHash(plan.Digest) || !utf8.ValidString(original) {
		return "", kernel.ErrInvalid
	}
	if plan.Legend == "" {
		return original, nil
	}
	return original + "\n已采纳的精确资料事实（按实体ID对应，不表示模型已看图）：" + plan.Legend, nil
}
