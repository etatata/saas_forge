# Proposal

## Why

后台国际化复验在真实 Admin API 上收到 404。现有 OpenAPI 定义了后台认证的十个端点，生产装配缺少 HTTP 适配器和持久化后台身份服务。此变更落实已获批准的前置工作，使两种语言的页面可使用真实后台会话验收。

## What Changes

- 在 Admin API 上接入现有认证契约、后台会话、MFA、邮件挑战和 step-up。
- 管理员高危操作重新验证仅接收 6 位 MFA 验证码，管理员登录、激活和修改密码继续使用密码与 MFA。
- 在当前 PostgreSQL 基线保存后台身份数据，复用 identity 的认证、审计和单次消费规则。
- 为本地和部署环境说明密钥与来源配置，在隔离数据库上从浏览器走通实际登录。
- 用户端认证、已有公开路由和供应商业务不在本次改动范围内。

## Capabilities

- `identity/admin-runtime` 将既有后台认证契约接入可运行的 Admin 服务。

## Impact

涉及 identity、Admin HTTP adapter、运行时装配、数据库迁移、开发指南和后台浏览器验收。
