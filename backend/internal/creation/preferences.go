package creation

import "errors"

type Preference struct {
	ContentLanguage, Resolution, PromptAspect, ExplicitAspect string
	Duration                                                  int
}

var ErrPreferenceConflict = errors.New("preference conflicts with explicit selection")

func ValidatePreference(p Preference) error {
	if p.ContentLanguage != "zh-CN" || p.Resolution != "720P" || p.Duration < 2 || p.Duration > 15 {
		return ErrPreferenceConflict
	}
	if p.PromptAspect != "" && p.ExplicitAspect != "" && p.PromptAspect != p.ExplicitAspect {
		return ErrPreferenceConflict
	}
	return nil
}
