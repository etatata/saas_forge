package i18n

const Default = "zh-CN"

var Supported = map[string]struct{}{"zh-CN": {}, "en-US": {}}

func Resolve(locale string) string {
	if _, ok := Supported[locale]; ok {
		return locale
	}
	return Default
}
