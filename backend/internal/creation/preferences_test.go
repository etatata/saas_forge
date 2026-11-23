package creation

import "testing"

func TestPreferenceMatrixRejectsUnsupportedCombinationAndConflict(t *testing.T) {
	if err := ValidatePreference(Preference{ContentLanguage: "en", Resolution: "1080P", Duration: 10, PromptAspect: "16:9", ExplicitAspect: "9:16"}); err == nil {
		t.Fatal("unsupported language/conflicting aspect accepted")
	}
	if err := ValidatePreference(Preference{ContentLanguage: "zh-CN", Resolution: "720P", Duration: 5, PromptAspect: "9:16", ExplicitAspect: "9:16"}); err != nil {
		t.Fatal(err)
	}
}
