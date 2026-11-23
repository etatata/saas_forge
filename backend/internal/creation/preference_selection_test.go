package creation

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"dianying.local/backend/internal/catalog"
	"dianying.local/backend/internal/kernel"
)

func preferenceSupportFixture() catalog.PreferenceSupport {
	c := catalog.PreferenceCombination{AspectRatio: "9:16", Duration: "6s", Resolution: "720p"}
	return catalog.PreferenceSupport{Status: "supported", SkillVersionID: "11111111-1111-4111-8111-111111111111", Digest: strings.Repeat("a", 64), Recommended: &c, Combinations: []catalog.PreferenceCombination{c}}
}

func preferenceInput(t *testing.T, prompt, raw string) InputContent {
	t.Helper()
	in := InputContent{Prompt: prompt}
	if err := json.Unmarshal([]byte(raw), &in.Preferences); err != nil {
		t.Fatal(err)
	}
	return in
}

func TestPreferenceSelectionPreservesSmartDefaultsAndRequiresExactReviewForManualChoices(t *testing.T) {
	support := preferenceSupportFixture()
	for _, raw := range []string{`{}`, `{"aspectRatio":"auto","duration":"smart_duration"}`} {
		if err := ValidatePreferenceSelection(preferenceInput(t, "生成6秒的9:16商品视频", raw), support); err != nil {
			t.Fatal("smart candidate lost valid published plan", err)
		}
	}
	in := preferenceInput(t, "合成商品", `{"aspectRatio":"9:16","duration":"6s","resolution":"720p"}`)
	if err := ValidatePreferenceSelection(in, support); !errors.Is(err, kernel.ErrInvalid) {
		t.Fatal("unreviewed manual candidate executable", err)
	}
	review, _ := json.Marshal(PreferenceReview{SupportDigest: support.Digest, Conflicts: map[string]PreferenceConflictChoice{}})
	in.Preferences["_review"] = review
	if err := ValidatePreferenceSelection(in, support); err != nil {
		t.Fatal("reviewed exact plan refused", err)
	}
	support.Digest = strings.Repeat("b", 64)
	if err := ValidatePreferenceSelection(in, support); !errors.Is(err, kernel.ErrConflict) {
		t.Fatal("new support reused old review", err)
	}
}

func TestPreferenceSelectionKeepsOpaqueLegacyMetadataOutsideSpecificationRules(t *testing.T) {
	in := preferenceInput(t, "合成商品", `{"aspectRatio":"auto","legacyNote":{"keep":"private candidate"}}`)
	before, _ := json.Marshal(in.Preferences)
	if err := ValidatePreferenceSelection(in, preferenceSupportFixture()); err != nil {
		t.Fatal("legacy metadata treated as a new execution specification", err)
	}
	after, _ := json.Marshal(in.Preferences)
	if string(before) != string(after) {
		t.Fatal("validation rewrote private candidates")
	}
}

func TestPreferenceSelectionRejectsUnsupportedDescribedAndExplicitValuesEvenWithAcknowledgement(t *testing.T) {
	support := preferenceSupportFixture()
	for _, tc := range []struct{ prompt, raw string }{
		{"生成16:9商品视频", `{}`},
		{"生成10秒商品视频", `{}`},
		{"生成1080p商品视频", `{}`},
		{"合成商品", `{"resolution":"1080p"}`},
		{"合成商品", `{"duration":"5s"}`},
		{"合成商品", `{"aspectRatio":"16:9"}`},
		{"合成商品", `{"resolution":720}`},
	} {
		in := preferenceInput(t, tc.prompt, tc.raw)
		in.Preferences["_review"] = json.RawMessage(`{"supportDigest":"` + support.Digest + `","conflicts":{"resolution":{"described":"720p","selected":"1080p"}}}`)
		if err := ValidatePreferenceSelection(in, support); err == nil {
			t.Fatal("acknowledgement bypassed hard support", tc, err)
		}
	}
}

func TestPreferenceSelectionOnlyResolvesConflictsBetweenTwoSupportedCombinations(t *testing.T) {
	support := preferenceSupportFixture()
	support.Combinations = append(support.Combinations, catalog.PreferenceCombination{AspectRatio: "16:9", Duration: "6s", Resolution: "720p"})
	in := preferenceInput(t, "生成16:9商品视频", `{"aspectRatio":"9:16"}`)
	in.Preferences["_review"] = json.RawMessage(`{"supportDigest":"` + support.Digest + `","conflicts":{}}`)
	if err := ValidatePreferenceSelection(in, support); err == nil {
		t.Fatal("unresolved conflict quoted")
	}
	in.Preferences["_review"] = json.RawMessage(`{"supportDigest":"` + support.Digest + `","conflicts":{"aspectRatio":{"described":"16:9","selected":"9:16"}}}`)
	if err := ValidatePreferenceSelection(in, support); err != nil {
		t.Fatal("explicit supported choice refused", err)
	}
	in.Prompt = "生成1:1商品视频"
	if err := ValidatePreferenceSelection(in, support); err == nil {
		t.Fatal("changed description reused old conflict resolution")
	}
	support.Status = "unknown"
	if err := ValidatePreferenceSelection(in, support); !errors.Is(err, ErrUnavailable) {
		t.Fatal("unknown support quoted", err)
	}
}
