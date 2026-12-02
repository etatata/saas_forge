# Proposal

## Why

SaaSForge 当前支持 `zh-CN` 与 `en-US`，但所有无 locale 入口、非法 locale 回退、用户端认证回跳和 Admin 根入口仍以中文为默认语言。产品希望英文成为默认入口语言，同时保留用户显式访问中文路径的能力，并让路由、消息加载、公开站点读取和认证回跳使用同一默认值。

## What Changes

- 将用户端和 Admin 的无 locale 默认入口统一切换到 `en-US`。
- 将 next-intl routing、请求消息加载、通用 locale 解析、文档 `lang` 和非法 locale 回退统一使用英文默认值。
- 将用户端认证、会话边界、旧入口兼容跳转和 Admin 旧路径兼容跳转的默认目标切换到英文路径。
- 将公开站点设计配置和 `site-design` 读取端点在省略 locale 时的默认值切换到 `en-US`。
- 建立单一默认 locale 配置来源，避免 `zh-CN` fallback 分散在多个 Web 辅助函数中。
- 保留 `/zh-CN/**` 和 `/en-US/**` 的显式语言语义、locale 切换、Host 边界、认证参数和安全 `returnTo` 规则。
- 更新 OpenAPI 源契约、生成文件、路由测试、认证回跳测试、Admin 入口测试和真实浏览器验收。

## Capabilities

### New Capabilities

- `internationalization/default-locale`: 统一用户端、Admin 和公开站点无 locale 入口的默认语言、回退和认证跳转行为。

### Modified Capabilities

- 无。当前仓库没有已同步到 `openspec/specs/` 的主规范文件，本变更建立独立的默认语言能力规范。

## Impact

- 影响 `apps/web/i18n/**`、`apps/web/lib/i18n.ts`、`apps/web/lib/locale-auth.ts`、`apps/web/lib/admin-locale.ts`、`apps/web/lib/surface.ts`、`apps/web/lib/site-config.ts`、`apps/web/lib/site-design.ts` 和认证边界。
- 影响 `packages/api-client` 的用户会话、Admin 会话和站点设计默认参数。
- 影响 `backend/internal/httpapi/user` 的公开站点设计默认 locale，以及 OpenAPI 源契约和生成文件。
- 不修改用户 profile 的 `uiLocale` 约束，不迁移历史 profile，不改变邮件通知默认语言，不启用浏览器 `Accept-Language` 自动检测。
