package notification

type Template struct{ Subject, Body string }

var templates = map[string]map[string]Template{
	"welcome": {
		"zh-CN": {Subject: "欢迎加入 SaaSForge", Body: "你的账户已经创建成功。"},
		"en-US": {Subject: "Welcome to SaaSForge", Body: "Your account is ready."},
	},
	"magic-link": {
		"zh-CN": {Subject: "你的登录链接", Body: "请使用此链接完成登录。"},
		"en-US": {Subject: "Your sign-in link", Body: "Use this link to sign in."},
	},
}

func Render(kind, locale string) (Template, bool) {
	byLocale, ok := templates[kind]
	if !ok {
		return Template{}, false
	}
	template, ok := byLocale[locale]
	if ok {
		return template, true
	}
	template, ok = byLocale["zh-CN"]
	return template, ok
}
