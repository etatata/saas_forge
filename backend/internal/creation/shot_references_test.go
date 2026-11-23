package creation

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"dianying.local/backend/internal/kernel"
)

func referenceScopeFixture() ReferenceScope {
	return ReferenceScope{RuleVersion: ReferenceCompilerV1, WorkspaceID: kernel.NewID(), ProjectID: kernel.NewID(), RequestID: kernel.NewID(), ProjectRevision: "2", DocumentDigest: strings.Repeat("a", 64), CompilationRule: ShotCompilerV1, CompilationDigest: strings.Repeat("b", 64), ConstraintDigest: strings.Repeat("c", 64), ExecutionDigest: strings.Repeat("d", 64), Region: "CN", Stage: "script"}
}
func TestShotReferencesUseExactIdentityAndCanonicalOrderWithoutEditingBody(t *testing.T) {
	scope := referenceScopeFixture()
	a := ReferenceSource{Kind: "product", ID: kernel.NewID(), VersionID: kernel.NewID(), Revision: "1", Name: "杯", Text: `{"name":"杯","description":"白色陶瓷"}`, Role: "facts", Purpose: "marketing", Region: "CN"}
	b := a
	b.ID = kernel.NewID()
	b.VersionID = kernel.NewID()
	b.Name = "杯子"
	b.Text = `{"name":"杯子","description":"透明玻璃"}`
	first, e := CompileReferences(scope, []ReferenceSource{a, b})
	if e != nil {
		t.Fatal(e)
	}
	second, e := CompileReferences(scope, []ReferenceSource{b, a})
	if e != nil || first.Digest != second.Digest || first.Legend != second.Legend {
		t.Fatal("input order changed entity binding", e)
	}
	original := "杯子和杯，旁白保留 @Image1 与〔商品〕。"
	prompt, e := AppendReferenceFacts(original, first)
	if e != nil || !strings.HasPrefix(prompt, original+"\n") || strings.Count(prompt, original) != 1 {
		t.Fatal("ordinary text rewritten", e)
	}
	again, e := AppendReferenceFacts(original, second)
	if e != nil || again != prompt {
		t.Fatal("nondeterministic facts", e)
	}
	var legend []struct{ ID, Name, Text string }
	if e = json.Unmarshal([]byte(first.Legend), &legend); e != nil || len(legend) != 2 {
		t.Fatal(e)
	}
	for _, item := range legend {
		if item.ID == a.ID && (item.Name != "杯" || item.Text != a.Text) || item.ID == b.ID && (item.Name != "杯子" || item.Text != b.Text) {
			t.Fatal("overlapping name matched wrong entity")
		}
	}
	bad := a
	bad.VersionID = kernel.NewID()
	if _, e = CompileReferences(scope, []ReferenceSource{a, bad}); !errors.Is(e, ErrReferenceAmbiguous) {
		t.Fatal("conflicting exact version accepted", e)
	}
}
func TestShotReferencesKeepRolesAndRejectUnsupportedMediaWithoutDroppingThem(t *testing.T) {
	scope := referenceScopeFixture()
	scope.Stage = "video"
	frame := ReferenceSource{Kind: "file", ID: kernel.NewID(), VersionID: kernel.NewID(), FileVersionID: kernel.NewID(), Digest: strings.Repeat("e", 64), MediaKind: "image", Role: "first_frame", Purpose: "marketing", Region: "CN"}
	frame.FileVersionID = frame.VersionID
	p, e := CompileReferences(scope, []ReferenceSource{frame})
	if e != nil || len(p.Sources) != 1 || p.Sources[0].FileVersionID != frame.FileVersionID {
		t.Fatal(e)
	}
	for _, role := range []string{"product_image", "store_photo", "brand_logo", "character_image", "character_voice", "attachment", "last_frame"} {
		bad := frame
		bad.Role = role
		if _, e = CompileReferences(scope, []ReferenceSource{bad}); !errors.Is(e, ErrReferenceUnsupported) {
			t.Fatal(role, e)
		}
	}
	for _, stage := range []string{"script", "keyframe"} {
		scope.Stage = stage
		if _, e = CompileReferences(scope, []ReferenceSource{frame}); !errors.Is(e, ErrReferenceUnsupported) {
			t.Fatal(stage, e)
		}
	}
	scope.Stage = "video"
	other := frame
	other.ID = kernel.NewID()
	other.VersionID = kernel.NewID()
	if _, e = CompileReferences(scope, []ReferenceSource{frame, other}); !errors.Is(e, ErrReferenceUnsupported) {
		t.Fatal("multi-frame accepted", e)
	}
	frame.Region = "US"
	if _, e = CompileReferences(scope, []ReferenceSource{frame}); e == nil {
		t.Fatal("wrong region accepted")
	}
}
