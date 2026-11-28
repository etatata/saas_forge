package notification

import "strings"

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
	"workspace_invitation": {
		"zh-CN": {Subject: "你收到 SaaSForge 工作空间邀请", Body: "请打开邀请页面并使用下方邀请凭证完成加入。"},
		"en-US": {Subject: "You are invited to a SaaSForge workspace", Body: "Open the invitation page and use the credential below to join."},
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

func RenderMessage(message Message) (Template, bool) {
	template, ok := Render(message.Kind, message.Locale)
	if !ok {
		return Template{}, false
	}
	if joinURL := strings.TrimSpace(message.Payload["joinURL"]); joinURL != "" {
		template.Body += "\n\nInvitation link: " + joinURL
	} else if token := strings.TrimSpace(message.Payload["token"]); token != "" {
		template.Body += "\n\nInvitation credential: " + token
	}
	return template, true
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
