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
	"receipt": {
		"zh-CN": {Subject: "SaaSForge 收据", Body: "你的支付收据已经生成。"},
		"en-US": {Subject: "Your SaaSForge receipt", Body: "Your payment receipt is ready."},
	},
	"password-reset": {
		"zh-CN": {Subject: "重置你的密码", Body: "请使用此链接重置密码。"},
		"en-US": {Subject: "Reset your password", Body: "Use this link to reset your password."},
	},
	"payment-failed": {
		"zh-CN": {Subject: "支付失败", Body: "请检查支付方式后重试。"},
		"en-US": {Subject: "Payment failed", Body: "Check your payment method and try again."},
	},
	"ai-completed": {
		"zh-CN": {Subject: "AI 任务已完成", Body: "你的 AI 任务已经完成。"},
		"en-US": {Subject: "Your AI run is complete", Body: "Your AI run has completed."},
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
