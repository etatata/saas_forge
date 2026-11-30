# Proposal

## Why

SaaSForge 的后台目前只有无 locale 的 `/admin/**` 路由，认证页、导航、权限名称、错误提示和业务控制台文案全部固定为中文。后台使用独立的 Admin session 和 host，需要建立独立的 locale 路由与消息边界，使管理员能够在不改变 API、权限或会话事实的情况下使用中英文后台。

## What Changes

- 新增 `/admin/[locale]/...` 后台路由，首版支持 `zh-CN` 和 `en-US`。
- 保留 admin host、`/admin` 路径语义和 `/api/v1/admin/**` API 路径。
- 将旧 `/admin/**` 页面通过安全 308 跳转到默认语言后台，并保留经过校验的 token、returnTo 和查询参数。
- 为后台认证页、控制台布局、导航、权限名称、通用状态、错误提示和业务页面建立 typed locale message catalog。
- 让 AdminShell、AdminBoundary、AdminAuthPage、后台认证入口和业务控制台读取当前 locale。
- 让后台页面的 metadata、HTML `lang`、时间、数字和金额格式遵循当前 locale，并保持后台页面 noindex。
- 保持 Admin session、MFA、CSRF、step-up、权限检查、审计和 Admin API audience 不变。
- 后台验证、重置和激活邮件在本变更中继续使用默认中文模板与默认语言链接。邮件 locale、Admin 语言偏好和 outbox 本地化作为后续能力单独规划。

## Capabilities

### New Capabilities

- `admin/internationalization`: 后台 locale 路由、旧路径兼容、后台 UI 消息、格式化、认证流程语言边界和文档语言声明。

### Modified Capabilities

- 无。当前仓库没有已同步到 `openspec/specs/` 的主规范文件，本变更建立独立后台国际化能力规范。

## Impact

- 影响 `apps/web/app/admin/**`、`apps/web/components/admin/**`、后台 locale 辅助函数、proxy、根 layout 和后台测试。
- 影响 `packages/api-client/src/admin-console.ts` 的导航描述边界和 Admin session 登录跳转参数，但不改变 Admin API URL 或业务响应契约。
- 需要补充后台页面映射，校正现有 page-plan 中与源码不一致的 Admin 路由。
- 不修改数据库、Admin session Cookie、CSRF 协议或后台 API 路径。
- 暂不修改 `contracts/openapi`、identity 邮件请求、邮件 outbox 或邮件模板数据模型。
